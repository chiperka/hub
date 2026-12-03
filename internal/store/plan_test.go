package store

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

// Worker requests and the worker list must not read the job history: on a
// hub with months of runs that took ~140 ms per request and held the only
// database connection.
func TestWorkerQueriesUseIndexes(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "p.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	plan := func(q string, args ...any) string {
		rows, err := s.db.QueryContext(context.Background(), "EXPLAIN QUERY PLAN "+q, args...)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var a, b, c int
			var d string
			rows.Scan(&a, &b, &c, &d)
			out = append(out, d)
		}
		return strings.Join(out, "; ")
	}
	if p := plan(`SELECT ` + workerCols + ` FROM workers w WHERE w.id=?`, "w"); strings.Count(p, "COVERING INDEX idx_jobs_worker") != 3 {
		t.Errorf("worker job counts must use idx_jobs_worker: %s", p)
	}
	if p := plan(`SELECT ` + workerBaseCols + `,0,0,0 FROM workers w WHERE w.token_id=?`, 1); strings.Contains(p, "jobs") {
		t.Errorf("worker auth must not touch jobs: %s", p)
	}
	if p := plan(`SELECT worker_id,COUNT(*) FROM jobs WHERE run_id=? GROUP BY worker_id`, "r"); !strings.Contains(p, "idx_jobs_run") {
		t.Errorf("jobs of a run must use idx_jobs_run: %s", p)
	}
}
