package store

import (
	"context"
	"encoding/json"
)

// SaveProjectSettings replaces the name, configuration and encrypted secrets of a project.
func (s *Store) SaveProjectSettings(ctx context.Context, id int64, name, config, secrets string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE projects SET name=?,config=?,secrets=? WHERE id=?`, name, config, secrets, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// RunBranch is a branch with runs and its latest one.
type RunBranch struct {
	Name string `json:"name"`
	Runs int    `json:"runs"`
	Last *Run   `json:"last"`
}

// RunBranches lists the branches of a project that have runs, the latest first.
func (s *Store) RunBranches(ctx context.Context, projectID int64, limit int) ([]RunBranch, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT branch,COUNT(*),MAX(started_at) FROM runs WHERE project_id=? AND branch<>''
		GROUP BY branch ORDER BY 3 DESC LIMIT ?`, projectID, limit)
	if err != nil {
		return nil, err
	}
	out := []RunBranch{}
	for rows.Next() {
		var b RunBranch
		var at int64
		if err := rows.Scan(&b.Name, &b.Runs, &at); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, b)
	}
	rows.Close()
	for i := range out {
		if runs, _, err := s.ListRuns(ctx, RunFilter{ProjectID: projectID, Branch: out[i].Name, Limit: 1}); err == nil && len(runs) > 0 {
			out[i].Last = &runs[0]
		}
	}
	return out, rows.Err()
}

// TestResult is the outcome of a test, without its definition.
type TestResult struct {
	File       string `json:"-"`
	Name       string `json:"-"`
	TestID     int64  `json:"test_id"`
	RunID      string `json:"run_id"`
	Status     string `json:"status"`
	DurationMs int64  `json:"duration_ms"`
}

// ListRunResults reads only the columns stored before the large definition.
func (s *Store) ListRunResults(ctx context.Context, runID string) ([]TestResult, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT s.file_path,t.name,t.id,t.run_id,t.status,t.duration_ms`+testFrom+` WHERE t.run_id=?`, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TestResult{}
	for rows.Next() {
		var r TestResult
		if err := rows.Scan(&r.File, &r.Name, &r.TestID, &r.RunID, &r.Status, &r.DurationMs); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// RunsWithoutOrigin lists runs whose commit is unknown, with the definition of
// one test that uses services: its images can name the commit.
func (s *Store) RunsWithoutOrigin(ctx context.Context) (map[string]json.RawMessage, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT r.id,COALESCE((SELECT t.definition FROM tests t WHERE t.run_id=r.id AND t.definition LIKE '%"image"%' LIMIT 1),'')
		FROM runs r WHERE r.origin=''`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]json.RawMessage{}
	for rows.Next() {
		var id, def string
		if err := rows.Scan(&id, &def); err != nil {
			return nil, err
		}
		if def != "" {
			out[id] = json.RawMessage(def)
		}
	}
	return out, rows.Err()
}

func (s *Store) SetRunOrigin(ctx context.Context, runID string, o Origin) error {
	_, err := s.db.ExecContext(ctx, `UPDATE runs SET branch=?,commit_sha=?,origin=? WHERE id=?`, o.Branch, o.Commit, originJSON(o), runID)
	return err
}
