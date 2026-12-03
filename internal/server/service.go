package server

import (
	"bufio"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"chiperka-hub/internal/cloud"
)

// The service page: how busy the hub itself is. A sample every sampleEvery,
// kept for serviceHistory, so the page shows the last hour as charts.
const (
	sampleEvery    = 10 * time.Second
	serviceHistory = time.Hour
	diskScanEvery  = 10 * time.Minute
)

type serviceSample struct {
	TS            int64   `json:"ts"`
	ReqPerS       float64 `json:"req_per_s"`
	WorkerAvgMs   float64 `json:"worker_avg_ms"` // average worker request
	Slow          int64   `json:"slow"`
	Errors        int64   `json:"errors"`
	CPUPct        float64 `json:"cpu_pct"` // of one core
	Load1         float64 `json:"load1"`
	RSSMB         float64 `json:"rss_mb"`
	Goroutines    int     `json:"goroutines"`
	Inflight      int     `json:"inflight"`
	DBWaitMs      int64   `json:"db_wait_ms"` // time spent queuing for the database in the interval
	TunnelInMbit  float64 `json:"tunnel_in_mbit"`
	TunnelOutMbit float64 `json:"tunnel_out_mbit"`
}

type diskUsage struct {
	ScannedAt int64            `json:"scanned_at"`
	ScanMs    int64            `json:"scan_ms"`
	Dirs      map[string]int64 `json:"dirs"` // top-level directories of the data dir
	Files     int64            `json:"files"`
}

type sampler struct {
	mu      sync.Mutex
	samples []serviceSample
	disk    diskUsage

	last       time.Time
	lastStats  map[string]timing
	lastCPU    time.Duration
	lastWait   time.Duration
	lastTunnel map[string]cloud.TunnelTraffic
}

func (s *Server) sample(sm *sampler) {
	now := time.Now()
	cur, db, tun, cpu := s.metrics.snapshot(), s.store.DBStats(), cloud.TunnelTrafficByServer(), processCPU()
	if !sm.last.IsZero() {
		secs := now.Sub(sm.last).Seconds()
		var req, slow, errs, workerN int64
		var workerMs float64
		for k, c := range cur {
			if strings.Contains(k, ":") {
				continue
			}
			p := sm.lastStats[k]
			req += c.Count - p.Count
			slow += c.Slow - p.Slow
			errs += c.Errors - p.Errors
			if strings.Contains(k, "/api/jobs/") && !strings.HasSuffix(k, "/claim") {
				workerN += c.Count - p.Count
				workerMs += c.TotalMs - p.TotalMs
			}
		}
		var in, out int64
		for id, t := range tun {
			in += t.BytesIn - sm.lastTunnel[id].BytesIn
			out += t.BytesOut - sm.lastTunnel[id].BytesOut
		}
		_, inflight := s.metrics.oldest()
		smp := serviceSample{
			TS: now.UnixMilli(), ReqPerS: float64(req) / secs, Slow: slow, Errors: errs,
			CPUPct: float64(cpu-sm.lastCPU) / float64(now.Sub(sm.last)) * 100, Load1: loadAvg(),
			RSSMB: float64(rssBytes()) / 1e6, Goroutines: runtime.NumGoroutine(), Inflight: inflight,
			DBWaitMs:     (db.WaitDuration - sm.lastWait).Milliseconds(),
			TunnelInMbit: float64(in) * 8 / secs / 1e6, TunnelOutMbit: float64(out) * 8 / secs / 1e6,
		}
		if workerN > 0 {
			smp.WorkerAvgMs = workerMs / float64(workerN)
		}
		sm.mu.Lock()
		sm.samples = append(sm.samples, smp)
		if n := int(serviceHistory / sampleEvery); len(sm.samples) > n {
			sm.samples = append([]serviceSample(nil), sm.samples[len(sm.samples)-n:]...)
		}
		sm.mu.Unlock()
	}
	sm.last, sm.lastStats, sm.lastCPU, sm.lastWait, sm.lastTunnel = now, cur, cpu, db.WaitDuration, tun
}

