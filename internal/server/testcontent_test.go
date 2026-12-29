package server

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"chiperka-hub/internal/store"
)

// finishTest runs suiteJSON's first test with the given results and returns it.
func (h *harness) finishTest(steps map[string]any) store.Test {
	h.t.Helper()
	var prov struct{ Token string }
	h.do("POST", "/api/workers", "", map[string]string{"name": "w"}, &prov)
	var reg struct {
		WorkerID string `json:"worker_id"`
	}
	h.do("POST", "/api/workers/register", prov.Token, map[string]any{"hostname": "h", "concurrency": 1, "capacity": 4}, &reg)
	var req map[string]any
	json.Unmarshal([]byte(suiteJSON), &req)
	var run struct{ ID string }
	h.do("POST", "/api/runs", "", req, &run)
	var claimed struct {
		Jobs []struct {
			ID    string `json:"job_id"`
			Token string
		}
	}
	h.do("POST", "/api/jobs/claim", prov.Token, map[string]any{"worker_id": reg.WorkerID, "count": 1, "timeout_ms": 200, "available_capacity": 4}, &claimed)
	j := claimed.Jobs[0]
	h.do("POST", "/api/jobs/ack", prov.Token, map[string]any{"worker_id": reg.WorkerID, "job_ids": []string{j.ID}}, nil)
	h.do("POST", "/api/jobs/"+j.ID+"/complete", j.Token, map[string]any{"status": "passed", "duration_ms": 5, "step_results": steps}, nil)
	var out struct{ Tests []store.Test }
	h.do("GET", "/api/runs/"+run.ID, "", nil, &out)
	for _, t := range out.Tests {
		if t.Status == store.StatusPassed {
			t.RunID = run.ID
			return t
		}
	}
	h.t.Fatalf("no finished test: %+v", out.Tests)
	return store.Test{}
}

func (h *harness) get(path string) (*http.Response, string) {
	h.t.Helper()
	res, err := http.Get(h.srv.URL + path)
	if err != nil {
		h.t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res, string(b)
}

func httpStep(contentType string, data map[string]any) map[string]any {
	data["status_code"], data["headers"] = 200, map[string]any{"content-type": contentType}
	return map[string]any{"execute": map[string]any{"status": "completed", "data": data}}
}

func TestHTTPBody(t *testing.T) {
	const pdf = "%PDF-1.7\n\xff\xfe\x00"
	tests := []struct {
		name            string
		steps           map[string]any
		binary, damaged bool
		body, csp       string
	}{
		{"binary", httpStep("application/pdf", map[string]any{"body": "%PDF\uFFFD", "body_size": 12, "body_base64": base64.StdEncoding.EncodeToString([]byte(pdf))}), true, false, pdf, ""},
		{"binary from an old worker", httpStep("application/pdf", map[string]any{"body": "%PDF\uFFFD"}), true, true, "%PDF\uFFFD", ""},
		{"page", httpStep("text/html; charset=utf-8", map[string]any{"body": "<script>1</script>"}), false, false, "<script>1</script>", "sandbox"},
		{"text with a replacement character", httpStep("application/json", map[string]any{"body": `"` + "\uFFFD" + `"`}), false, false, `"` + "\uFFFD" + `"`, "sandbox"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t)
			id := strconv.FormatInt(h.finishTest(tt.steps).ID, 10)
			var v TestView
			h.do("GET", "/api/tests/"+id, "", nil, &v)
			ex := v.HTTP[0]
			if ex.ResponseBinary != tt.binary || ex.ResponseDamaged != tt.damaged || (ex.ResponseBody == "") != tt.binary {
				t.Fatalf("view: %+v", ex)
			}
			res, body := h.get("/api/tests/" + id + "/http/execute/body")
			csp := res.Header.Get("Content-Security-Policy")
			if body != tt.body || !strings.HasPrefix(csp, tt.csp) || (tt.csp == "") != (csp == "") || res.Header.Get("X-Content-Type-Options") != "nosniff" {
				t.Fatalf("%d %q csp=%q", res.StatusCode, body, csp)
			}
			if res, _ := h.get("/api/tests/" + id + "/http/setup_9/body"); res.StatusCode != 404 {
				t.Fatalf("unknown step: %d", res.StatusCode)
			}
		})
	}
}

// A page made by a test must not run scripts as a page of the hub.
func TestArtifactIsSandboxed(t *testing.T) {
	h := newHarness(t)
	test := h.finishTest(map[string]any{})
	p := h.s.artifactPath(test.RunID, test.UUID, "report.html")
	os.MkdirAll(filepath.Dir(p), 0o755)
	os.WriteFile(p, []byte("<script>1</script>"), 0o644)
	res, _ := h.get("/api/tests/" + strconv.FormatInt(test.ID, 10) + "/artifacts/report.html")
	if res.StatusCode != 200 || !strings.HasPrefix(res.Header.Get("Content-Security-Policy"), "sandbox") {
		t.Fatalf("%d %v", res.StatusCode, res.Header)
	}
}

func TestDescribeAssertions(t *testing.T) {
	as := []AssertionView{
		{Type: "response.body.jsonPath[0]"}, {Type: "response.body.jsonPath[1]"}, {Type: "response.body.jsonPath[0]"},
		{Type: "response.body.snapshot", Expected: "t/body.json"}, {Type: "cli.stdout.snapshot", Expected: "t/out.txt"},
		{Type: "artifact.a.b.txt.snapshot", Expected: "t/a.b.txt"}, {Type: "artifact.a.b.txt.exists"},
	}
	describeAssertions(as, json.RawMessage(`{"assertions":[
		{"response":{"status_code":200,"body":{"json_path":[{"path":"$.a"},{"path":"$.b"}]}}},
		{"response":{"body":{"json_path":[{"path":"$.c"}]}}}]}`))
	if as[0].JSONPath != "$.a" || as[1].JSONPath != "$.b" || as[2].JSONPath != "$.c" {
		t.Fatalf("paths: %+v", as[:3])
	}
	if as[3].SnapshotOf != "response" || as[3].Snapshot != "t/body.json" || as[4].SnapshotOf != "stdout" ||
		as[5].SnapshotOf != "artifact" || as[5].Artifact != "a.b.txt" || as[6].SnapshotOf != "" {
		t.Fatalf("snapshots: %+v", as[3:])
	}
}

func TestTestFiles(t *testing.T) {
	h := newHarness(t)
	run := h.finishTest(map[string]any{}).RunID
	if err := h.s.store.AddRunSnapshot(t.Context(), run, "t/a.json", 7); err != nil {
		t.Fatal(err)
	}
	got := h.s.testFiles(t.Context(), &store.Test{RunID: run, Definition: json.RawMessage(`{"assertions":[
		{"response":{"body":{"snapshot":"t/a.json"}}},{"artifact":{"name":"x","snapshot":"t/x.txt"}}]}`)})
	if len(got) != 2 || got[0] != (TestFile{Path: "t/a.json", Size: 7}) || got[1] != (TestFile{Path: "t/x.txt", Missing: true}) {
		t.Fatalf("got %+v", got)
	}
}
