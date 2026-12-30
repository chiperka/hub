package server

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"chiperka-hub/internal/model"
	"chiperka-hub/internal/store"
)

const (
	commitNew = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	commitOld = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

var repoFiles = map[string]string{
	".chiperka/chiperka.yaml": "discovery: [./.chiperka/tests, ./.chiperka/services]\n",
	".chiperka/services/web.chiperka": `kind: Service
metadata: {name: web}
spec:
  image: $CHIPERKA_WEB_IMAGE
`,
	".chiperka/tests/endpoints.chiperka": `kind: Endpoint
metadata: {name: get-list, description: Lists everything}
spec:
  service: web
  endpoint: {method: get, url: /, response: {statusCode: 200, body: {jsonPath: [{path: $.id, description: Its number}]}}}
---
kind: Endpoint
metadata: {name: clean}
spec:
  service: web
  command: {cmd: bin/clean, args: [{name: --all}]}
---
kind: Endpoint
metadata: {name: clean}
spec: {command: {cmd: bin/other}}
`,
	".chiperka/tests/a.chiperka": `kind: Test
metadata: {name: list}
spec:
  endpoint: get-list
  services: [{ref: web}]
  execution: {executor: http, target: "http://web", request: {method: GET, url: /}}
  assertions:
    - response: {statusCode: 200, body: {snapshot: ./snap/list.json}}
---
kind: Test
metadata: {name: detail}
spec:
  services: [{ref: web}]
  execution: {executor: http, target: "http://web", request: {method: GET, url: /1}}
  assertions:
    - response: {statusCode: 200}
`,
	".chiperka/tests/snap/list.json":  `[1]`,
	".chiperka/tests/broken.chiperka": "kind: Nonsense\n",
}

// fakeForge is GitLab and its registry on one address. Only commitOld has images.
func fakeForge(t *testing.T) (*httptest.Server, *int) {
	archives := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/v2/") {
			if u, p, _ := r.BasicAuth(); u != "chiperka" || p != "tok" {
				w.Header().Set("WWW-Authenticate", `Basic realm="r"`)
				w.WriteHeader(401)
			} else if !strings.Contains(r.URL.Path, commitOld) {
				w.WriteHeader(404)
			}
			return
		}
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(401)
			return
		}
		api := strings.TrimPrefix(r.URL.EscapedPath(), "/api/v4/projects/group%2Fapp")
		reply := func(v any) { json.NewEncoder(w).Encode(v) }
		commit := func(id string) map[string]string {
			return map[string]string{"id": id, "title": "Title", "author_name": "Someone"}
		}
		switch {
		case api == "":
			reply(map[string]string{"default_branch": "main"})
		case api == "/repository/branches":
			reply([]any{map[string]any{"name": "feat/x", "commit": commit(commitNew)}})
		case api == "/repository/commits":
			reply([]any{commit(commitNew), commit(commitOld)})
		case api == "/repository/commits/main", api == "/repository/commits/feat%2Fx", strings.HasSuffix(api, commitNew):
			reply(commit(commitNew))
		case strings.HasSuffix(api, commitOld):
			reply(commit(commitOld))
		case api == "/merge_requests":
			reply([]any{map[string]int{"iid": 7}})
		case api == "/repository/archive.tar.gz":
			archives++
			gz := gzip.NewWriter(w)
			tw := tar.NewWriter(gz)
			for name, body := range repoFiles {
				tw.WriteHeader(&tar.Header{Name: "app-x/" + name, Typeflag: tar.TypeReg, Mode: 0o644, Size: int64(len(body))})
				tw.Write([]byte(body))
			}
			tw.Close()
			gz.Close()
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &archives
}

func (h *harness) connect(forge *httptest.Server) {
	h.t.Helper()
	h.do("POST", "/api/projects", "", map[string]string{"slug": "demo"}, nil)
	host := strings.TrimPrefix(forge.URL, "http://")
	code := h.do("PUT", "/api/projects/demo/settings", "", map[string]any{
		"repository_token": "tok",
		"config": map[string]any{
			"repository": map[string]any{"url": forge.URL + "/group/app/-/tree/main"},
			"registry":   map[string]any{"host": host, "same_token": true},
			"variables":  map[string]string{"CHIPERKA_WEB_IMAGE": host + "/group/app/{branch}:{commit}-web"},
		}}, nil)
	if code != 200 {
		h.t.Fatalf("settings: %d", code)
	}
}

