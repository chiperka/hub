package server

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRouteOfGroupsIDs(t *testing.T) {
	for path, want := range map[string]string{
		"/api/jobs/26761/artifacts":        "POST /api/jobs/{id}/artifacts",
		"/api/jobs/claim":                  "POST /api/jobs/claim",
		"/api/runs/20261203-170437-5fe1":   "POST /api/runs/{id}",
		"/api/jobs/12/progress/batch":      "POST /api/jobs/{id}/progress/batch",
		"/api/workers/wj-f6c234a8/unpause": "POST /api/workers/{id}/unpause",
	} {
		if got := routeOf("POST", path); got != want {
			t.Errorf("%s: want %q, got %q", path, want, got)
		}
	}
}

func TestStalledRequestDumpsGoroutines(t *testing.T) {
	h := newHarness(t)
	old := stallRequest
	stallRequest = 10 * time.Millisecond
	defer func() { stallRequest = old }()

	id := h.s.metrics.begin("POST /api/jobs/{id}/artifacts")
	time.Sleep(20 * time.Millisecond)
	h.s.checkStall()
	h.s.checkStall() // rate limited: still one file
	h.s.metrics.end(id, "POST /api/jobs/{id}/artifacts", 500, time.Second, 0)

	files, _ := filepath.Glob(filepath.Join(h.s.cfg.DataDir, "debug", "stall-*.txt"))
	if len(files) != 1 {
		t.Fatalf("want one dump, got %v", files)
	}
	b, _ := os.ReadFile(files[0])
	if !strings.Contains(string(b), "oldest request: POST /api/jobs/{id}/artifacts") || !strings.Contains(string(b), "goroutine") {
		t.Fatalf("dump lacks the request or the stacks:\n%.300s", b)
	}
}

func TestServiceReportsRequestsAndPhases(t *testing.T) {
	h := newHarness(t)
	h.s.sample(h.s.sampler)
	h.s.scanDisk(h.s.sampler)
	TestProgressBatchRecordsStepsInOrder(t) // traffic on its own harness does not count here
	for i := 0; i < 3; i++ {
		h.do("GET", "/api/runs", "", nil, nil)
	}
	time.Sleep(5 * time.Millisecond)
	h.s.sample(h.s.sampler)

	var res struct {
		Samples []serviceSample   `json:"samples"`
		Routes  map[string]timing `json:"routes"`
		Disk    struct {
			DB   int64 `json:"db"`
			Scan struct {
				Files int64 `json:"files"`
			} `json:"scan"`
		} `json:"disk"`
	}
	if code := h.do("GET", "/api/service", "", nil, &res); code != http.StatusOK {
		t.Fatalf("service: %d", code)
	}
	if len(res.Samples) != 1 || res.Samples[0].ReqPerS <= 0 {
		t.Fatalf("want one sample with traffic, got %+v", res.Samples)
	}
	if res.Routes["GET /api/runs"].Count != 3 {
		t.Fatalf("want 3 GET /api/runs, got %+v", res.Routes["GET /api/runs"])
	}
	if res.Disk.DB == 0 || res.Disk.Scan.Files == 0 {
		t.Fatalf("disk not reported: %+v", res.Disk)
	}
	var m map[string]any
	if code := h.do("GET", "/api/debug/metrics", "", nil, &m); code != http.StatusOK || m["routes"] == nil {
		b, _ := json.Marshal(m)
		t.Fatalf("debug metrics: %d %s", code, b)
	}
}

func TestLiveStreamsAreNotInFlight(t *testing.T) {
	h := newHarness(t)
	req, _ := http.NewRequest("GET", h.srv.URL+"/api/events/ui", nil)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if _, n := h.s.metrics.oldest(); n != 0 {
		t.Fatalf("an open event stream counts as %d request(s) in flight", n)
	}
}
