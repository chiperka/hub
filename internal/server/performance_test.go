package server

import (
	"encoding/json"
	"testing"
	"time"
)

func TestRunPerformance(t *testing.T) {
	h := newHarness(t)
	var req map[string]any
	json.Unmarshal([]byte(`{"suites":[{"name":"s","file_path":"tests/a.chiperka","tests":[
	 {"kind":"Test","name":"ok","endpoint":"e","services":[{"ref":"php","name":"php","image":"php","weight":2}],
	  "setup":[{"cli":{"service":"php","command":"chmod  -R 777 /srv/var"}}],
	  "execution":{"executor":"http","target":"http://php","request":{"method":"GET","url":"/"}},
	  "assertions":[{"response":{"status_code":200}}]}
	]}],"config":{"version":"1.0"}}`), &req)
	var run struct{ ID string }
	h.do("POST", "/api/runs", "", req, &run)

	var prov struct{ Token string }
	h.do("POST", "/api/workers", "", map[string]string{"name": "w"}, &prov)
	var reg struct {
		WorkerID string `json:"worker_id"`
	}
	h.do("POST", "/api/workers/register", prov.Token, map[string]any{"hostname": "h", "concurrency": 2, "capacity": 4}, &reg)
	var claimed struct {
		Jobs []struct {
			ID    string `json:"job_id"`
			Token string `json:"token"`
			Steps map[string]any
		}
	}
	h.do("POST", "/api/jobs/claim", prov.Token, map[string]any{"worker_id": reg.WorkerID, "count": 1, "timeout_ms": 100, "available_capacity": 4}, &claimed)
	if len(claimed.Jobs) != 1 {
		t.Fatalf("claimed %d jobs", len(claimed.Jobs))
	}
	job := claimed.Jobs[0]
	h.do("POST", "/api/jobs/ack", prov.Token, map[string]any{"worker_id": reg.WorkerID, "job_ids": []string{job.ID}}, nil)
	h.do("POST", "/api/jobs/"+job.ID+"/progress/batch", job.Token, map[string]any{"steps": []map[string]any{
		{"step": "start_services", "status": "completed", "duration_ms": 5000},
		{"step": "setup_0", "status": "completed", "duration_ms": 29000},
		{"step": "execute", "status": "completed", "duration_ms": 300},
	}}, nil)
	time.Sleep(5 * time.Millisecond)
	// Ages, not times: the worker's clock may be off. The second sample lies before the job.
	if code := h.do("POST", "/api/workers/heartbeat", prov.Token, map[string]any{"id": reg.WorkerID, "active_tests": 1, "samples": []map[string]any{
		{"age_ms": 0, "jobs": 1, "weight": 2, "cpus": 4, "cpu_pct": 30, "disk_util_pct": 100, "disk_iops": 3000, "mem_total_mb": 100, "mem_avail_mb": 40},
		{"age_ms": 600000, "jobs": 0, "cpus": 4, "cpu_pct": 90, "mem_total_mb": 100, "mem_avail_mb": 10},
	}}, nil); code != 200 {
		t.Fatalf("heartbeat: %d", code)
	}
	if code := h.do("POST", "/api/jobs/"+job.ID+"/complete", job.Token, map[string]any{"status": "passed", "duration_ms": 34300, "step_results": map[string]any{
		"start_services": map[string]any{"status": "completed", "data": map[string]any{"services": map[string]any{
			"php": map[string]any{"image_resolve_duration_ms": 10, "container_start_duration_ms": 300, "health_check_duration_ms": 5000},
		}}},
	}}, nil); code >= 300 {
		t.Fatalf("complete: %d", code)
	}

	var p runPerformance
	if code := h.do("GET", "/api/runs/"+run.ID+"/performance", "", nil, &p); code != 200 {
		t.Fatalf("performance: %d", code)
	}
	if p.Jobs != 1 || p.TotalMs != 34300 || len(p.Slowest) != 1 || len(p.Busy) == 0 {
		t.Errorf("summary: %+v", p)
	}
	if len(p.Phases) != 3 || p.Phases[0].Name != "setup" || p.Phases[0].TotalMs != 29000 || p.Phases[1].Name != "start services" {
		t.Errorf("phases: %+v", p.Phases)
	}
	if len(p.Commands) != 1 || p.Commands[0].Name != "chmod -R 777 /srv/var" || p.Commands[0].AvgMs != 29000 {
		t.Errorf("commands: %+v", p.Commands)
	}
	if len(p.Services) != 1 || p.Services[0].HealthMs != 5000 {
		t.Errorf("services: %+v", p.Services)
	}
	if len(p.Workers) != 1 || p.Workers[0].Name != "w" || p.Workers[0].Samples != 1 || p.Workers[0].CPUPct != 30 ||
		p.Workers[0].DiskUtilPct != 100 || p.Workers[0].MinMemAvail != 40 {
		t.Errorf("workers (only the samples taken during the run count): %+v", p.Workers)
	}

	var m struct{ Samples []map[string]any }
	h.do("GET", "/api/workers/"+reg.WorkerID+"/metrics?minutes=5", "", nil, &m)
	if len(m.Samples) != 1 {
		t.Errorf("metrics of the last 5 minutes: %d samples", len(m.Samples))
	}
	if code := h.do("GET", "/api/runs/nope/performance", "", nil, nil); code != 404 {
		t.Errorf("unknown run: %d", code)
	}
}
