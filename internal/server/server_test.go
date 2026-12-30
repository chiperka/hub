package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"chiperka-hub/internal/store"
)

type harness struct {
	t   *testing.T
	srv *httptest.Server
	s   *Server
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	s := New(Config{DataDir: dir, AuthDisabled: true, Version: "test", WorkerImage: "img"}, st, nil)
	if err := s.EnsureOrganization(context.Background(), "Default"); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)
	return &harness{t: t, srv: srv, s: s}
}

func (h *harness) do(method, path, token string, body any, out any) int {
	h.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, h.srv.URL+path, rd)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer res.Body.Close()
	if out != nil && res.StatusCode != http.StatusNoContent {
		json.NewDecoder(res.Body).Decode(out)
	}
	return res.StatusCode
}

const suiteJSON = `{"suites":[{"name":"s","file_path":"tests/a.chiperka","tests":[
 {"kind":"Test","name":"ok","endpoint":"e","services":[{"ref":"web","name":"web","image":"nginx","weight":2}],
  "execution":{"executor":"http","target":"http://web","request":{"method":"GET","url":"/"}},
  "assertions":[{"response":{"status_code":200}}]},
 {"kind":"Test","name":"skip","endpoint":"e","skipped":true,"execution":{"executor":"http"},"assertions":[]}
]}],"config":{"version":"1.0"}}`

func TestRunLifecycle(t *testing.T) {
	h := newHarness(t)

	var proj struct{ ID int64 }
	if code := h.do("GET", "/api/projects/resolve?slug=demo", "", nil, &proj); code != 200 || proj.ID == 0 {
		t.Fatalf("resolve: %d %+v", code, proj)
	}
	var req map[string]any
	json.Unmarshal([]byte(suiteJSON), &req)
	req["project_id"] = proj.ID
	var created struct{ ID string }
	if code := h.do("POST", "/api/runs", "", req, &created); code != 201 {
		t.Fatalf("create run: %d", code)
	}

	// SSE snapshot for the CLI.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	sreq, _ := http.NewRequestWithContext(ctx, "GET", h.srv.URL+"/api/events/runs?id="+created.ID, nil)
	sres, err := http.DefaultClient.Do(sreq)
	if err != nil {
		t.Fatal(err)
	}
	events := make(chan string, 32)
	go func() {
		sc := bufio.NewScanner(sres.Body)
		for sc.Scan() {
			if l := sc.Text(); strings.HasPrefix(l, "event: ") {
				events <- strings.TrimPrefix(l, "event: ")
			}
		}
		close(events)
	}()
	if ev := <-events; ev != "snapshot" {
		t.Fatalf("first event %q", ev)
	}

	// Provision + register a worker.
	var prov struct{ Token string }
	h.do("POST", "/api/workers", "", map[string]string{"name": "w"}, &prov)
	var reg struct {
		WorkerID string `json:"worker_id"`
	}
	if code := h.do("POST", "/api/workers/register", prov.Token, map[string]any{"hostname": "h", "concurrency": 1, "capacity": 4}, &reg); code != 200 {
		t.Fatalf("register: %d", code)
	}
	if code := h.do("POST", "/api/workers/register", "spt_bogus", map[string]any{}, nil); code != 403 {
		t.Fatalf("bogus token register: %d", code)
	}

	claim := func() map[string]any {
		var res struct{ Jobs []map[string]any }
		code := h.do("POST", "/api/jobs/claim", prov.Token, map[string]any{"worker_id": reg.WorkerID, "count": 4, "timeout_ms": 200, "available_capacity": 4}, &res)
		if code != 200 || len(res.Jobs) != 1 {
			t.Fatalf("claim: %d %d jobs", code, len(res.Jobs))
		}
		j := res.Jobs[0]
		h.do("POST", "/api/jobs/ack", prov.Token, map[string]any{"worker_id": reg.WorkerID, "job_ids": []string{j["job_id"].(string)}}, nil)
		return j
	}
	complete := func(j map[string]any, status string) {
		code := h.do("POST", "/api/jobs/"+j["job_id"].(string)+"/complete", j["token"].(string),
			map[string]any{"status": status, "duration_ms": 5, "step_results": map[string]any{}}, nil)
		if code != 200 {
			t.Fatalf("complete: %d", code)
		}
	}

	j := claim()
	if j["weight"].(float64) != 2 || j["steps"].(map[string]any)["execute"] == nil {
		t.Fatalf("unexpected job: %v", j)
	}
	complete(j, "error") // infrastructure error → retried
	j2 := claim()
	if j2["job_id"] == j["job_id"] {
		t.Fatal("expected a new job for the retry")
	}
	// Old job token must not complete the new job.
	if code := h.do("POST", "/api/jobs/"+j2["job_id"].(string)+"/complete", j["token"].(string), map[string]any{"status": "passed"}, nil); code != 403 {
		t.Fatalf("foreign job token accepted: %d", code)
	}
	complete(j2, "passed")

	var nothing struct{ Jobs []any }
	if code := h.do("POST", "/api/jobs/claim", prov.Token, map[string]any{"worker_id": reg.WorkerID, "timeout_ms": 100}, &nothing); code != 204 {
		t.Fatalf("empty queue claim: %d", code)
	}

	got := map[string]bool{}
	for ev := range events {
		got[ev] = true
		if ev == "run_completed" {
			break
		}
	}
	if !got["test_update"] || !got["run_completed"] {
		t.Fatalf("events: %v", got)
	}

	var run struct {
		Run store.Run
	}
	h.do("GET", "/api/runs/"+created.ID, "", nil, &run)
	if run.Run.Status != "passed" || run.Run.Passed != 1 || run.Run.Skipped != 1 {
		t.Fatalf("run: %+v", run.Run)
	}

	var summary resultRunSummary
	h.do("GET", "/api/results/runs/cr-"+created.ID, "", nil, &summary)
	if summary.Total != 2 || len(summary.Tests) != 2 || !strings.HasPrefix(summary.Tests[0].UUID, "ct-") {
		t.Fatalf("results summary: %+v", summary)
	}
}

