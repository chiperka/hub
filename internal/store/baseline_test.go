package store

import (
	"context"
	"path/filepath"
	"testing"
)

func TestBaseline(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	ctx := context.Background()
	_, err = s.EnsureOrganization(ctx, "default", "Default")
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.EnsureProject(ctx, 1, "demo", "Demo")
	if err != nil {
		t.Fatal(err)
	}
	started := int64(1000)
	// Finished runs with tests that ended as given, each started after the previous one.
	run := func(id, branch string, results map[string]string) (*Run, map[string]int64) {
		t.Helper()
		suite := NewSuite{Name: "s", FilePath: "tests/a.chiperka"}
		for _, name := range []string{"broken", "flaky", "fresh"} {
			if results[name] != "" {
				suite.Tests = append(suite.Tests, NewTest{UUID: id + name, Name: name, Skipped: true, Definition: []byte("{}")})
			}
		}
		started += 1000
		r := &Run{ID: id, OrgID: 1, ProjectID: &p.ID, Origin: Origin{Branch: branch}}
		if err := s.CreateRun(ctx, r, []NewSuite{suite}); err != nil {
			t.Fatal(err)
		}
		tests, err := s.ListRunTests(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		ids := map[string]int64{}
		for _, x := range tests {
			ids[x.Name] = x.ID
			if err := s.FinishTest(ctx, x.ID, results[x.Name], "", 5); err != nil {
				t.Fatal(err)
			}
		}
		if _, _, err := s.RefreshRun(ctx, id); err != nil {
			t.Fatal(err)
		}
		if _, err := s.db.Exec(`UPDATE runs SET started_at=?, completed_at=?, status='failed' WHERE id=?`, started, started+400, id); err != nil {
			t.Fatal(err)
		}
		r, err = s.GetRun(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return r, ids
	}
	run("old", "main", map[string]string{"broken": "failed", "flaky": "failed"})
	_, passed := run("full", "main", map[string]string{"broken": "failed", "flaky": "passed"})
	_, again := run("rerun", "main", map[string]string{"broken": "error"}) // a re-run has only some tests
	run("other", "feat/other", map[string]string{"broken": "passed", "flaky": "failed", "fresh": "passed"})
	r, ids := run("mine", "feat/x", map[string]string{"broken": "failed", "flaky": "failed", "fresh": "failed"})
	run("later", "main", map[string]string{"broken": "passed", "flaky": "failed", "fresh": "passed"})

	got, err := s.Baseline(ctx, r, "main")
	if err != nil {
		t.Fatal(err)
	}
	if want := (BaselineResult{Status: "error", RunID: "rerun", TestID: again["broken"]}); got[ids["broken"]] != want {
		t.Errorf("broken: %+v, want %+v", got[ids["broken"]], want)
	}
	if want := (BaselineResult{Status: "passed", RunID: "full", TestID: passed["flaky"]}); got[ids["flaky"]] != want {
		t.Errorf("flaky: %+v, want %+v", got[ids["flaky"]], want)
	}
	if _, ok := got[ids["fresh"]]; ok || len(got) != 2 {
		t.Errorf("a test that has not run on the branch has a baseline: %+v", got)
	}
	// Only the run of the same size counts, not the smaller ones.
	if ms, err := s.UsualDuration(ctx, r); err != nil || ms != 400 {
		t.Errorf("usual duration: %d, %v", ms, err)
	}
	if ms, _ := s.UsualDuration(ctx, &Run{ID: "x", ProjectID: &p.ID, StartedAt: started + 9000, Total: 100}); ms != 0 {
		t.Errorf("usual duration of a run larger than any: %d", ms)
	}
}