func TestProjectSettingsKeepTokensInside(t *testing.T) {
	h := newHarness(t)
	forge, _ := fakeForge(t)
	h.connect(forge)

	var raw json.RawMessage
	h.do("GET", "/api/projects/demo/settings", "", nil, &raw)
	if strings.Contains(string(raw), `"tok"`) || !strings.Contains(string(raw), `"repository_token":true`) {
		t.Fatalf("settings reveal the token or lost it: %s", raw)
	}
	p, _ := h.s.store.GetProjectBySlug(context.Background(), "demo")
	if p.Secrets == "" || strings.Contains(p.Secrets+p.Config, `"tok"`) {
		t.Fatalf("stored in the clear: %q %q", p.Secrets, p.Config)
	}
	if st, err := os.Stat(filepath.Join(h.s.cfg.DataDir, "secret.key")); err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("key file: %v %v", st, err)
	}

	put := func(repo, registry string) int {
		return h.do("PUT", "/api/projects/demo/settings", "", map[string]any{"config": map[string]any{
			"repository": map[string]any{"url": repo}, "registry": map[string]any{"host": registry, "same_token": true}}}, nil)
	}
	host := strings.TrimPrefix(forge.URL, "http://")
	if code := put("https://evil.example/group/app", host); code != 400 {
		t.Errorf("a saved token went to another GitLab: %d", code)
	}
	if code := put(forge.URL+"/group/app", "evil.example"); code != 400 {
		t.Errorf("a saved token went to another registry: %d", code)
	}
	if code := put(forge.URL+"/group/other", host); code != 200 {
		t.Errorf("another project on the same server: %d", code)
	}

	var check map[string]connectionCheck
	h.connect(forge)
	h.do("POST", "/api/projects/demo/settings/check", "", nil, &check)
	if check["repository"].Status != "ok" || check["registry"].Status != "unknown" {
		t.Errorf("check: %+v", check)
	}
}