func TestStopRun(t *testing.T) {
	h := newHarness(t)
	var req map[string]any
	json.Unmarshal([]byte(suiteJSON), &req)
	var created struct{ ID string }
	h.do("POST", "/api/runs", "", req, &created)
	if code := h.do("POST", "/api/runs/"+created.ID+"/stop", "", nil, nil); code != 200 {
		t.Fatalf("stop: %d", code)
	}
	var run struct{ Run store.Run }
	h.do("GET", "/api/runs/"+created.ID, "", nil, &run)
	if run.Run.Status != "cancelled" || run.Run.CompletedAt == 0 {
		t.Fatalf("run after stop: %+v", run.Run)
	}
}

func TestSafeRelPath(t *testing.T) {
	for in, ok := range map[string]bool{"a/b.json": true, "./a": true, "../x": false, "a/../../x": false, "": false} {
		if _, got := safeRelPath(in); got != ok {
			t.Errorf("safeRelPath(%q) = %v", in, got)
		}
	}
}

func TestWorkerJoin(t *testing.T) {
	h := newHarness(t)
	type regResp struct {
		WorkerID string `json:"worker_id"`
		Token    string `json:"token"`
	}
	hb := func(tok string) int {
		return h.do("POST", "/api/workers/heartbeat", tok, map[string]any{}, nil)
	}

	// Trusted mode without a join token: a worker with no token joins.
	var a regResp
	if code := h.do("POST", "/api/workers/register", "", map[string]any{"name": "ci-1", "hostname": "x"}, &a); code != 200 || a.Token == "" {
		t.Fatalf("open join: %d %+v", code, a)
	}
	if hb(a.Token) != 200 {
		t.Fatal("issued token rejected")
	}

	// Restart: same name → same worker, the old token stops working.
	var b regResp
	h.do("POST", "/api/workers/register", "", map[string]any{"name": "ci-1"}, &b)
	if b.WorkerID != a.WorkerID || b.Token == a.Token {
		t.Fatalf("rejoin: %+v vs %+v", b, a)
	}
	if hb(a.Token) != 403 || hb(b.Token) != 200 {
		t.Fatal("token not rotated on rejoin")
	}

	// With a join token configured, only that token joins.
	h.s.cfg.WorkerJoinToken = "secret-join"
	if code := h.do("POST", "/api/workers/register", "", map[string]any{"name": "ci-2"}, nil); code != 403 {
		t.Fatalf("join without token: %d", code)
	}
	if code := h.do("POST", "/api/workers/register", "wrong", map[string]any{"name": "ci-2"}, nil); code != 403 {
		t.Fatalf("join with wrong token: %d", code)
	}
	var c regResp
	if code := h.do("POST", "/api/workers/register", "secret-join", map[string]any{"hostname": "host-2"}, &c); code != 200 || c.WorkerID == a.WorkerID {
		t.Fatalf("join token: %d %+v", code, c)
	}
	if wk, _ := h.s.store.GetWorker(context.Background(), c.WorkerID); wk.Name != "host-2" {
		t.Fatalf("name defaults to hostname, got %q", wk.Name)
	}
	// The join token itself is not a worker credential.
	if hb("secret-join") != 403 {
		t.Fatal("join token accepted as worker token")
	}

	// Long-offline joined workers are cleaned up.
	h.s.store.MarkStaleWorkersOffline(context.Background(), store.Now()+1)
	if n, _ := h.s.store.DeleteStaleJoinedWorkers(context.Background(), store.Now()+1); n != 2 {
		t.Fatalf("pruned %d joined workers", n)
	}
}

