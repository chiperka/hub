package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"chiperka-hub/internal/store"
)

// newAuthHarness is a hub with login on. The first account is ann@x.cz.
func newAuthHarness(t *testing.T) (*harness, *client) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	s := New(Config{DataDir: dir, Version: "test"}, st, nil)
	if err := s.EnsureOrganization(context.Background(), "Geomat"); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)
	h := &harness{t: t, srv: srv, s: s}
	ann := &client{h: h}
	ann.want(200, "POST", "/api/auth/setup", map[string]string{"email": "ann@x.cz", "password": "password1"}, nil)
	return h, ann
}

// client is a signed-in browser, or a CLI when it has a token.
type client struct {
	h      *harness
	cookie *http.Cookie
	token  string
}

func (c *client) want(status int, method, path string, body, out any) {
	c.h.t.Helper()
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest(method, c.h.srv.URL+path, strings.NewReader(string(b)))
	if c.cookie != nil {
		req.AddCookie(c.cookie)
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		c.h.t.Fatal(err)
	}
	defer res.Body.Close()
	for _, k := range res.Cookies() {
		if k.Name == sessionCookie {
			c.cookie = k
		}
	}
	if res.StatusCode != status {
		c.h.t.Fatalf("%s %s: status %d, want %d", method, path, res.StatusCode, status)
	}
	if out != nil {
		if err := json.NewDecoder(res.Body).Decode(out); err != nil {
			c.h.t.Fatal(err)
		}
	}
}

func (h *harness) login(email string) *client {
	h.t.Helper()
	c := &client{h: h}
	c.want(200, "POST", "/api/auth/login", map[string]string{"email": email, "password": "password1"}, nil)
	return c
}

func (c *client) apiToken(org string) *client {
	c.h.t.Helper()
	var out struct{ Token string }
	c.want(201, "POST", "/api/tokens", map[string]string{"name": "ci", "organization": org}, &out)
	return &client{h: c.h, token: out.Token}
}

func (c *client) startRun(slug string) string {
	c.h.t.Helper()
	var p struct{ ID int64 }
	c.want(200, "GET", "/api/projects/resolve?slug="+slug, nil, &p)
	var req map[string]any
	json.Unmarshal([]byte(suiteJSON), &req)
	req["project_id"] = p.ID
	var run struct{ ID string }
	c.want(201, "POST", "/api/runs", req, &run)
	return run.ID
}

