package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path"
	"regexp"
	"strings"

	"chiperka-hub/internal/compile"
	"chiperka-hub/internal/gitlab"
	"chiperka-hub/internal/model"
	"chiperka-hub/internal/registry"
	"chiperka-hub/internal/store"
)

const defaultConfigPath = ".chiperka/chiperka.yaml"

// projectConfig is what the UI sets for a project. Tokens are stored apart, in
// projectSecrets, and never leave the hub except to the hosts named here and to
// workers, which pull images with the registry's one.
type projectConfig struct {
	Repository struct {
		URL           string `json:"url"`
		ConfigPath    string `json:"config_path"`
		DefaultBranch string `json:"default_branch"` // read from GitLab
	} `json:"repository"`
	Registry struct {
		Host      string `json:"host"`
		Username  string `json:"username"`
		SameToken bool   `json:"same_token"` // log in with the repository's token
	} `json:"registry"`
	// Variables are the $CHIPERKA_* values for runs started here; {commit} and
	// {branch} stand for the tested commit and for GitLab's slug of the branch.
	Variables map[string]string `json:"variables"`
}

type projectSecrets struct {
	RepositoryToken string `json:"repository_token,omitempty"`
	RegistryToken   string `json:"registry_token,omitempty"`
}

func configOf(p *store.Project) projectConfig {
	var c projectConfig
	if p.Config != "" {
		json.Unmarshal([]byte(p.Config), &c)
	}
	if c.Repository.ConfigPath == "" {
		c.Repository.ConfigPath = defaultConfigPath
	}
	if c.Variables == nil {
		c.Variables = map[string]string{}
	}
	return c
}

func (s *Server) secretsOf(p *store.Project) (projectSecrets, error) {
	var out projectSecrets
	if p.Secrets == "" {
		return out, nil
	}
	plain, err := s.vault.unseal(p.Secrets)
	if err != nil {
		return out, err
	}
	return out, json.Unmarshal(plain, &out)
}

func (c projectConfig) credentials(sec projectSecrets) (registry.Credentials, bool) {
	cred := registry.Credentials{Host: c.Registry.Host, Username: c.Registry.Username, Password: sec.RegistryToken}
	if c.Registry.SameToken {
		cred.Password = sec.RepositoryToken
	}
	return cred, cred.Host != "" && cred.Username != "" && cred.Password != ""
}

// registryAuth returns the logins for a run's images: those its CLI sent, then
// the project's for other registries. The former stop existing when the run ends,
// so re-runs and runs from the UI depend on the latter.
func (s *Server) registryAuth(ctx context.Context, runID string, projectID int64) []compile.RegistryAuth {
	auths := s.registry.Get(runID)
	if projectID == 0 {
		return auths
	}
	var own *compile.RegistryAuth
	if v, ok := s.projectAuth.Load(projectID); ok {
		own = v.(*compile.RegistryAuth)
	} else if p, err := s.store.GetProject(ctx, projectID); err == nil {
		sec, err := s.secretsOf(p)
		if err != nil {
			s.log.Error("cannot read the project's registry login", "project", p.Slug, "err", err)
		}
		if cred, ok := configOf(p).credentials(sec); ok {
			own = &compile.RegistryAuth{Host: cred.Host, Username: cred.Username, Password: cred.Password}
		}
		s.projectAuth.Store(projectID, own)
	}
	if own == nil {
		return auths
	}
	for _, a := range auths {
		if a.Host == own.Host {
			return auths
		}
	}
	return append(append([]compile.RegistryAuth{}, auths...), *own)
}

func (s *Server) projectFrom(w http.ResponseWriter, r *http.Request) *store.Project {
	p, err := s.store.GetProjectBySlug(r.Context(), r.PathValue("slug"))
	if err == nil && !principal(r).can(p.OrgID) {
		err = store.ErrNotFound
	}
	if err != nil {
		storeError(w, err)
		return nil
	}
	return p
}

func (s *Server) gitlab(p *store.Project) (*gitlab.Client, error) {
	c := configOf(p)
	if c.Repository.URL == "" {
		return nil, errNoRepository
	}
	host, project, err := gitlab.ParseURL(c.Repository.URL)
	if err != nil {
		return nil, err
	}
	sec, err := s.secretsOf(p)
	if err != nil {
		return nil, err
	}
	return &gitlab.Client{Host: host, Project: project, Token: sec.RepositoryToken, HTTP: s.outbound}, nil
}

var errNoRepository = errors.New("the project has no repository; connect it in the project's settings")

