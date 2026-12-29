package server

import (
	"cmp"
	"encoding/json"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"

	"chiperka-hub/internal/store"
)

const (
	maxSamplesPerHeartbeat = 200
	workerSampleTTL        = 14 * 24 * time.Hour
)

// timeShare is one kind of work: how often it ran and how long it took.
type timeShare struct {
	Name    string `json:"name"`
	Count   int    `json:"count"`
	TotalMs int64  `json:"total_ms"`
	AvgMs   int64  `json:"avg_ms"`
	MaxMs   int64  `json:"max_ms"`
}

type shares map[string]*timeShare

func (m shares) add(name string, ms int64) {
	t := m[name]
	if t == nil {
		t = &timeShare{Name: name}
		m[name] = t
	}
	t.Count++
	t.TotalMs += ms
	t.MaxMs = max(t.MaxMs, ms)
}

// top returns the shares that took the most time together.
func (m shares) top(n int) []timeShare {
	out := []timeShare{}
	for _, t := range m {
		t.AvgMs = t.TotalMs / int64(t.Count)
		out = append(out, *t)
	}
	slices.SortFunc(out, func(a, b timeShare) int {
		return cmp.Or(cmp.Compare(b.TotalMs, a.TotalMs), cmp.Compare(a.Name, b.Name))
	})
	return out[:min(n, len(out))]
}

type servicePerformance struct {
	Name     string `json:"name"`
	Count    int    `json:"count"`
	ImageMs  int64  `json:"image_ms"` // averages
	StartMs  int64  `json:"start_ms"`
	HealthMs int64  `json:"health_ms"`
}

type workerPerformance struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Concurrency int    `json:"concurrency"`
	Jobs        int    `json:"jobs"`
	FirstAt     int64  `json:"first_at"`
	LastAt      int64  `json:"last_at"`
	AvgJobMs    int64  `json:"avg_job_ms"`
	// SlotsPct is the share of the worker's slots in use between the start and the end of the run.
	SlotsPct float64 `json:"slots_pct"`

	Samples      int     `json:"samples"` // 0: the worker does not measure its machine
	CPUPct       float64 `json:"cpu_pct"`
	IOWaitPct    float64 `json:"iowait_pct"`
	StealPct     float64 `json:"steal_pct"`
	DiskUtilPct  float64 `json:"disk_util_pct"`
	DiskIOPS     float64 `json:"disk_iops"`
	WaitCPUPct   float64 `json:"wait_cpu_pct"`
	WaitIOPct    float64 `json:"wait_io_pct"`
	MaxDiskIOPS  float64 `json:"max_disk_iops"`
	MinMemAvail  int64   `json:"min_mem_avail_mb"`
	MemTotal     int64   `json:"mem_total_mb"`
	busyMs       int64
	totalJobTime int64
}

type runPerformance struct {
	From     int64                `json:"from"`
	To       int64                `json:"to"`
	Jobs     int                  `json:"jobs"`
	TotalMs  int64                `json:"total_ms"` // of all jobs together
	Phases   []timeShare          `json:"phases"`
	Commands []timeShare          `json:"commands"`
	Services []servicePerformance `json:"services"`
	Workers  []workerPerformance  `json:"workers"`
	Slowest  []slowJob            `json:"slowest"`
	Busy     []busyPoint          `json:"busy"` // jobs running at a time
}

type slowJob struct {
	TestID     int64  `json:"test_id"`
	Name       string `json:"name"`
	WorkerID   string `json:"worker_id"`
	DurationMs int64  `json:"duration_ms"`
}

type busyPoint struct {
	TS   int64 `json:"ts"`
	Jobs int   `json:"jobs"`
}

// phaseOf names the part of a test a DAG step (see the compile package) belongs to.
func phaseOf(step string) string {
	switch {
	case step == "start_services":
		return "start services"
	case strings.HasPrefix(step, "setup_"):
		return "setup"
	case step == "execute":
		return "test itself"
	case strings.HasPrefix(step, "teardown"):
		return "teardown"
	case strings.HasPrefix(step, "hook_"):
		return "hooks"
	case step == "cleanup":
		return "cleanup"
	}
	return "files, logs and assertions"
}