func TestRegistryAuthReachesClaimedJobOnly(t *testing.T) {
	h := newHarness(t)

	var req map[string]any
	json.Unmarshal([]byte(suiteJSON), &req)
	req["registry_auth"] = []map[string]string{
		{"host": "registry.example.com", "username": "gitlab-ci-token", "password": "job-token"},
		{"host": "", "username": "u", "password": "p"},
	}
	var created struct{ ID string }
	if code := h.do("POST", "/api/runs", "", req, &created); code != 201 {
		t.Fatalf("create run: %d", code)
	}

	var prov struct{ Token string }
	h.do("POST", "/api/workers", "", map[string]string{"name": "w"}, &prov)
	var reg struct {
		WorkerID string `json:"worker_id"`
	}
	h.do("POST", "/api/workers/register", prov.Token, map[string]any{"hostname": "h", "concurrency": 1, "capacity": 4}, &reg)

	var res struct {
		Jobs []struct {
			JobID        string              `json:"job_id"`
			Token        string              `json:"token"`
			RegistryAuth []map[string]string `json:"registry_auth"`
		}
	}
	if code := h.do("POST", "/api/jobs/claim", prov.Token, map[string]any{"worker_id": reg.WorkerID, "count": 4, "timeout_ms": 200, "available_capacity": 4}, &res); code != 200 || len(res.Jobs) != 1 {
		t.Fatalf("claim: %d %d jobs", code, len(res.Jobs))
	}
	ra := res.Jobs[0].RegistryAuth
	if len(ra) != 1 || ra[0]["host"] != "registry.example.com" || ra[0]["password"] != "job-token" {
		t.Fatalf("registry auth on job: %v", ra)
	}

	// Never exposed through the read APIs.
	for _, path := range []string{"/api/runs/" + created.ID, "/api/jobs/" + res.Jobs[0].JobID, "/api/jobs?run=" + created.ID} {
		r, err := http.Get(h.srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(r.Body)
		r.Body.Close()
		if strings.Contains(string(body), "job-token") {
			t.Fatalf("%s leaks the registry password", path)
		}
	}

	// Dropped once the run finishes.
	h.do("POST", "/api/jobs/"+res.Jobs[0].JobID+"/complete", res.Jobs[0].Token,
		map[string]any{"status": "passed", "duration_ms": 5, "step_results": map[string]any{}}, nil)
	if got := h.s.registry.Get(created.ID); got != nil {
		t.Fatalf("registry auth kept after run end: %v", got)
	}
}

func TestProgressBatchRecordsStepsInOrder(t *testing.T) {
	h := newHarness(t)
	var req map[string]any
	json.Unmarshal([]byte(suiteJSON), &req)
	var created struct{ ID string }
	if code := h.do("POST", "/api/runs", "", req, &created); code != 201 {
		t.Fatalf("create run: %d", code)
	}
	var prov struct{ Token string }
	h.do("POST", "/api/workers", "", map[string]string{"name": "w"}, &prov)
	var reg struct {
		WorkerID string `json:"worker_id"`
	}
	h.do("POST", "/api/workers/register", prov.Token, map[string]any{"hostname": "h", "concurrency": 1, "capacity": 4}, &reg)
	var res struct {
		Jobs []struct {
			JobID string `json:"job_id"`
			Token string `json:"token"`
		}
	}
	if code := h.do("POST", "/api/jobs/claim", prov.Token, map[string]any{"worker_id": reg.WorkerID, "count": 1, "timeout_ms": 200, "available_capacity": 4}, &res); code != 200 || len(res.Jobs) != 1 {
		t.Fatalf("claim: %d", code)
	}
	j := res.Jobs[0]
	steps := []map[string]any{
		{"step": "setup_0", "status": "running"},
		{"step": "setup_0", "status": "completed", "duration_ms": 120},
		{"step": "execute", "status": "failed", "duration_ms": 50, "error": "boom"},
	}
	if code := h.do("POST", "/api/jobs/"+j.JobID+"/progress/batch", j.Token, map[string]any{"worker_id": reg.WorkerID, "steps": steps}, nil); code != 200 {
		t.Fatalf("batch: %d", code)
	}
	if code := h.do("POST", "/api/jobs/"+j.JobID+"/progress/batch", j.Token, map[string]any{"steps": []map[string]any{{"status": "running"}}}, nil); code != 400 {
		t.Fatalf("a step without a name must be refused, got %d", code)
	}
	id, _ := strconv.ParseInt(j.JobID, 10, 64)
	got, err := h.s.store.ListStepProgress(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	byStep := map[string]store.StepProgress{}
	for _, p := range got {
		byStep[p.Step] = p
	}
	if p := byStep["setup_0"]; p.Status != "completed" || p.DurationMs != 120 {
		t.Fatalf("setup_0: want the later completed update, got %+v", p)
	}
	if p := byStep["execute"]; p.Status != "failed" || p.Error != "boom" {
		t.Fatalf("execute: got %+v", p)
	}
}

func TestPausedWorkerClaimWaits(t *testing.T) {
	h := newHarness(t)
	var prov struct{ Token string }
	h.do("POST", "/api/workers", "", map[string]string{"name": "w"}, &prov)
	var reg struct {
		WorkerID string `json:"worker_id"`
	}
	h.do("POST", "/api/workers/register", prov.Token, map[string]any{"hostname": "h", "concurrency": 1, "capacity": 4}, &reg)
	if code := h.do("POST", "/api/workers/"+reg.WorkerID+"/pause", "", nil, nil); code != 200 {
		t.Fatalf("pause: %d", code)
	}
	start := time.Now()
	if code := h.do("POST", "/api/jobs/claim", prov.Token, map[string]any{"worker_id": reg.WorkerID, "timeout_ms": 300, "available_capacity": 4}, nil); code != 204 {
		t.Fatalf("claim of a paused worker: %d", code)
	}
	if d := time.Since(start); d < 250*time.Millisecond {
		t.Fatalf("a paused worker's claim must wait for its timeout, returned after %s", d)
	}

	// Unpausing wakes a waiting claim, which then gets the queued job.
	var req map[string]any
	json.Unmarshal([]byte(suiteJSON), &req)
	h.do("POST", "/api/runs", "", req, nil)
	go func() {
		time.Sleep(100 * time.Millisecond)
		h.do("POST", "/api/workers/"+reg.WorkerID+"/unpause", "", nil, nil)
	}()
	var res struct{ Jobs []map[string]any }
	start = time.Now()
	if code := h.do("POST", "/api/jobs/claim", prov.Token, map[string]any{"worker_id": reg.WorkerID, "count": 1, "timeout_ms": 5000, "available_capacity": 4}, &res); code != 200 || len(res.Jobs) != 1 {
		t.Fatalf("claim after unpause: %d %d jobs", code, len(res.Jobs))
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("unpause must wake the claim, took %s", d)
	}
}

// A worker drops its open claim when one of its tests finishes. When the hub had
// already assigned a job by then, the answer is lost and nobody runs the job.
// The worker's next claim must free it at once, also for the other workers.
func TestNextClaimFreesJobsOfLostOne(t *testing.T) {
	h := newHarness(t)
	type worker struct{ id, token string }
	register := func(name string) worker {
		var prov struct{ Token string }
		h.do("POST", "/api/workers", "", map[string]string{"name": name}, &prov)
		var reg struct {
			WorkerID string `json:"worker_id"`
		}
		h.do("POST", "/api/workers/register", prov.Token, map[string]any{"hostname": name, "concurrency": 1, "capacity": 4}, &reg)
		return worker{reg.WorkerID, prov.Token}
	}
	type claimed struct {
		Jobs []struct {
			ID string `json:"job_id"`
		}
	}
	claim := func(w worker, timeoutMs int) (out claimed) {
		h.do("POST", "/api/jobs/claim", w.token, map[string]any{"worker_id": w.id, "count": 1, "timeout_ms": timeoutMs, "available_capacity": 4}, &out)
		return out
	}
	a, b := register("a"), register("b")
	var req map[string]any
	json.Unmarshal([]byte(suiteJSON), &req)
	h.do("POST", "/api/runs", "", req, nil)

	lost := claim(a, 200) // never acknowledged
	if len(lost.Jobs) != 1 {
		t.Fatalf("first claim got %d jobs", len(lost.Jobs))
	}
	waiting := make(chan claimed, 1)
	go func() { waiting <- claim(b, 5000) }()
	time.Sleep(100 * time.Millisecond)

	// a is paused, so its next claim gets nothing and the job goes to b, which already waits.
	h.do("POST", "/api/workers/"+a.id+"/pause", "", nil, nil)
	start := time.Now()
	if got := claim(a, 100); len(got.Jobs) != 0 {
		t.Fatal("a paused worker got a job")
	}
	if got := <-waiting; len(got.Jobs) != 1 || got.Jobs[0].ID != lost.Jobs[0].ID {
		t.Fatalf("the waiting worker got %+v, want the lost job", got)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("the lost job waited %s", d)
	}

	// Acknowledged jobs run; another claim must leave them alone.
	h.do("POST", "/api/jobs/ack", b.token, map[string]any{"worker_id": b.id, "job_ids": []string{lost.Jobs[0].ID}}, nil)
	if got := claim(b, 100); len(got.Jobs) != 0 {
		t.Fatalf("a running job was handed out again")
	}
}

// The claims of one worker can reach the hub out of order. The late one releases
// a job the worker has just received and takes it over; the worker still runs it
// with what it got first, so its reports must be accepted.
func TestLateClaimKeepsJobTokenOfItsWorker(t *testing.T) {
	h := newHarness(t)
	var prov struct{ Token string }
	h.do("POST", "/api/workers", "", map[string]string{"name": "w"}, &prov)
	var reg struct {
		WorkerID string `json:"worker_id"`
	}
	h.do("POST", "/api/workers/register", prov.Token, map[string]any{"hostname": "h", "concurrency": 2, "capacity": 4}, &reg)
	var req map[string]any
	json.Unmarshal([]byte(suiteJSON), &req)
	h.do("POST", "/api/runs", "", req, nil)

	type claimed struct {
		Jobs []struct {
			ID    string `json:"job_id"`
			Token string `json:"token"`
		}
	}
	claim := func() (out claimed) {
		h.do("POST", "/api/jobs/claim", prov.Token, map[string]any{"worker_id": reg.WorkerID, "count": 1, "timeout_ms": 200, "available_capacity": 4}, &out)
		return out
	}
	received, late := claim(), claim() // nobody reads the answer to the late one
	if len(received.Jobs) != 1 || len(late.Jobs) != 1 || received.Jobs[0].ID != late.Jobs[0].ID {
		t.Fatalf("both claims must get the same job: %+v %+v", received, late)
	}
	job := received.Jobs[0]
	var ack struct {
		JobIDs []string `json:"job_ids"`
	}
	h.do("POST", "/api/jobs/ack", prov.Token, map[string]any{"worker_id": reg.WorkerID, "job_ids": []string{job.ID}}, &ack)
	if code := h.do("POST", "/api/jobs/"+job.ID+"/progress/batch", job.Token, map[string]any{"steps": []map[string]any{
		{"step": "execute", "status": "completed", "duration_ms": 1},
	}}, nil); code >= 300 {
		t.Fatalf("progress of the running job: %d", code)
	}
	if code := h.do("POST", "/api/jobs/"+job.ID+"/complete", job.Token, map[string]any{"status": "passed", "duration_ms": 1}, nil); code >= 300 {
		t.Fatalf("completion of the running job: %d", code)
	}
}