// defaultBranch comes from GitLab, else from what CI said, else from the runs.
func (s *Server) defaultBranch(ctx context.Context, p *store.Project) string {
	if b := configOf(p).Repository.DefaultBranch; b != "" {
		return b
	}
	if runs, _, err := s.store.ListRuns(ctx, store.RunFilter{ProjectID: p.ID, Limit: 20}); err == nil {
		for _, r := range runs {
			if r.Origin.DefaultBranch != "" {
				return r.Origin.DefaultBranch
			}
		}
	}
	for _, name := range []string{"main", "master"} {
		if runs, _, err := s.store.ListRuns(ctx, store.RunFilter{ProjectID: p.ID, Branch: name, Limit: 1}); err == nil && len(runs) > 0 {
			return name
		}
	}
	return ""
}

type projectSummary struct {
	store.Project
	RepositoryURL string     `json:"repository_url"`
	Connected     bool       `json:"connected"` // the hub can read the repository's tests
	DefaultBranch string     `json:"default_branch"`
	LastRun       *store.Run `json:"last_run"` // the last large one on the default branch, or on any if none is known
}

// lastLargeRun passes over runs of a few tests, such as re-runs: they do not say
// how the branch is doing. The runs come latest first.
func lastLargeRun(runs []store.Run) *store.Run {
	largest := 0
	for _, r := range runs {
		largest = max(largest, r.Total)
	}
	for i := range runs {
		if runs[i].Total*2 > largest {
			return &runs[i]
		}
	}
	return nil
}

func (s *Server) summarize(ctx context.Context, p store.Project) projectSummary {
	c := configOf(&p)
	out := projectSummary{Project: p, RepositoryURL: c.Repository.URL, Connected: c.Repository.URL != "", DefaultBranch: s.defaultBranch(ctx, &p)}
	if runs, _, err := s.store.ListRuns(ctx, store.RunFilter{ProjectID: p.ID, Branch: out.DefaultBranch, Limit: 10}); err == nil {
		out.LastRun = lastLargeRun(runs)
	}
	if out.RepositoryURL == "" && out.LastRun != nil {
		out.RepositoryURL = out.LastRun.Origin.RepositoryURL
	}
	return out
}

func (s *Server) handleProjectList(w http.ResponseWriter, r *http.Request) {
	ps, err := s.store.ListProjects(r.Context(), principal(r).orgs)
	if err != nil {
		storeError(w, err)
		return
	}
	out := make([]projectSummary, 0, len(ps))
	for _, p := range ps {
		out = append(out, s.summarize(r.Context(), p))
	}
	writeJSON(w, http.StatusOK, out)
}

// GET /api/projects/{slug}
func (s *Server) handleProjectGet(w http.ResponseWriter, r *http.Request) {
	p := s.projectFrom(w, r)
	if p == nil {
		return
	}
	ctx := r.Context()
	branches, err := s.store.RunBranches(ctx, p.ID, 12)
	if err != nil {
		storeError(w, err)
		return
	}
	runs, _, _ := s.store.ListRuns(ctx, store.RunFilter{ProjectID: p.ID, Limit: 8})
	writeJSON(w, http.StatusOK, map[string]any{"project": s.summarize(ctx, *p), "branches": branches, "runs": runs})
}

// ── settings ────────────────────────────────────────────────────────────────

func (s *Server) writeSettings(w http.ResponseWriter, p *store.Project) {
	sec, err := s.secretsOf(p)
	out := map[string]any{"name": p.Name, "slug": p.Slug, "config": configOf(p),
		"repository_token": sec.RepositoryToken != "", "registry_token": sec.RegistryToken != ""}
	if err != nil {
		out["error"] = err.Error()
	}
	writeJSON(w, http.StatusOK, out)
}

// GET /api/projects/{slug}/settings — says whether tokens are saved, never what they are.
func (s *Server) handleProjectSettingsGet(w http.ResponseWriter, r *http.Request) {
	if p := s.projectFrom(w, r); p != nil {
		s.writeSettings(w, p)
	}
}

var (
	registryHost = regexp.MustCompile(`^[a-zA-Z0-9.-]+(:[0-9]{1,5})?$`)
	variableName = regexp.MustCompile(`^CHIPERKA_[A-Za-z0-9_]+$`)
)