// commandLabel shortens a command, so the same one in many tests adds up.
func commandLabel(raw json.RawMessage) string {
	var p struct {
		Command json.RawMessage `json:"command"`
	}
	if json.Unmarshal(raw, &p) != nil || len(p.Command) == 0 {
		return ""
	}
	var cmd string
	if json.Unmarshal(p.Command, &cmd) != nil {
		var parts []string
		if json.Unmarshal(p.Command, &parts) != nil {
			return ""
		}
		cmd = strings.Join(parts, " ")
	}
	r := []rune(strings.Join(strings.Fields(cmd), " "))
	if len(r) > 120 {
		return string(r[:119]) + "…"
	}
	return string(r)
}

// GET /api/runs/{id}/performance — where the time of a run went.
func (s *Server) handleRunPerformance(w http.ResponseWriter, r *http.Request) {
	run, err := s.store.GetRun(r.Context(), r.PathValue("id"))
	if err != nil {
		storeError(w, err)
		return
	}
	out := runPerformance{From: run.StartedAt, To: run.CompletedAt}
	if out.To == 0 {
		out.To = store.Now()
	}
	type serviceSum struct{ n, image, start, health int64 }
	phases, commands, services, workers := shares{}, shares{}, map[string]*serviceSum{}, map[string]*workerPerformance{}
	type span struct{ from, to int64 }
	var spans []span
	err = s.store.RunJobTimings(r.Context(), run.ID, func(j store.JobTiming) {
		to := j.CompletedAt
		if to == 0 {
			to = out.To
		}
		// A worker claims some jobs ahead: the claim is not the start.
		start := j.ClaimedAt
		if j.CompletedAt > 0 {
			start = max(start, j.CompletedAt-j.DurationMs)
		}
		spans = append(spans, span{start, to})
		out.Jobs++
		out.TotalMs += j.DurationMs

		wk := workers[j.WorkerID]
		if wk == nil {
			wk = &workerPerformance{ID: j.WorkerID, Name: cmp.Or(j.WorkerName, j.WorkerID), Concurrency: j.Concurrency, FirstAt: start}
			workers[j.WorkerID] = wk
		}
		wk.Jobs++
		wk.FirstAt, wk.LastAt = min(wk.FirstAt, start), max(wk.LastAt, to)
		wk.busyMs += to - start
		wk.totalJobTime += j.DurationMs

		var steps map[string]struct {
			Instruction string          `json:"instruction"`
			Params      json.RawMessage `json:"params"`
		}
		json.Unmarshal(j.Steps, &steps)
		perPhase := map[string]int64{}
		for name, ms := range j.Progress {
			perPhase[phaseOf(name)] += ms
			if st := steps[name]; st.Instruction == "cli_exec" {
				if label := commandLabel(st.Params); label != "" {
					commands.add(label, ms)
				}
			}
		}
		for name, ms := range perPhase {
			phases.add(name, ms)
		}

		var svcs map[string]struct {
			Image  int64 `json:"image_resolve_duration_ms"`
			Start  int64 `json:"container_start_duration_ms"`
			Health int64 `json:"health_check_duration_ms"`
		}
		json.Unmarshal(j.Services, &svcs)
		for name, v := range svcs {
			sum := services[name]
			if sum == nil {
				sum = &serviceSum{}
				services[name] = sum
			}
			sum.n, sum.image, sum.start, sum.health = sum.n+1, sum.image+v.Image, sum.start+v.Start, sum.health+v.Health
		}
		if j.CompletedAt > 0 {
			out.Slowest = append(out.Slowest, slowJob{j.TestID, j.TestName, j.WorkerID, j.DurationMs})
		}
	})
	if err != nil {
		storeError(w, err)
		return
	}

	out.Phases, out.Commands = phases.top(20), commands.top(15)
	slices.SortFunc(out.Slowest, func(a, b slowJob) int {
		return cmp.Or(cmp.Compare(b.DurationMs, a.DurationMs), cmp.Compare(a.TestID, b.TestID))
	})
	out.Slowest = append([]slowJob{}, out.Slowest[:min(10, len(out.Slowest))]...)
	out.Services = []servicePerformance{}
	for name, v := range services {
		out.Services = append(out.Services, servicePerformance{Name: name, Count: int(v.n), ImageMs: v.image / v.n, StartMs: v.start / v.n, HealthMs: v.health / v.n})
	}
	slices.SortFunc(out.Services, func(a, b servicePerformance) int {
		return cmp.Or(cmp.Compare(b.StartMs+b.HealthMs+b.ImageMs, a.StartMs+a.HealthMs+a.ImageMs), cmp.Compare(a.Name, b.Name))
	})
	out.Workers = []workerPerformance{}
	for _, wk := range workers {
		wk.AvgJobMs = wk.totalJobTime / int64(wk.Jobs)
		if total := int64(wk.Concurrency) * (out.To - out.From); total > 0 {
			wk.SlotsPct = round1(math.Min(100, float64(wk.busyMs)/float64(total)*100))
		}
		samples, err := s.store.WorkerSamples(r.Context(), wk.ID, wk.FirstAt, wk.LastAt)
		if err != nil {
			storeError(w, err)
			return
		}
		wk.addSamples(samples)
		out.Workers = append(out.Workers, *wk)
	}
	slices.SortFunc(out.Workers, func(a, b workerPerformance) int {
		return cmp.Or(cmp.Compare(a.FirstAt, b.FirstAt), cmp.Compare(a.ID, b.ID))
	})

	// About 100 points whatever the length of the run.
	step := max((out.To-out.From)/100, 1000)
	out.Busy = []busyPoint{}
	for ts := out.From; ts <= out.To; ts += step {
		p := busyPoint{TS: ts}
		for _, sp := range spans {
			if sp.from <= ts && ts < sp.to {
				p.Jobs++
			}
		}
		out.Busy = append(out.Busy, p)
	}
	writeJSON(w, http.StatusOK, out)
}

