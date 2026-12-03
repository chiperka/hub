package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// TestLoadManyWorkers drives the worker protocol the way several cloud servers
// do during a full run: claims, step progress, logs, artifact uploads and
// results from many tests at once, while the UI reads the run. Hub 1.4.7
// stalled every write under this kind of load in production; this guards
// against a hub that stops answering. CHIPERKA_LOAD=long runs it bigger.
func TestLoadManyWorkers(t *testing.T) {
	workers, slots, tests := 4, 12, 240
	if os.Getenv("CHIPERKA_LOAD") == "long" {
		workers, slots, tests = 6, 16, 1200
	}
	h := newHarness(t)

	var b strings.Builder
	b.WriteString(`{"suites":[{"name":"load","file_path":"tests/load.chiperka","tests":[`)
	for i := 0; i < tests; i++ {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, `{"kind":"Test","name":"t%d","endpoint":"e","services":[{"ref":"web","name":"web","image":"nginx","weight":1}],
			"execution":{"executor":"http","target":"http://web","request":{"method":"GET","url":"/"}},"assertions":[{"response":{"status_code":200}}]}`, i)
	}
	b.WriteString(`]}],"config":{"version":"1.0"}}`)
	var req map[string]any
	if err := json.Unmarshal([]byte(b.String()), &req); err != nil {
		t.Fatal(err)
	}
	var run struct{ ID string }
	if code := h.do("POST", "/api/runs", "", req, &run); code != 201 {
		t.Fatalf("create run: %d", code)
	}

	var (
		mu      sync.Mutex
		lat     = map[string][]time.Duration{}
		failed  []string
		done    atomic.Int64
		stopUI  = make(chan struct{})
		client  = &http.Client{Timeout: 60 * time.Second}
		payload = bytes.Repeat([]byte("x"), 256<<10)
	)
	call := func(kind, method, path, token, contentType string, body io.Reader) {
		start := time.Now()
		r, _ := http.NewRequest(method, h.srv.URL+path, body)
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		if contentType != "" {
			r.Header.Set("Content-Type", contentType)
		}
		res, err := client.Do(r)
		d := time.Since(start)
		mu.Lock()
		defer mu.Unlock()
		lat[kind] = append(lat[kind], d)
		if err != nil {
			failed = append(failed, kind+": "+err.Error())
			return
		}
		io.Copy(io.Discard, res.Body)
		res.Body.Close()
		if res.StatusCode >= 500 {
			failed = append(failed, fmt.Sprintf("%s: %d", kind, res.StatusCode))
		}
	}
	jsonBody := func(v any) io.Reader { j, _ := json.Marshal(v); return bytes.NewReader(j) }

	runJob := func(workerID, jobID, token string) {
		for step := 0; step < 8; step++ {
			name := "step_" + strconv.Itoa(step)
			call("progress", "POST", "/api/jobs/"+jobID+"/progress/batch", token, "application/json", jsonBody(map[string]any{
				"worker_id": workerID, "steps": []map[string]any{{"step": name, "status": "running"}, {"step": name, "status": "completed", "duration_ms": 5}},
			}))
			if step%3 == 0 {
				call("logs", "POST", "/api/jobs/"+jobID+"/logs", token, "application/json", jsonBody(map[string]any{
					"logs": []map[string]any{{"relative_ms": step, "level": "info", "message": strings.Repeat("log line ", 20)}},
				}))
			}
		}
		for a := 0; a < 4; a++ {
			var buf bytes.Buffer
			mw := multipart.NewWriter(&buf)
			mw.WriteField("name", fmt.Sprintf("artifact_%d.txt", a))
			fw, _ := mw.CreateFormFile("file", "a.txt")
			fw.Write(payload)
			mw.Close()
			call("artifacts", "POST", "/api/jobs/"+jobID+"/artifacts", token, mw.FormDataContentType(), &buf)
		}
		call("complete", "POST", "/api/jobs/"+jobID+"/complete", token, "application/json", jsonBody(map[string]any{
			"worker_id": workerID, "status": "passed", "duration_ms": 10, "step_results": map[string]any{},
		}))
		done.Add(1)
	}

	var uiWG sync.WaitGroup
	for i := 0; i < 3; i++ {
		uiWG.Add(1)
		go func() {
			defer uiWG.Done()
			for {
				select {
				case <-stopUI:
					return
				default:
				}
				call("ui", "GET", "/api/jobs?limit=5000", "", "", nil)
				call("ui", "GET", "/api/runs/"+run.ID, "", "", nil)
			}
		}()
	}

	var wg sync.WaitGroup
	start := time.Now()
	for w := 0; w < workers; w++ {
		var prov struct{ Token string }
		h.do("POST", "/api/workers", "", map[string]string{"name": fmt.Sprintf("w%d", w)}, &prov)
		var reg struct {
			WorkerID string `json:"worker_id"`
		}
		h.do("POST", "/api/workers/register", prov.Token, map[string]any{"hostname": fmt.Sprintf("h%d", w), "concurrency": slots, "capacity": slots}, &reg)
		wg.Add(1)
		go func(token, workerID string) {
			defer wg.Done()
			sem := make(chan struct{}, slots)
			var jobs sync.WaitGroup
			defer jobs.Wait()
			for time.Since(start) < 2*time.Minute {
				free := slots - len(sem)
				if free == 0 {
					time.Sleep(5 * time.Millisecond)
					continue
				}
				var res struct {
					Jobs []struct {
						JobID string `json:"job_id"`
						Token string `json:"token"`
					}
				}
				body, _ := json.Marshal(map[string]any{"worker_id": workerID, "count": free, "timeout_ms": 200, "available_capacity": free})
				r, _ := http.NewRequest("POST", h.srv.URL+"/api/jobs/claim", bytes.NewReader(body))
				r.Header.Set("Authorization", "Bearer "+token)
				cs := time.Now()
				resp, err := client.Do(r)
				mu.Lock()
				lat["claim"] = append(lat["claim"], time.Since(cs))
				mu.Unlock()
				if err != nil {
					t.Errorf("claim: %v", err)
					return
				}
				if resp.StatusCode == http.StatusNoContent {
					resp.Body.Close()
					if int(done.Load()) >= tests {
						return
					}
					continue
				}
				json.NewDecoder(resp.Body).Decode(&res)
				resp.Body.Close()
				ids := make([]string, 0, len(res.Jobs))
				for _, j := range res.Jobs {
					ids = append(ids, j.JobID)
				}
				call("ack", "POST", "/api/jobs/ack", token, "application/json", jsonBody(map[string]any{"worker_id": workerID, "job_ids": ids}))
				for _, j := range res.Jobs {
					sem <- struct{}{}
					jobs.Add(1)
					go func(id, tok string) {
						defer func() { <-sem; jobs.Done() }()
						runJob(workerID, id, tok)
					}(j.JobID, j.Token)
				}
			}
		}(prov.Token, reg.WorkerID)
	}
	wg.Wait()
	close(stopUI)
	uiWG.Wait()
	elapsed := time.Since(start)

	var worst time.Duration
	kinds := make([]string, 0, len(lat))
	for k := range lat {
		kinds = append(kinds, k)
	}
	sort.Strings(kinds)
	for _, k := range kinds {
		ds := lat[k]
		sort.Slice(ds, func(i, j int) bool { return ds[i] < ds[j] })
		max := ds[len(ds)-1]
		if k != "claim" && max > worst {
			worst = max
		}
		t.Logf("%-9s n=%5d p50=%6s p99=%6s max=%6s", k, len(ds), ds[len(ds)/2].Round(time.Millisecond), ds[len(ds)*99/100].Round(time.Millisecond), max.Round(time.Millisecond))
	}
	t.Logf("%d tests in %s", done.Load(), elapsed.Round(time.Millisecond))
	if len(failed) > 0 {
		t.Fatalf("%d requests failed, first: %s", len(failed), failed[0])
	}
	if int(done.Load()) != tests {
		t.Fatalf("finished %d of %d tests", done.Load(), tests)
	}
	if worst > 5*time.Second {
		t.Fatalf("a worker request took %s: the hub stalls under load", worst)
	}
}
