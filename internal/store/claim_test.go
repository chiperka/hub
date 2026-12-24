package store

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "hub.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func mustExec(t *testing.T, s *Store, q string, args ...any) {
	t.Helper()
	if _, err := s.db.Exec(q, args...); err != nil {
		t.Fatal(err)
	}
}

// addRun inserts a run with one suite, test and pending job per weight.
func addRun(t *testing.T, s *Store, id string, weights ...int) {
	t.Helper()
	mustExec(t, s, `INSERT INTO runs(id,status,started_at) VALUES(?,'running',1)`, id)
	for i, w := range weights {
		mustExec(t, s, `INSERT INTO suites(run_id,name) VALUES(?,?)`, id, fmt.Sprint(i))
		mustExec(t, s, `INSERT INTO tests(uuid,run_id,suite_id,name,status,definition) VALUES(?,?,(SELECT MAX(id) FROM suites),?,'pending','{}')`,
			fmt.Sprintf("%s-%d", id, i), id, fmt.Sprint(i))
		mustExec(t, s, `INSERT INTO jobs(run_id,test_id,status,dag,weight,created_at) VALUES(?,(SELECT MAX(id) FROM tests),'pending','{}',?,1)`, id, w)
	}
}

func repeat(w, n int) []int {
	out := make([]int, n)
	for i := range out {
		out[i] = w
	}
	return out
}

// worker claims one job at a time like the real one and finishes the oldest.
type testWorker struct {
	t      *testing.T
	s      *Store
	active []Job
}

func newTestWorker(t *testing.T, s *Store, capacity int) *testWorker {
	mustExec(t, s, `INSERT INTO workers(id,name,status,capacity,created_at) VALUES('w','w','online',?,1)`, capacity)
	return &testWorker{t: t, s: s}
}

func (w *testWorker) fill(capacity int) (runs []string) {
	for {
		free := capacity
		for _, j := range w.active {
			free -= j.Weight
		}
		if free <= 0 {
			return runs
		}
		jobs, err := w.s.ClaimJobs(context.Background(), "w", 1, free, func() string { return "t" })
		if err != nil {
			w.t.Fatal(err)
		}
		if len(jobs) == 0 {
			return runs
		}
		w.active = append(w.active, jobs...)
		runs = append(runs, jobs[0].RunID)
	}
}

func (w *testWorker) finishOldest() {
	mustExec(w.t, w.s, `UPDATE jobs SET status='completed' WHERE id=?`, w.active[0].ID)
	w.active = w.active[1:]
}

// An older run with only heavy tests left used to wait until a newer run had no
// light test that fitted the capacity first.
func TestLightJobsDoNotStarveHeavyOnes(t *testing.T) {
	s := openTestStore(t)
	w := newTestWorker(t, s, 32)
	addRun(t, s, "new", repeat(6, 100)...)
	w.fill(32)
	addRun(t, s, "old", repeat(24, 10)...)

	started := 0
	for i := 0; i < 40 && started < 10; i++ {
		w.finishOldest()
		for _, run := range w.fill(32) {
			if run == "old" {
				started++
			}
		}
	}
	if started != 10 {
		t.Fatalf("only %d of 10 heavy jobs started while light ones kept coming", started)
	}
}

func TestRunWithFewestPendingJobsGoesFirst(t *testing.T) {
	s := openTestStore(t)
	w := newTestWorker(t, s, 4)
	addRun(t, s, "big", repeat(1, 20)...)
	addRun(t, s, "small", 1, 1, 1)
	if got := strings.Join(w.fill(4), " "); got != "small small small big" {
		t.Fatalf("claimed %q", got)
	}
}

func TestPickJobs(t *testing.T) {
	cands := func(weights ...int) (out []claimCandidate) {
		for i, w := range weights {
			out = append(out, claimCandidate{int64(i + 1), w})
		}
		return out
	}
	for _, c := range []struct {
		name                  string
		cands                 []claimCandidate
		active                []int
		count, free, capacity int
		want                  string
	}{
		{"no weight limit", cands(50, 1), nil, 5, 0, 0, "[1 2]"},
		{"fills the capacity left beside heavy jobs", cands(24, 24, 6, 6), nil, 5, 32, 32, "[1 3]"},
		{"light jobs leave room for the waiting one", cands(24, 6), []int{6, 6, 6, 6}, 5, 8, 32, "[]"},
		{"too heavy job waits for an idle worker", cands(40, 1), []int{4}, 5, 28, 32, "[]"},
		{"too heavy job runs alone", cands(40, 1), nil, 5, 32, 32, "[1]"},
		{"a job claimed in the batch counts as load", cands(4, 40, 1), nil, 5, 32, 32, "[1]"},
		{"overcommitted worker", cands(24, 2), []int{24, 14}, 5, 4, 32, "[2]"},
	} {
		if got := fmt.Sprint(pickJobs(c.cands, c.active, c.count, c.free, c.capacity)); got != c.want {
			t.Errorf("%s: got %s, want %s", c.name, got, c.want)
		}
	}
}