// scanDisk sums the data dir per top-level entry. ~200k files take a few seconds.
func (s *Server) scanDisk(sm *sampler) {
	start := time.Now()
	u := diskUsage{Dirs: map[string]int64{}}
	root := s.cfg.DataDir
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // unreadable entries (e.g. cloud keys owned by another user) are skipped
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		parts := strings.SplitN(filepath.ToSlash(rel), "/", 2)
		u.Files++
		if len(parts) < 2 {
			return nil // top-level files (the database) are reported on their own
		}
		u.Dirs[parts[0]] += info.Size()
		return nil
	})
	u.ScannedAt, u.ScanMs = time.Now().UnixMilli(), time.Since(start).Milliseconds()
	sm.mu.Lock()
	sm.disk = u
	sm.mu.Unlock()
}

func (s *Server) handleService(w http.ResponseWriter, r *http.Request) {
	sm := s.sampler
	sm.mu.Lock()
	samples := append([]serviceSample(nil), sm.samples...)
	disk := sm.disk
	sm.mu.Unlock()

	var fsTotal, fsFree uint64
	var st syscall.Statfs_t
	if syscall.Statfs(s.cfg.DataDir, &st) == nil {
		fsTotal, fsFree = st.Blocks*uint64(st.Bsize), st.Bavail*uint64(st.Bsize)
	}
	size := func(path string) int64 {
		fi, err := os.Stat(path)
		if err != nil {
			return 0
		}
		return fi.Size()
	}
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	memTotal, memAvail := hostMemory()
	o, inflight := s.metrics.oldest()
	var oldestMs int64
	if !o.start.IsZero() {
		oldestMs = time.Since(o.start).Milliseconds()
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"version":    s.cfg.Version,
		"started_at": s.metrics.started.UnixMilli(),
		"cpus":       runtime.NumCPU(),
		"go":         runtime.Version(),
		"samples":    samples,
		"routes":     s.metrics.snapshot(),
		"inflight":   inflight,
		"oldest_ms":  oldestMs,
		"oldest":     o.route,
		"memory": map[string]any{
			"rss": rssBytes(), "heap": ms.HeapAlloc, "sys": ms.Sys, "gc_runs": ms.NumGC,
			"host_total": memTotal, "host_available": memAvail,
		},
		"disk": map[string]any{
			"fs_total": fsTotal, "fs_free": fsFree,
			"db": size(s.store.Path()), "wal": size(s.store.Path() + "-wal"),
			"scan": disk,
		},
		"db":      s.store.DBStats(),
		"tunnels": cloud.TunnelTrafficByServer(),
	})
}

// processCPU is the CPU time the hub has used, user and system.
func processCPU() time.Duration {
	var ru syscall.Rusage
	if syscall.Getrusage(syscall.RUSAGE_SELF, &ru) != nil {
		return 0
	}
	return time.Duration(ru.Utime.Nano() + ru.Stime.Nano())
}

// loadAvg is the 1-minute load of the machine (Linux only, 0 elsewhere).
func loadAvg() float64 {
	b, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return 0
	}
	f := strings.Fields(string(b))
	if len(f) == 0 {
		return 0
	}
	v, _ := strconv.ParseFloat(f[0], 64)
	return v
}

// rssBytes is the hub's resident memory (Linux), or what Go holds elsewhere.
func rssBytes() uint64 {
	if v := procField("/proc/self/status", "VmRSS:"); v > 0 {
		return v
	}
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	return ms.Sys
}

func hostMemory() (total, available uint64) {
	return procField("/proc/meminfo", "MemTotal:"), procField("/proc/meminfo", "MemAvailable:")
}

// procField reads a "Name:   123 kB" line from a /proc file, in bytes.
func procField(path, name string) uint64 {
	f, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if !strings.HasPrefix(line, name) {
			continue
		}
		fields := strings.Fields(strings.TrimPrefix(line, name))
		if len(fields) == 0 {
			return 0
		}
		v, _ := strconv.ParseUint(fields[0], 10, 64)
		if len(fields) > 1 && fields[1] == "kB" {
			v *= 1024
		}
		return v
	}
	return 0
}
