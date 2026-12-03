package server

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"runtime/pprof"
	"sort"
	"strings"
	"sync"
	"time"

	"chiperka-hub/internal/cloud"
)

// metrics records how long the hub takes to answer, per route and per phase
// (disk, db), so a slow run shows where the time goes without a profiler.
type metrics struct {
	mu       sync.Mutex
	stats    map[string]*timing // route or route:phase
	inflight map[uint64]inflightReq
	nextID   uint64
	started  time.Time
	lastDump time.Time
}

type timing struct {
	Count   int64   `json:"count"`
	Errors  int64   `json:"errors"`
	TotalMs float64 `json:"total_ms"`
	MaxMs   float64 `json:"max_ms"`
	Slow    int64   `json:"slow"` // over slowRequest
	Bytes   int64   `json:"bytes"`
}

type inflightReq struct {
	route string
	start time.Time
}

const (
	slowRequest   = 2 * time.Second
	stallDumpGap  = 5 * time.Minute
	metricsPeriod = 30 * time.Second
)

// stallRequest is how old a request gets before the hub dumps its goroutines.
var stallRequest = 30 * time.Second

func newMetrics() *metrics {
	return &metrics{stats: map[string]*timing{}, inflight: map[uint64]inflightReq{}, started: time.Now()}
}

func (m *metrics) begin(route string) uint64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.nextID++
	m.inflight[m.nextID] = inflightReq{route: route, start: time.Now()}
	return m.nextID
}

func (m *metrics) end(id uint64, route string, status int, d time.Duration, bytes int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.inflight, id)
	m.add(route, d, bytes, status >= 500)
}

// phase records part of a request, e.g. "POST /api/jobs/{id}/artifacts:db".
func (m *metrics) phase(name string, d time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.add(name, d, 0, false)
}

func (m *metrics) add(key string, d time.Duration, bytes int64, failed bool) {
	t := m.stats[key]
	if t == nil {
		t = &timing{}
		m.stats[key] = t
	}
	ms := float64(d.Microseconds()) / 1000
	t.Count++
	t.TotalMs += ms
	t.Bytes += bytes
	if ms > t.MaxMs {
		t.MaxMs = ms
	}
	if d > slowRequest {
		t.Slow++
	}
	if failed {
		t.Errors++
	}
}

func (m *metrics) snapshot() map[string]timing {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make(map[string]timing, len(m.stats))
	for k, v := range m.stats {
		out[k] = *v
	}
	return out
}

// oldest returns the longest-running request.
func (m *metrics) oldest() (inflightReq, int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var o inflightReq
	for _, r := range m.inflight {
		if o.start.IsZero() || r.start.Before(o.start) {
			o = r
		}
	}
	return o, len(m.inflight)
}

// routeOf turns a path into its route: ids become {id}, so all jobs share one entry.
func routeOf(method, path string) string {
	parts := strings.Split(path, "/")
	for i, p := range parts {
		if i >= 3 && p != "" && strings.ContainsAny(p, "0123456789") {
			parts[i] = "{id}"
		}
	}
	return method + " " + strings.Join(parts, "/")
}

// isStream tells the live event streams (server-sent events) apart.
func isStream(path string) bool { return strings.HasPrefix(path, "/api/events/") }

// countingBody counts request bytes as the handler reads them.
type countingBody struct {
	r interface {
		Read([]byte) (int, error)
		Close() error
	}
	n int64
}

func (c *countingBody) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}

func (c *countingBody) Close() error { return c.r.Close() }

// RunMetrics logs a summary every metricsPeriod while there is traffic and
// dumps all goroutines when a request hangs, which is what a stalled hub needs.
func (s *Server) RunMetrics(ctx context.Context) {
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	prev := s.metrics.snapshot()
	prevDB := s.store.DBStats()
	prevTunnel := cloud.TunnelTrafficByServer()
	last := time.Now()
	s.sample(s.sampler)
	go s.scanDisk(s.sampler)
	lastSample, lastScan := time.Now(), time.Now()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		s.checkStall()
		if time.Since(lastSample) >= sampleEvery {
			s.sample(s.sampler)
			lastSample = time.Now()
		}
		if time.Since(lastScan) >= diskScanEvery {
			go s.scanDisk(s.sampler)
			lastScan = time.Now()
		}
		if time.Since(last) < metricsPeriod {
			continue
		}
		cur, db, tun := s.metrics.snapshot(), s.store.DBStats(), cloud.TunnelTrafficByServer()
		s.logMetrics(time.Since(last), prev, cur, prevDB.WaitCount, db.WaitCount, prevDB.WaitDuration, db.WaitDuration, prevTunnel, tun)
		prev, prevDB, prevTunnel, last = cur, db, tun, time.Now()
	}
}

