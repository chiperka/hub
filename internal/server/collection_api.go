package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"chiperka-hub/internal/collection"
	"chiperka-hub/internal/compile"
	"chiperka-hub/internal/gitlab"
	"chiperka-hub/internal/model"
	"chiperka-hub/internal/registry"
	"chiperka-hub/internal/store"
)

var fullCommit = regexp.MustCompile(`^[0-9a-f]{40}$`)

func gitlabError(w http.ResponseWriter, err error) {
	status := http.StatusBadGateway
	var ge *gitlab.Error
	if errors.Is(err, errNoRepository) {
		status = http.StatusBadRequest
	} else if errors.As(err, &ge) && ge.Status == http.StatusNotFound {
		status = http.StatusNotFound
	}
	writeError(w, status, err.Error())
}

// GET /api/projects/{slug}/branches?q=
func (s *Server) handleProjectBranches(w http.ResponseWriter, r *http.Request) {
	p := s.projectFrom(w, r)
	if p == nil {
		return
	}
	gl, err := s.gitlab(p)
	if err != nil {
		gitlabError(w, err)
		return
	}
	branches, err := gl.Branches(r.Context(), r.URL.Query().Get("q"))
	if err != nil {
		gitlabError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, branches)
}

type collectionTest struct {
	File        string            `json:"file"`
	Name        string            `json:"name"`
	Description string            `json:"description,omitempty"`
	Tags        []string          `json:"tags,omitempty"`
	Endpoint    string            `json:"endpoint,omitempty"`
	Skipped     bool              `json:"skipped,omitempty"`
	Last        *store.TestResult `json:"last"`
}

// collectionEndpoint is something the project can do over HTTP or on the command line.
type collectionEndpoint struct {
	File        string                      `json:"file"`
	Name        string                      `json:"name"`
	Description string                      `json:"description,omitempty"`
	Tags        []string                    `json:"tags,omitempty"`
	Service     string                      `json:"service,omitempty"`
	Method      string                      `json:"method,omitempty"`
	URL         string                      `json:"url,omitempty"`
	Command     string                      `json:"command,omitempty"`
	Args        []model.EndpointCmdArg      `json:"args,omitempty"`
	StatusCode  int                         `json:"status_code,omitempty"`
	Response    []model.EndpointJsonPathDoc `json:"response,omitempty"`
}

type collectionService struct {
	File        string            `json:"file"`
	Name        string            `json:"name"`
	Description string            `json:"description,omitempty"`
	Tags        []string          `json:"tags,omitempty"`
	Image       string            `json:"image,omitempty"`
	Command     string            `json:"command,omitempty"`
	Weight      int               `json:"weight,omitempty"`
	Environment map[string]string `json:"environment,omitempty"`
	HealthCheck bool              `json:"healthcheck"`
	Tests       int               `json:"tests"` // that start it
}

func endpointsOf(c *collection.Collection) []collectionEndpoint {
	out := []collectionEndpoint{}
	for _, e := range c.Endpoints {
		x := collectionEndpoint{File: e.FilePath, Name: e.Name, Description: e.Description, Tags: e.Tags, Service: e.Service}
		if e.HTTP != nil {
			x.Method, x.URL = strings.ToUpper(e.HTTP.Method), e.HTTP.URL
			if r := e.HTTP.Response; r != nil {
				x.StatusCode = r.StatusCode
				if r.Body != nil {
					x.Response = r.Body.JsonPath
				}
			}
		}
		if e.Command != nil {
			x.Command, x.Args = e.Command.Cmd, e.Command.Args
			if x.Description == "" {
				x.Description = e.Command.Description
			}
		}
		out = append(out, x)
	}
	return out
}

func servicesOf(c *collection.Collection) []collectionService {
	uses := map[string]int{}
	for _, su := range c.Suites {
		for _, t := range su.Tests {
			seen := map[string]bool{}
			for _, s := range t.Services {
				if !seen[s.Ref] {
					seen[s.Ref] = true
					uses[s.Ref]++
				}
			}
		}
	}
	out := []collectionService{}
	for _, s := range c.Services {
		out = append(out, collectionService{File: s.FilePath, Name: s.Name, Description: s.Description, Tags: s.Tags, Image: s.Image,
			Command: strings.Join(s.Command, " "), Weight: s.Weight, Environment: s.Environment, HealthCheck: s.HealthCheck != nil, Tests: uses[s.Name]})
	}
	return out
}

// source is a commit whose tests are read from the project's repository.
type source struct {
	gl     *gitlab.Client
	branch string
	commit *gitlab.Commit
	cred   registry.Credentials
	tests  *collection.Collection
}