func TestOrganizationsAreSeparate(t *testing.T) {
	h, ann := newAuthHarness(t)
	ann.want(201, "POST", "/api/users", map[string]string{"email": "bob@x.cz", "password": "password1"}, nil)
	bob := h.login("bob@x.cz")
	bob.want(201, "POST", "/api/orgs", map[string]string{"name": "Nový Tým"}, nil)

	ci := ann.apiToken("geomat")
	runID := ci.startRun("geobase")
	run, tests := h.runTests(ann, runID)
	if run.ProjectSlug != "geobase" {
		t.Fatalf("run: %+v", run)
	}
	test := strconv.FormatInt(tests[0].ID, 10)
	job := strconv.FormatInt(tests[0].JobID, 10)

	paths := []string{
		"GET /api/orgs/geomat", "PATCH /api/orgs/geomat", "DELETE /api/orgs/geomat", "GET /api/orgs/geomat/members", "POST /api/orgs/geomat/members",
		"DELETE /api/orgs/geomat/members/1",
		"GET /api/projects/geobase", "GET /api/projects/geobase/settings", "PUT /api/projects/geobase/settings", "GET /api/projects/geobase/collection",
		"POST /api/projects/geobase/runs", "GET /api/projects/geobase/branches", "GET /api/projects/geobase/variables", "POST /api/projects/geobase/settings/check",
		"DELETE /api/projects/" + strconv.FormatInt(*run.ProjectID, 10),
		"GET /api/runs/" + runID, "DELETE /api/runs/" + runID, "POST /api/runs/" + runID + "/stop", "POST /api/runs/" + runID + "/rerun",
		"POST /api/runs/" + runID + "/snapshots", "GET /api/runs/" + runID + "/snapshots/a", "GET /api/runs/" + runID + "/performance", "GET /api/runs/" + runID + "/baseline",
		"GET /api/runs/" + runID + "/report.xml", "GET /api/runs/" + runID + "/report.html", "GET /api/runs/" + runID + "/report.zip", "GET /api/runs/" + runID + "/artifacts.zip",
		"GET /api/events/runs?id=" + runID, "GET /api/events/ui?run=" + runID, "GET /api/cloud/runs/" + runID,
		"GET /api/tests/" + test, "GET /api/tests/" + test + "/logs", "GET /api/tests/" + test + "/artifacts/a", "GET /api/tests/" + test + "/http/execute/body",
		"POST /api/tests/" + test + "/rerun", "GET /api/jobs/" + job,
		"GET /api/results/runs/cr-" + runID, "GET /api/results/tests/" + tests[0].UUID, "GET /api/results/tests/" + tests[0].UUID + "/artifacts/a",
	}
	for _, p := range paths {
		method, path, _ := strings.Cut(p, " ")
		bob.want(404, method, path, map[string]any{}, nil)
	}
	bob.want(403, "GET", "/api/projects/resolve?slug=geobase", nil, nil)
	bob.want(400, "POST", "/api/runs", map[string]any{"project_id": run.ProjectID, "suites": []any{map[string]any{"tests": []any{map[string]any{"name": "a"}}}}}, nil)
	bob.want(409, "POST", "/api/projects", map[string]string{"slug": "geobase"}, nil)
	bob.want(403, "POST", "/api/projects", map[string]string{"slug": "other", "organization": "geomat"}, nil)
	bob.want(404, "POST", "/api/tokens", map[string]string{"name": "x", "organization": "geomat"}, nil)
	bob.want(404, "DELETE", "/api/tokens/1", nil, nil)

	for who, want := range map[*client]int{ann: 1, bob: 0, ci: 1, bob.apiToken("novy-tym"): 0} {
		var projects, jobs, results []any
		var runs struct{ Runs []any }
		var overview struct {
			Stats store.Stats
			Runs  []any `json:"recent_runs"`
		}
		who.want(200, "GET", "/api/projects", nil, &projects)
		who.want(200, "GET", "/api/runs", nil, &runs)
		who.want(200, "GET", "/api/jobs", nil, &jobs)
		who.want(200, "GET", "/api/results/runs", nil, &results)
		who.want(200, "GET", "/api/overview", nil, &overview)
		got := []int{len(projects), len(runs.Runs), len(jobs), len(results), len(overview.Runs), overview.Stats.Runs24h, overview.Stats.ActiveRuns, overview.Stats.QueuePending}
		for i, n := range got {
			if n != want {
				t.Errorf("list %d has %d items, want %d (%v)", i, n, want, got)
			}
		}
	}

	// Runs stay with the organization when their project is deleted.
	ann.want(200, "DELETE", "/api/projects/"+strconv.FormatInt(*run.ProjectID, 10), nil, nil)
	ann.want(200, "GET", "/api/runs/"+runID, nil, nil)
	bob.want(404, "GET", "/api/runs/"+runID, nil, nil)
}

func (h *harness) runTests(c *client, runID string) (store.Run, []store.Test) {
	h.t.Helper()
	var out struct {
		Run   store.Run
		Tests []store.Test
	}
	c.want(200, "GET", "/api/runs/"+runID, nil, &out)
	return out.Run, out.Tests
}

func TestProjectSlugMayNameTheOrganization(t *testing.T) {
	_, ann := newAuthHarness(t)
	ann.want(201, "POST", "/api/orgs", map[string]string{"name": "Second"}, nil)
	var p store.Project
	ann.want(200, "GET", "/api/projects/resolve?slug=second/app", nil, &p)
	if p.Slug != "app" || p.Org != "second" {
		t.Fatalf("project: %+v", p)
	}
	ann.want(200, "GET", "/api/projects/resolve?slug=app", nil, nil)
	ann.want(404, "GET", "/api/projects/resolve?slug=geomat/app", nil, nil)
	ann.want(403, "GET", "/api/projects/resolve?slug=nowhere/new", nil, nil)
	// A token creates projects in its own organization only.
	ci := ann.apiToken("second")
	ci.want(200, "GET", "/api/projects/resolve?slug=api", nil, &p)
	if p.Org != "second" {
		t.Fatalf("project: %+v", p)
	}
	ci.want(403, "GET", "/api/projects/resolve?slug=geomat/web", nil, nil)
}