// PUT /api/projects/{slug}/settings. A token left out stays as it is, unless the
// address it is sent to changes: otherwise anyone who can open the settings could
// have a saved token sent to a server of theirs.
func (s *Server) handleProjectSettingsPut(w http.ResponseWriter, r *http.Request) {
	p := s.projectFrom(w, r)
	if p == nil {
		return
	}
	var req struct {
		Name            string        `json:"name"`
		Config          projectConfig `json:"config"`
		RepositoryToken string        `json:"repository_token"`
		RegistryToken   string        `json:"registry_token"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	old := configOf(p)
	next := req.Config
	bad := func(msg string) { writeError(w, http.StatusBadRequest, msg) }

	next.Repository.URL = strings.TrimSpace(next.Repository.URL)
	newHost := ""
	if next.Repository.URL != "" {
		host, project, err := gitlab.ParseURL(next.Repository.URL)
		if err != nil {
			bad(err.Error())
			return
		}
		newHost, next.Repository.URL = host, host+"/"+project
	}
	config, ok := safeRelPath(strings.TrimSpace(next.Repository.ConfigPath))
	if !ok {
		config = defaultConfigPath
	}
	next.Repository.ConfigPath = config
	next.Registry.Host = strings.TrimSpace(next.Registry.Host)
	next.Registry.Username = strings.TrimSpace(next.Registry.Username)
	if next.Registry.Host != "" && !registryHost.MatchString(next.Registry.Host) {
		bad("the registry must be a host name such as registry.gitlab.com")
		return
	}
	for name, value := range next.Variables {
		if !variableName.MatchString(name) {
			bad(fmt.Sprintf("%q is not a variable that tests can use; their names start with CHIPERKA_", name))
			return
		}
		next.Variables[name] = strings.TrimSpace(value)
	}

	sec, err := s.secretsOf(p)
	if err != nil { // undecryptable: the tokens have to be entered again
		sec = projectSecrets{}
	}
	oldHost, _, _ := gitlab.ParseURL(old.Repository.URL)
	hadRepository := sec.RepositoryToken != ""
	switch token := strings.TrimSpace(req.RepositoryToken); {
	case token != "":
		sec.RepositoryToken = token
	case next.Repository.URL == "":
		sec.RepositoryToken = ""
	case hadRepository && newHost != oldHost:
		bad("the repository moved to another server; enter its token again")
		return
	case hadRepository && next.Registry.SameToken && next.Registry.Host != "" && (!old.Registry.SameToken || next.Registry.Host != old.Registry.Host):
		if next.Registry.Host != "registry."+strings.TrimPrefix(newHost, "https://") {
			bad("the repository's token would be sent to another registry; enter the token again")
			return
		}
	}
	switch token := strings.TrimSpace(req.RegistryToken); {
	case next.Registry.SameToken || next.Registry.Host == "":
		sec.RegistryToken = ""
	case token != "":
		sec.RegistryToken = token
	case sec.RegistryToken != "" && next.Registry.Host != old.Registry.Host:
		bad("the registry changed; enter its token again")
		return
	}
	if next.Registry.Host != "" && next.Registry.Username == "" {
		next.Registry.Username = "chiperka" // GitLab ignores the name beside a personal or project token
	}
	next.Repository.DefaultBranch = ""
	if next.Repository.URL == old.Repository.URL {
		next.Repository.DefaultBranch = old.Repository.DefaultBranch
	}

	rawConfig, _ := json.Marshal(next)
	sealed := ""
	if sec != (projectSecrets{}) {
		plain, _ := json.Marshal(sec)
		if sealed, err = s.vault.seal(plain); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = p.Name
	}
	if err := s.store.SaveProjectSettings(r.Context(), p.ID, name, string(rawConfig), sealed); err != nil {
		storeError(w, err)
		return
	}
	s.projectAuth.Delete(p.ID)
	s.repos.forgetImages()
	s.log.Info("project settings saved", "project", p.Slug, "by", principal(r).Name)
	p, err = s.store.GetProject(r.Context(), p.ID)
	if err != nil {
		storeError(w, err)
		return
	}
	s.writeSettings(w, p)
}

type connectionCheck struct {
	Status string `json:"status"` // ok, error, off, unknown
	Text   string `json:"text"`
}

// POST /api/projects/{slug}/settings/check tries both connections.
func (s *Server) handleProjectCheck(w http.ResponseWriter, r *http.Request) {
	p := s.projectFrom(w, r)
	if p == nil {
		return
	}
	ctx := r.Context()
	c := configOf(p)
	repo, reg := connectionCheck{Status: "off"}, connectionCheck{Status: "off"}
	if c.Repository.URL != "" {
		repo = s.checkRepository(ctx, p)
	}
	if c.Registry.Host != "" {
		reg = s.checkRegistry(ctx, p)
	}
	writeJSON(w, http.StatusOK, map[string]any{"repository": repo, "registry": reg})
}

func (s *Server) checkRepository(ctx context.Context, p *store.Project) connectionCheck {
	gl, err := s.gitlab(p)
	if err != nil {
		return connectionCheck{"error", err.Error()}
	}
	info, err := gl.GetProject(ctx)
	if err != nil {
		return connectionCheck{"error", err.Error()}
	}
	c := configOf(p)
	c.Repository.DefaultBranch = info.DefaultBranch
	raw, _ := json.Marshal(c)
	if err := s.store.SaveProjectSettings(ctx, p.ID, p.Name, string(raw), p.Secrets); err != nil {
		return connectionCheck{"error", err.Error()}
	}
	p.Config = string(raw)
	// Reading the project needs less than reading its files, so try the files as well.
	commit, err := gl.GetCommit(ctx, info.DefaultBranch)
	if err != nil {
		return connectionCheck{"error", "The project is there, but its files are not readable: " + err.Error()}
	}
	files, err := s.repos.files(ctx, p, gl, commit.ID, c.Repository.ConfigPath)
	if err != nil {
		return connectionCheck{"error", err.Error()}
	}
	n := 0
	for name := range files {
		if path.Ext(name) == ".chiperka" {
			n++
		}
	}
	return connectionCheck{"ok", fmt.Sprintf("Default branch %s, %d files with tests, services and endpoints", info.DefaultBranch, n)}
}

func (s *Server) checkRegistry(ctx context.Context, p *store.Project) connectionCheck {
	sec, err := s.secretsOf(p)
	if err != nil {
		return connectionCheck{"error", err.Error()}
	}
	cred, ok := configOf(p).credentials(sec)
	if !ok {
		return connectionCheck{"error", "The token is missing"}
	}
	image := ""
	for _, i := range s.lastImages(ctx, p) {
		if host, _, _ := registry.Split(i); host == cred.Host {
			image = i
			break
		}
	}
	if image == "" {
		return connectionCheck{"unknown", "No run has used an image from this registry yet, so there is nothing to try it on"}
	}
	exists, err := registry.Exists(ctx, s.outbound, cred, image)
	switch {
	case err != nil:
		return connectionCheck{"error", err.Error()}
	case !exists:
		return connectionCheck{"ok", "Logged in; the image of the last run is no longer there"}
	}
	return connectionCheck{"ok", "Logged in and found the image of the last run"}
}

// lastServices returns service → image of the latest run a CLI submitted.
func (s *Server) lastServices(ctx context.Context, p *store.Project) (map[string]string, *store.Run) {
	runs, _, err := s.store.ListRuns(ctx, store.RunFilter{ProjectID: p.ID, Limit: 20})
	if err != nil {
		return nil, nil
	}
	for i := range runs {
		if runs[i].Source != "cli" || runs[i].Origin.Commit == "" {
			continue
		}
		tests, err := s.store.ListRunTestsWithDefinitions(ctx, runs[i].ID)
		if err != nil {
			return nil, nil
		}
		out := map[string]string{}
		for _, t := range tests {
			var def model.Test
			if json.Unmarshal(t.Definition, &def) != nil {
				continue
			}
			for _, sv := range def.Services {
				out[sv.Ref] = sv.Image
			}
		}
		return out, &runs[i]
	}
	return nil, nil
}

func (s *Server) lastImages(ctx context.Context, p *store.Project) []string {
	services, _ := s.lastServices(ctx, p)
	out := make([]string, 0, len(services))
	for _, image := range services {
		out = append(out, image)
	}
	return out
}

// GET /api/projects/{slug}/variables — the $CHIPERKA_* names in the tests and what
// CI last put there, with the commit and the branch turned into placeholders.
func (s *Server) handleProjectVariables(w http.ResponseWriter, r *http.Request) {
	p := s.projectFrom(w, r)
	if p == nil {
		return
	}
	ctx := r.Context()
	gl, err := s.gitlab(p)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	branch := s.defaultBranch(ctx, p)
	if branch == "" {
		writeError(w, http.StatusBadRequest, "the default branch is not known; check the connection first")
		return
	}
	commit, err := gl.GetCommit(ctx, branch)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	services, names, err := s.repos.imageVariables(ctx, p, gl, commit.ID)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	type variable struct {
		Name     string   `json:"name"`
		Services []string `json:"services"`
		Found    string   `json:"found"` // suggested value
	}
	images, run := s.lastServices(ctx, p)
	out := make([]variable, 0, len(names))
	for _, name := range names {
		v := variable{Name: name, Services: services[name]}
		for _, service := range v.Services {
			if image := images[service]; image != "" && v.Found == "" {
				v.Found = imageTemplate(image, run.Origin)
			}
		}
		out = append(out, v)
	}
	runID := ""
	if run != nil {
		runID = run.ID
	}
	writeJSON(w, http.StatusOK, map[string]any{"variables": out, "run_id": runID})
}

func (s *Server) handleProjectDelete(w http.ResponseWriter, r *http.Request) {
	id := pathInt(r, "id")
	p, err := s.store.GetProject(r.Context(), id)
	if err == nil && !principal(r).can(p.OrgID) {
		err = store.ErrNotFound
	}
	if err != nil {
		storeError(w, err)
		return
	}
	if err := s.store.DeleteProject(r.Context(), id); err != nil {
		storeError(w, err)
		return
	}
	s.projectAuth.Delete(id)
	os.RemoveAll(s.repos.dir(id))
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}