func (s *Server) logMetrics(window time.Duration, prev, cur map[string]timing, waitsBefore, waits int64, waitBefore, wait time.Duration,
	tunBefore, tun map[string]cloud.TunnelTraffic) {
	type row struct {
		key string
		d   timing
	}
	var rows []row
	var requests int64
	for k, c := range cur {
		p := prev[k]
		d := timing{Count: c.Count - p.Count, Errors: c.Errors - p.Errors, TotalMs: c.TotalMs - p.TotalMs, Slow: c.Slow - p.Slow, Bytes: c.Bytes - p.Bytes}
		if d.Count == 0 {
			continue
		}
		if !strings.Contains(k, ":") {
			requests += d.Count
		}
		rows = append(rows, row{k, d})
	}
	if requests == 0 {
		return
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].d.TotalMs > rows[j].d.TotalMs })
	var b strings.Builder
	for i, r := range rows {
		if i == 12 {
			break
		}
		fmt.Fprintf(&b, "%s n=%d avg=%.0fms", r.key, r.d.Count, r.d.TotalMs/float64(r.d.Count))
		if r.d.Slow > 0 {
			fmt.Fprintf(&b, " slow=%d", r.d.Slow)
		}
		if r.d.Errors > 0 {
			fmt.Fprintf(&b, " err=%d", r.d.Errors)
		}
		if r.d.Bytes > 0 {
			fmt.Fprintf(&b, " %.1fMB", float64(r.d.Bytes)/1e6)
		}
		b.WriteString(" | ")
	}
	var in, out int64
	for id, t := range tun {
		in += t.BytesIn - tunBefore[id].BytesIn
		out += t.BytesOut - tunBefore[id].BytesOut
	}
	secs := window.Seconds()
	_, inflight := s.metrics.oldest()
	s.log.Info("metrics",
		"window_s", int(secs),
		"req_per_s", fmt.Sprintf("%.1f", float64(requests)/secs),
		"inflight", inflight,
		"db_waits", waits-waitsBefore,
		"db_wait_ms", (wait - waitBefore).Milliseconds(),
		"tunnel_in_mbit", fmt.Sprintf("%.1f", float64(in)*8/secs/1e6),
		"tunnel_out_mbit", fmt.Sprintf("%.1f", float64(out)*8/secs/1e6),
		"goroutines", runtime.NumGoroutine(),
		"top", strings.TrimSuffix(b.String(), " | "))
}

// checkStall writes all goroutine stacks to the data dir once a request has
// run for stallRequest, at most every stallDumpGap.
func (s *Server) checkStall() {
	o, n := s.metrics.oldest()
	if o.start.IsZero() || time.Since(o.start) < stallRequest {
		return
	}
	s.metrics.mu.Lock()
	if time.Since(s.metrics.lastDump) < stallDumpGap {
		s.metrics.mu.Unlock()
		return
	}
	s.metrics.lastDump = time.Now()
	s.metrics.mu.Unlock()

	dir := filepath.Join(s.cfg.DataDir, "debug")
	os.MkdirAll(dir, 0o755)
	p := filepath.Join(dir, "stall-"+time.Now().UTC().Format("20060102-150405")+".txt")
	f, err := os.Create(p)
	if err == nil {
		db := s.store.DBStats()
		fmt.Fprintf(f, "oldest request: %s for %s, %d in flight\ndb: %+v\n\n", o.route, time.Since(o.start).Round(time.Millisecond), n, db)
		pprof.Lookup("goroutine").WriteTo(f, 2)
		f.Close()
	}
	s.log.Warn("request stalled, goroutines dumped", "route", o.route, "age", time.Since(o.start).Round(time.Second).String(), "inflight", n, "file", p)
}

func (s *Server) handleDebugMetrics(w http.ResponseWriter, r *http.Request) {
	o, n := s.metrics.oldest()
	var oldest map[string]any
	if !o.start.IsZero() {
		oldest = map[string]any{"route": o.route, "age_ms": time.Since(o.start).Milliseconds()}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"since":      s.metrics.started,
		"routes":     s.metrics.snapshot(),
		"inflight":   n,
		"oldest":     oldest,
		"db":         s.store.DBStats(),
		"tunnels":    cloud.TunnelTrafficByServer(),
		"goroutines": runtime.NumGoroutine(),
	})
}