// openSource reads the tests of a branch, or of one of its commits.
func (s *Server) openSource(ctx context.Context, p *store.Project, branch, commit string) (*source, error) {
	gl, err := s.gitlab(p)
	if err != nil {
		return nil, err
	}
	src := &source{gl: gl, branch: branch}
	if src.branch == "" {
		if src.branch = s.defaultBranch(ctx, p); src.branch == "" {
			return nil, errors.New("the default branch is not known; check the connection in the project's settings")
		}
	}
	ref := commit
	if ref == "" {
		ref = src.branch
	} else if !fullCommit.MatchString(ref) {
		return nil, errors.New("the commit must have all 40 characters")
	}
	if src.commit, err = gl.GetCommit(ctx, ref); err != nil {
		return nil, err
	}
	if sec, err := s.secretsOf(p); err == nil {
		src.cred, _ = configOf(p).credentials(sec)
	}
	src.tests, err = s.repos.load(ctx, p, gl, src.commit.ID, src.branch)
	return src, err
}

// GET /api/projects/{slug}/collection?branch=&commit=
func (s *Server) handleProjectCollection(w http.ResponseWriter, r *http.Request) {
	p := s.projectFrom(w, r)
	if p == nil {
		return
	}
	ctx := r.Context()
	src, err := s.openSource(ctx, p, r.URL.Query().Get("branch"), r.URL.Query().Get("commit"))
	if err != nil {
		gitlabError(w, err)
		return
	}
	last := s.lastResults(ctx, p.ID, src.branch)
	tests := []collectionTest{}
	for _, su := range src.tests.Suites {
		for _, t := range su.Tests {
			tests = append(tests, collectionTest{File: su.FilePath, Name: t.Name, Description: t.Description, Tags: t.Tags,
				Endpoint: t.Endpoint, Skipped: t.Skipped, Last: last[testKey{su.FilePath, t.Name}]})
		}
	}
	images := s.repos.checkImages(ctx, src.cred, src.tests.Images())
	out := map[string]any{
		"branch": src.branch, "commit": src.commit, "default_branch": s.defaultBranch(ctx, p), "repository_url": configOf(p).Repository.URL,
		"tests": tests, "endpoints": endpointsOf(src.tests), "services": servicesOf(src.tests), "images": images, "undefined": src.tests.Undefined, "errors": src.tests.Errors,
	}
	if mr, err := src.gl.MergeRequest(ctx, src.branch); err == nil {
		out["merge_request"] = mr
	}
	for _, i := range images {
		if i.Status == "missing" {
			out["alternative"] = s.commitWithImages(ctx, src, images)
			break
		}
	}
	writeJSON(w, http.StatusOK, out)
}

type testKey struct{ file, name string }

// lastResults finds the latest result of each test on a branch. Small runs, such
// as re-runs of failed tests, cover few tests, so it goes back to a large one.
func (s *Server) lastResults(ctx context.Context, projectID int64, branch string) map[testKey]*store.TestResult {
	out := map[testKey]*store.TestResult{}
	largest := 0
	for _, name := range []string{branch, branchSlug(branch)} { // guessed origins know only the slug
		runs, _, err := s.store.ListRuns(ctx, store.RunFilter{ProjectID: projectID, Branch: name, Limit: 10})
		if err != nil {
			continue
		}
		for _, r := range runs {
			largest = max(largest, r.Total)
		}
		for _, r := range runs {
			results, err := s.store.ListRunResults(ctx, r.ID)
			if err != nil {
				break
			}
			for i := range results {
				t := &results[i]
				k := testKey{t.File, t.Name}
				if out[k] == nil && t.Status != store.StatusCancelled {
					out[k] = t
				}
			}
			if r.Finished() && !r.IsCancelled && r.Total*2 > largest {
				return out
			}
		}
		if name == branchSlug(name) {
			break
		}
	}
	return out
}

// commitWithImages finds the latest earlier commit of the branch whose images
// exist. CI builds them only for some commits, usually those of merge requests.
func (s *Server) commitWithImages(ctx context.Context, src *source, images []imageCheck) *gitlab.Commit {
	var own []string
	for _, i := range images {
		if i.Status == "missing" && strings.Contains(i.Image, src.commit.ID) {
			own = append(own, i.Image)
		}
	}
	if len(own) == 0 {
		return nil
	}
	commits, err := src.gl.Commits(ctx, src.branch, 10)
	if err != nil {
		return nil
	}
next:
	for _, c := range commits {
		if c.ID == src.commit.ID {
			continue
		}
		for _, image := range own {
			if exists, err := s.repos.imageExists(ctx, src.cred, strings.ReplaceAll(image, src.commit.ID, c.ID)); err != nil {
				return nil
			} else if !exists {
				continue next
			}
		}
		return &c
	}
	return nil
}

