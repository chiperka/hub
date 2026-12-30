package store

import (
	"context"
	"sort"
)

// BaselineRuns is how many runs of the default branch are searched for the last
// result of a test; reruns contain only some of the tests.
const BaselineRuns = 10

// BaselineResult is how a test ended the last time it ran on the default branch.
type BaselineResult struct {
	Status string `json:"status"`
	RunID  string `json:"run_id"`
	TestID int64  `json:"test_id"`
}

type testKey struct{ file, suite, name string }

// Baseline finds for each failed test of a run its latest earlier result on the
// branch. Tests that did not run there are left out.
func (s *Store) Baseline(ctx context.Context, run *Run, branch string) (map[int64]BaselineResult, error) {
	out := map[int64]BaselineResult{}
	if run.ProjectID == nil || branch == "" {
		return out, nil
	}
	missing := map[testKey][]int64{}
	err := s.eachResult(ctx, run.ID, func(k testKey, id int64, status string) {
		if status == StatusFailed || status == StatusError {
			missing[k] = append(missing[k], id)
		}
	})
	if err != nil || len(missing) == 0 {
		return out, err
	}
	earlier, err := s.runIDs(ctx, `SELECT id FROM runs WHERE project_id=? AND branch=? AND completed_at>0 AND started_at<? AND id<>?
		ORDER BY started_at DESC LIMIT ?`, *run.ProjectID, branch, run.StartedAt, run.ID, BaselineRuns)
	if err != nil {
		return nil, err
	}
	for _, runID := range earlier {
		if len(missing) == 0 {
			break
		}
		found := map[testKey]BaselineResult{}
		err := s.eachResult(ctx, runID, func(k testKey, id int64, status string) {
			if _, ok := missing[k]; ok && (status == StatusPassed || status == StatusFailed || status == StatusError) {
				found[k] = BaselineResult{Status: status, RunID: runID, TestID: id}
			}
		})
		if err != nil {
			return nil, err
		}
		for k, r := range found {
			for _, id := range missing[k] {
				out[id] = r
			}
			delete(missing, k)
		}
	}
	return out, nil
}

// UsualDuration is the median time of the last finished runs of the project with
// about as many tests, or 0 when there is none.
func (s *Store) UsualDuration(ctx context.Context, run *Run) (int64, error) {
	if run.ProjectID == nil || run.Total == 0 {
		return 0, nil
	}
	rows, err := s.db.QueryContext(ctx, `SELECT completed_at-started_at FROM runs WHERE project_id=? AND id<>? AND started_at<?
		AND status IN (?,?) AND total*10 BETWEEN ? AND ? ORDER BY started_at DESC LIMIT 5`,
		*run.ProjectID, run.ID, run.StartedAt, StatusPassed, StatusFailed, run.Total*8, run.Total*12)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	var all []int64
	for rows.Next() {
		var ms int64
		if err := rows.Scan(&ms); err != nil {
			return 0, err
		}
		all = append(all, ms)
	}
	if err := rows.Err(); err != nil || len(all) == 0 {
		return 0, err
	}
	sort.Slice(all, func(i, j int) bool { return all[i] < all[j] })
	return all[len(all)/2], nil
}

func (s *Store) runIDs(ctx context.Context, query string, args ...any) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

func (s *Store) eachResult(ctx context.Context, runID string, fn func(k testKey, id int64, status string)) error {
	rows, err := s.db.QueryContext(ctx, `SELECT s.file_path,s.name,t.name,t.id,t.status`+testFrom+` WHERE t.run_id=?`, runID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var k testKey
		var id int64
		var status string
		if err := rows.Scan(&k.file, &k.suite, &k.name, &id, &status); err != nil {
			return err
		}
		fn(k, id, status)
	}
	return rows.Err()
}