func TestProjectCollectionAndRun(t *testing.T) {
	h := newHarness(t)
	forge, archives := fakeForge(t)
	h.connect(forge)
	h.do("POST", "/api/projects/demo/settings/check", "", nil, nil)

	var col struct {
		Branch      string
		Tests       []collectionTest
		Endpoints   []collectionEndpoint
		Services    []collectionService
		Images      []imageCheck
		Errors      []string
		Undefined   []string
		Alternative *struct{ ID string }
	}
	if code := h.do("GET", "/api/projects/demo/collection?branch=feat/x", "", nil, &col); code != 200 {
		t.Fatalf("collection: %d", code)
	}
	if len(col.Tests) != 2 || len(col.Errors) != 2 || len(col.Undefined) != 0 {
		t.Fatalf("collection: %+v", col)
	}
	if len(col.Endpoints) != 2 || col.Tests[0].Endpoint != "get-list" || col.Tests[1].Endpoint != "" {
		t.Fatalf("endpoints: %+v", col.Endpoints)
	}
	if e := col.Endpoints[0]; e.Method != "GET" || e.URL != "/" || e.Service != "web" || e.StatusCode != 200 || len(e.Response) != 1 {
		t.Errorf("HTTP endpoint: %+v", e)
	}
	if e := col.Endpoints[1]; e.Command != "bin/clean" || len(e.Args) != 1 || e.Method != "" {
		t.Errorf("command: %+v", e)
	}
	if len(col.Services) != 1 || col.Services[0].Name != "web" || col.Services[0].Tests != 2 || !strings.HasSuffix(col.Services[0].Image, "-web") {
		t.Errorf("services: %+v", col.Services)
	}
	if len(col.Images) != 1 || col.Images[0].Status != "missing" || !strings.Contains(col.Images[0].Image, "/feat-x:"+commitNew+"-web") {
		t.Fatalf("images: %+v", col.Images)
	}
	if col.Alternative == nil || col.Alternative.ID != commitOld {
		t.Fatalf("alternative: %+v", col.Alternative)
	}

	run := func(body map[string]any) (string, int) {
		var out struct{ ID string }
		code := h.do("POST", "/api/projects/demo/runs", "", body, &out)
		return out.ID, code
	}
	if _, code := run(map[string]any{"branch": "feat/x"}); code != 400 {
		t.Errorf("ran without images: %d", code)
	}
	if _, code := run(map[string]any{"branch": "feat/x", "commit": commitOld, "tests": []any{}}); code != 400 {
		t.Errorf("an empty selection ran something: %d", code)
	}
	if _, code := run(map[string]any{"branch": "feat/x", "commit": commitOld, "tests": []any{map[string]string{"file": "x", "name": "gone"}, map[string]string{"file": ".chiperka/tests/a.chiperka", "name": "list"}}}); code != 400 {
		t.Errorf("ran although a selected test is missing: %d", code)
	}
	id, code := run(map[string]any{"branch": "feat/x", "commit": commitOld, "tests": []any{map[string]string{"file": ".chiperka/tests/a.chiperka", "name": "list"}}})
	if code != 201 {
		t.Fatalf("run: %d", code)
	}
	r, err := h.s.store.GetRun(context.Background(), id)
	if err != nil || r.Total != 1 || !r.SnapshotsReady || r.Source != "ui" {
		t.Fatalf("run: %+v %v", r, err)
	}
	if o := r.Origin; o.Branch != "feat/x" || o.Commit != commitOld || o.MergeRequest != "7" || o.DefaultBranch != "main" || o.Guessed {
		t.Errorf("origin: %+v", o)
	}
	if b, err := os.ReadFile(filepath.Join(h.s.snapshotDir(id), ".chiperka/tests/snap/list.json")); err != nil || string(b) != "[1]" {
		t.Errorf("snapshot: %q %v", b, err)
	}
	// The registry login of the project outlives the run, so re-runs can pull too.
	h.s.registry.Delete(id)
	p, _ := h.s.store.GetProjectBySlug(context.Background(), "demo")
	if a := h.s.registryAuth(context.Background(), id, p.ID); len(a) != 1 || a[0].Password != "tok" {
		t.Errorf("registry login: %+v", a)
	}
	h.do("GET", "/api/projects/demo/collection?branch=feat/x", "", nil, &col)
	for _, c := range col.Tests {
		if (c.Last != nil) != (c.Name == "list") {
			t.Errorf("last result of %s: %+v", c.Name, c.Last)
		}
	}
	if *archives != 2 { // main for the check, one per commit
		t.Errorf("downloaded %d archives", *archives)
	}
	var vars struct {
		Variables []struct {
			Name     string
			Services []string
		}
	}
	if code := h.do("GET", "/api/projects/demo/variables", "", nil, &vars); code != 200 || len(vars.Variables) != 1 || vars.Variables[0].Services[0] != "web" {
		t.Errorf("variables: %d %+v", code, vars)
	}
	var page struct {
		Branches []store.RunBranch
		Runs     []store.Run
	}
	if h.do("GET", "/api/projects/demo", "", nil, &page); len(page.Branches) != 1 || len(page.Runs) != 1 {
		t.Errorf("overview: %+v", page)
	}
}

func TestLastLargeRun(t *testing.T) {
	if lastLargeRun(nil) != nil {
		t.Error("a run out of nothing")
	}
	if r := lastLargeRun([]store.Run{{ID: "rerun", Total: 1}, {ID: "full", Total: 100}, {ID: "older", Total: 99}}); r.ID != "full" {
		t.Error(r.ID)
	}
}

func TestGuessOrigin(t *testing.T) {
	img := "registry.gitlab.com/geomat/app/server/feat-x:" + commitNew + "-php-test"
	o := guessOrigin([]model.Service{{Image: "nginx"}, {Image: img}})
	if o.Commit != commitNew || o.Branch != "feat-x" || o.RepositoryURL != "https://gitlab.com/geomat/app/server" || !o.Guessed {
		t.Fatalf("%+v", o)
	}
	if got := imageTemplate(img, o); got != "registry.gitlab.com/geomat/app/server/{branch}:{commit}-php-test" {
		t.Error(got)
	}
	if o := guessOrigin([]model.Service{{Image: "nginx:1.27"}}); o.Commit != "" {
		t.Errorf("%+v", o)
	}
	if s := branchSlug("GEO-1092/Ábc_"); s != "geo-1092--bc" {
		t.Error(s)
	}
	if o := cleanOrigin(store.Origin{RepositoryURL: "javascript:alert(1)", JobURL: "https://x/1"}); o.RepositoryURL != "" || o.JobURL == "" {
		t.Errorf("%+v", o)
	}
}