// POST /api/projects/{slug}/runs {"branch","commit","tests":[{"file","name"}]} —
// without tests it runs all of them.
func (s *Server) handleProjectRun(w http.ResponseWriter, r *http.Request) {
	p := s.projectFrom(w, r)
	if p == nil {
		return
	}
	var req struct {
		Branch string `json:"branch"`
		Commit string `json:"commit"`
		Tests  *[]struct {
			File string `json:"file"`
			Name string `json:"name"`
		} `json:"tests"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	ctx := r.Context()
	src, err := s.openSource(ctx, p, req.Branch, req.Commit)
	if err != nil {
		gitlabError(w, err)
		return
	}
	wanted := map[testKey]bool{}
	if req.Tests != nil {
		for _, t := range *req.Tests {
			wanted[testKey{t.File, t.Name}] = true
		}
	}
	missing := len(wanted)
	var suites []suiteInput
	needed := &collection.Collection{}
	snapshots := map[string]bool{}
	found := map[testKey]bool{}
	for _, su := range src.tests.Suites {
		in := suiteInput{Name: su.Name, FilePath: su.FilePath}
		for _, t := range su.Tests {
			if req.Tests != nil && !wanted[testKey{su.FilePath, t.Name}] {
				continue
			}
			if k := (testKey{su.FilePath, t.Name}); wanted[k] && !found[k] {
				found[k] = true
				missing--
			}
			in.Tests = append(in.Tests, t)
			for _, f := range compile.SnapshotPaths(t) {
				snapshots[f] = true
			}
		}
		if len(in.Tests) > 0 {
			suites = append(suites, in)
			needed.Suites = append(needed.Suites, collection.Suite{Tests: in.Tests})
		}
	}
	bad := func(format string, args ...any) { writeError(w, http.StatusBadRequest, fmt.Sprintf(format, args...)) }
	switch {
	case len(suites) == 0:
		bad("no tests to run")
		return
	case missing > 0:
		bad("%d of the selected tests are not in this commit; reload the collection", missing)
		return
	}
	images := needed.Images()
	for _, su := range needed.Suites {
		for _, t := range su.Tests {
			for _, sv := range t.Services {
				if sv.Image == "" {
					bad("the service %s has no image; set its variable in the project's settings", sv.Name)
					return
				}
			}
		}
	}
	for _, i := range s.repos.checkImages(ctx, src.cred, images) {
		if i.Status == "missing" {
			bad("the image %s does not exist; CI has not built it for this commit", i.Image)
			return
		}
	}
	files := collection.Files{}
	if len(snapshots) > 0 {
		all, err := s.repos.files(ctx, p, src.gl, src.commit.ID, configOf(p).Repository.ConfigPath)
		if err != nil {
			gitlabError(w, err)
			return
		}
		for name := range snapshots {
			data, ok := all[name]
			if !ok {
				bad("the commit has no file %s, which a test compares with", name)
				return
			}
			files[name] = data
		}
	}
	origin := store.Origin{RepositoryURL: configOf(p).Repository.URL, Commit: src.commit.ID, CommitTitle: src.commit.Title,
		CommitAuthor: src.commit.AuthorName, Branch: src.branch, DefaultBranch: s.defaultBranch(ctx, p)}
	origin.MergeRequest, _ = src.gl.MergeRequest(ctx, src.branch)
	run, err := s.createRun(ctx, runInput{OrgID: p.OrgID, ProjectID: &p.ID, Source: "ui", CreatedBy: principal(r).Name, Suites: suites, Origin: origin})
	if err != nil {
		storeError(w, err)
		return
	}
	if !run.SnapshotsReady {
		// From here on the run must end by itself even if the browser leaves.
		ctx = context.WithoutCancel(ctx)
		if err := s.storeSnapshots(ctx, run.ID, files); err != nil {
			s.store.CancelRun(ctx, run.ID)
			s.refreshRun(run.ID)
			writeError(w, http.StatusInternalServerError, "the test files could not be stored: "+err.Error())
			return
		}
	}
	writeJSON(w, http.StatusCreated, map[string]string{"id": run.ID})
}

func (s *Server) storeSnapshots(ctx context.Context, runID string, files collection.Files) error {
	for name, data := range files {
		clean, ok := safeRelPath(name)
		if !ok {
			return fmt.Errorf("unusable path %q", name)
		}
		dst := filepath.Join(s.snapshotDir(runID), filepath.FromSlash(clean))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(dst, data, 0o644); err != nil {
			return err
		}
		if err := s.store.AddRunSnapshot(ctx, runID, clean, int64(len(data))); err != nil {
			return err
		}
	}
	if err := s.store.SetSnapshotsReady(ctx, runID); err != nil {
		return err
	}
	s.notifier.Notify()
	s.changed("queue")
	return nil
}