func TestMembers(t *testing.T) {
	h, ann := newAuthHarness(t)
	add := func(status int, body map[string]string) {
		t.Helper()
		ann.want(status, "POST", "/api/orgs/geomat/members", body, nil)
	}
	add(422, map[string]string{"email": "bob@x.cz"})
	add(400, map[string]string{"email": "bob@x.cz", "password": "short"})
	add(201, map[string]string{"email": "Bob@x.cz", "name": "Bob", "password": "password1"})
	add(409, map[string]string{"email": "bob@x.cz"})

	bob := h.login("bob@x.cz")
	var members []store.Member
	bob.want(200, "GET", "/api/orgs/geomat/members", nil, &members)
	if len(members) != 2 || members[1].Name != "Bob" || members[1].Email != "bob@x.cz" {
		t.Fatalf("members: %+v", members)
	}
	bob.want(200, "DELETE", "/api/orgs/geomat/members/"+strconv.FormatInt(members[0].ID, 10), nil, nil)
	ann.want(404, "GET", "/api/orgs/geomat", nil, nil) // at once, in an open session
	bob.want(409, "DELETE", "/api/orgs/geomat/members/"+strconv.FormatInt(members[1].ID, 10), nil, nil)
	ann.want(409, "DELETE", "/api/users/"+strconv.FormatInt(members[1].ID, 10), nil, nil) // the only member

	// An existing account needs no password, and keeps the one it has.
	bob.want(201, "POST", "/api/orgs/geomat/members", map[string]string{"email": "ann@x.cz", "password": "password2"}, nil)
	h.login("ann@x.cz")
}

func TestTokensCannotManageAccess(t *testing.T) {
	_, ann := newAuthHarness(t)
	ci := ann.apiToken("")
	for _, p := range []string{
		"GET /api/users", "POST /api/users", "DELETE /api/users/1", "GET /api/tokens", "POST /api/tokens", "DELETE /api/tokens/1",
		"POST /api/orgs", "PATCH /api/orgs/geomat", "DELETE /api/orgs/geomat", "GET /api/orgs/geomat/members", "POST /api/orgs/geomat/members", "DELETE /api/orgs/geomat/members/1",
	} {
		method, path, _ := strings.Cut(p, " ")
		ci.want(403, method, path, map[string]string{"name": "x", "email": "eve@x.cz", "password": "password1"}, nil)
	}
	ci.want(400, "PUT", "/api/me", map[string]string{"name": "x"}, nil)
}

func TestProfileName(t *testing.T) {
	_, ann := newAuthHarness(t)
	name := func() string {
		var state struct{ Principal Principal }
		ann.want(200, "GET", "/api/auth/state", nil, &state)
		return state.Principal.Name
	}
	if name() != "ann@x.cz" {
		t.Fatalf("name before: %q", name())
	}
	ann.want(200, "PUT", "/api/me", map[string]string{"name": "  Ann Žluťoučká "}, nil)
	if name() != "Ann Žluťoučká" {
		t.Fatalf("name after: %q", name())
	}
	if run, _ := ann.h.runTests(ann, ann.startRun("p")); run.CreatedBy != "Ann Žluťoučká" {
		t.Fatalf("created by %q", run.CreatedBy)
	}
	ann.want(400, "PUT", "/api/me", map[string]string{"name": strings.Repeat("x", 101)}, nil)
}

func TestDeleteOrganization(t *testing.T) {
	_, ann := newAuthHarness(t)
	ann.want(409, "DELETE", "/api/orgs/geomat", nil, nil) // the last one
	ann.want(201, "POST", "/api/orgs", map[string]string{"name": "Second"}, nil)
	ann.want(409, "POST", "/api/orgs", map[string]string{"name": "Second"}, nil)
	ann.want(400, "POST", "/api/orgs", map[string]string{"name": "Bad", "slug": "a/b"}, nil)
	ci := ann.apiToken("second")
	ann.want(201, "POST", "/api/projects", map[string]string{"slug": "app", "organization": "second"}, nil)
	ann.want(409, "DELETE", "/api/orgs/second", nil, nil)
	var p store.Project
	ann.want(200, "GET", "/api/projects/resolve?slug=app", nil, &p)
	ann.want(200, "DELETE", "/api/projects/"+strconv.FormatInt(p.ID, 10), nil, nil)
	ann.want(200, "DELETE", "/api/orgs/second", nil, nil)
	ci.want(401, "GET", "/api/projects", nil, nil)
}

func TestSlugify(t *testing.T) {
	for in, want := range map[string]string{"Geomat": "geomat", "Nový Tým s.r.o.": "novy-tym-s-r-o", " -- ": "", "A  &  B": "a-b"} {
		if got := slugify(in); got != want {
			t.Errorf("slugify(%q) = %q, want %q", in, got, want)
		}
	}
}