// addSamples summarizes the machine while the worker had jobs of the run.
func (wk *workerPerformance) addSamples(samples []store.WorkerSample) {
	for i, smp := range samples {
		if smp.CPUs == 0 { // not Linux: only the slots are known
			continue
		}
		wk.Samples++
		wk.CPUPct += smp.CPUPct
		wk.IOWaitPct += smp.IOWaitPct
		wk.StealPct += smp.StealPct
		wk.DiskUtilPct += smp.DiskUtilPct
		wk.DiskIOPS += smp.DiskIOPS
		wk.WaitCPUPct += smp.WaitCPUPct
		wk.WaitIOPct += smp.WaitIOPct
		wk.MaxDiskIOPS = max(wk.MaxDiskIOPS, smp.DiskIOPS)
		wk.MemTotal = smp.MemTotalMB
		if i == 0 || wk.Samples == 1 || smp.MemAvailMB < wk.MinMemAvail {
			wk.MinMemAvail = smp.MemAvailMB
		}
	}
	if wk.Samples > 0 {
		for _, v := range []*float64{&wk.CPUPct, &wk.IOWaitPct, &wk.StealPct, &wk.DiskUtilPct, &wk.DiskIOPS, &wk.WaitCPUPct, &wk.WaitIOPct} {
			*v = round1(*v / float64(wk.Samples))
		}
	}
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }

// GET /api/workers/{id}/metrics[?minutes=] — the worker's machine over time.
func (s *Server) handleWorkerMetrics(w http.ResponseWriter, r *http.Request) {
	minutes := min(max(queryInt(r, "minutes", 60), 1), 24*60)
	now := store.Now()
	samples, err := s.store.WorkerSamples(r.Context(), r.PathValue("id"), now-int64(minutes)*60_000, now)
	if err != nil {
		storeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"samples": samples})
}
