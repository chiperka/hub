package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"chiperka-hub/internal/collection"
	"chiperka-hub/internal/gitlab"
	"chiperka-hub/internal/registry"
	"chiperka-hub/internal/store"
)

const (
	keepArchives   = 12 // per project, on disk
	keepParsed     = 3  // in memory
	maxArchive     = 256 << 20
	imageThereTTL  = 10 * time.Minute
	imageAbsentTTL = 20 * time.Second // CI may be building it
)

// repos reads tests from GitLab. Archives are kept on disk, because GitLab allows
// only a few downloads a minute; commits never change, so neither do they.
type repos struct {
	root string
	http *http.Client

	mu     sync.Mutex // one download or parse at a time: opening a branch twice must not do it twice
	parsed []parsedCollection

	imagesMu sync.Mutex
	images   map[string]imageState
}

type parsedCollection struct {
	key string
	c   *collection.Collection
}

type imageState struct {
	exists bool
	until  time.Time
}

func newRepos(dataDir string, client *http.Client) *repos {
	return &repos{root: filepath.Join(dataDir, "repositories"), http: client, images: map[string]imageState{}}
}

func (r *repos) dir(projectID int64) string {
	return filepath.Join(r.root, strconv.FormatInt(projectID, 10))
}

func (r *repos) forgetImages() {
	r.imagesMu.Lock()
	r.images = map[string]imageState{}
	r.imagesMu.Unlock()
}

// files returns the directory of the configuration file at a commit, or the whole
// repository when the configuration looks for tests elsewhere.
func (r *repos) files(ctx context.Context, p *store.Project, gl *gitlab.Client, commit, configPath string) (collection.Files, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	files, _, err := r.read(ctx, p, gl, commit, configPath)
	return files, err
}

func (r *repos) read(ctx context.Context, p *store.Project, gl *gitlab.Client, commit, configPath string) (collection.Files, []string, error) {
	dir := path.Dir(configPath)
	if dir == "." {
		dir = ""
	}
	files, err := r.archive(ctx, p, gl, commit, dir)
	if err != nil {
		return nil, nil, err
	}
	config, ok := files[configPath]
	if !ok {
		return nil, nil, fmt.Errorf("the repository has no %s at this commit", configPath)
	}
	dirs, err := collection.Discovery(config)
	if err != nil {
		return nil, nil, err
	}
	if dir != "" && !collection.Within(dirs, dir) {
		if files, err = r.archive(ctx, p, gl, commit, ""); err != nil {
			return nil, nil, err
		}
	}
	return files, dirs, nil
}

func (r *repos) archive(ctx context.Context, p *store.Project, gl *gitlab.Client, commit, dir string) (collection.Files, error) {
	sum := sha256.Sum256([]byte(gl.Host + "\x00" + gl.Project + "\x00" + dir))
	name := filepath.Join(r.dir(p.ID), commit+"-"+hex.EncodeToString(sum[:4])+".tar.gz")
	if f, err := os.Open(name); err == nil {
		defer f.Close()
		now := time.Now()
		os.Chtimes(name, now, now) // the least recently used go first
		return collection.ReadArchive(f)
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	body, err := gl.Archive(ctx, commit, dir)
	if err != nil {
		return nil, err
	}
	defer body.Close()
	if err := os.MkdirAll(r.dir(p.ID), 0o700); err != nil {
		return nil, err
	}
	tmp, err := os.CreateTemp(r.dir(p.ID), "download-*")
	if err != nil {
		return nil, err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	n, err := io.Copy(tmp, io.LimitReader(body, maxArchive+1))
	if err != nil {
		return nil, fmt.Errorf("the download from GitLab broke off: %w", err)
	}
	if n > maxArchive {
		return nil, errors.New("the archive is too large")
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	files, err := collection.ReadArchive(tmp)
	if err != nil {
		return nil, err
	}
	if err := os.Rename(tmp.Name(), name); err != nil {
		return nil, err
	}
	r.prune(p.ID)
	return files, nil
}

func (r *repos) prune(projectID int64) {
	names, _ := filepath.Glob(filepath.Join(r.dir(projectID), "*.tar.gz"))
	age := map[string]time.Time{}
	for _, n := range names {
		if st, err := os.Stat(n); err == nil {
			age[n] = st.ModTime()
		}
	}
	sort.Slice(names, func(i, j int) bool { return age[names[i]].After(age[names[j]]) })
	for i := keepArchives; i < len(names); i++ {
		os.Remove(names[i])
	}
}

// load returns the tests of a commit. Callers must not change them: they are shared.
func (r *repos) load(ctx context.Context, p *store.Project, gl *gitlab.Client, commit, branch string) (*collection.Collection, error) {
	c := configOf(p)
	variables := expandVariables(c.Variables, commit, branch)
	names := make([]string, 0, len(variables))
	for k, v := range variables {
		names = append(names, k+"="+v)
	}
	sort.Strings(names)
	key := strings.Join(append([]string{strconv.FormatInt(p.ID, 10), gl.Host, gl.Project, commit, c.Repository.ConfigPath}, names...), "\x00")

	r.mu.Lock()
	defer r.mu.Unlock()
	for _, e := range r.parsed {
		if e.key == key {
			return e.c, nil
		}
	}
	files, dirs, err := r.read(ctx, p, gl, commit, c.Repository.ConfigPath)
	if err != nil {
		return nil, err
	}
	out := collection.Parse(files, dirs, variables)
	r.parsed = append([]parsedCollection{{key, out}}, r.parsed...)
	if len(r.parsed) > keepParsed {
		r.parsed = r.parsed[:keepParsed]
	}
	return out, nil
}

// imageVariables lists the $CHIPERKA_* names of the tests and the services whose
// image is one of them.
func (r *repos) imageVariables(ctx context.Context, p *store.Project, gl *gitlab.Client, commit string) (map[string][]string, []string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	files, dirs, err := r.read(ctx, p, gl, commit, configOf(p).Repository.ConfigPath)
	if err != nil {
		return nil, nil, err
	}
	names := collection.Parse(files, dirs, nil).Variables
	marked := map[string]string{}
	for _, n := range names {
		marked[n] = "variable/" + n
	}
	services := map[string][]string{}
	seen := map[string]bool{}
	for _, su := range collection.Parse(files, dirs, marked).Suites {
		for _, t := range su.Tests {
			for _, s := range t.Services {
				if name, ok := strings.CutPrefix(s.Image, "variable/"); ok && !seen[name+" "+s.Ref] {
					seen[name+" "+s.Ref] = true
					services[name] = append(services[name], s.Ref)
				}
			}
		}
	}
	return services, names, nil
}

func expandVariables(variables map[string]string, commit, branch string) map[string]string {
	out := make(map[string]string, len(variables))
	for k, v := range variables {
		out[k] = strings.NewReplacer("{commit}", commit, "{branch}", branchSlug(branch)).Replace(v)
	}
	return out
}

// branchSlug is GitLab's CI_COMMIT_REF_SLUG.
func branchSlug(branch string) string {
	var b strings.Builder
	for _, c := range strings.ToLower(branch) {
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') {
			b.WriteRune(c)
		} else {
			b.WriteByte('-')
		}
	}
	s := b.String()
	if len(s) > 63 {
		s = s[:63]
	}
	return strings.Trim(s, "-")
}

// imageTemplate turns an image of a run into a value that fits other commits.
func imageTemplate(image string, o store.Origin) string {
	if o.Commit != "" {
		image = strings.ReplaceAll(image, o.Commit, "{commit}")
	}
	if slug := branchSlug(o.Branch); slug != "" {
		if i := strings.LastIndex(image, "/"+slug+":"); i >= 0 {
			image = image[:i] + "/{branch}:" + image[i+len(slug)+2:]
		}
	}
	return image
}

type imageCheck struct {
	Image  string `json:"image"`
	Status string `json:"status"` // ready, missing, unknown
	Text   string `json:"text,omitempty"`
}

// checkImages asks the project's registry for the images. Images elsewhere, such
// as public ones on Docker Hub, are left to the workers.
func (r *repos) checkImages(ctx context.Context, cred registry.Credentials, images []string) []imageCheck {
	out := make([]imageCheck, len(images))
	slots := make(chan struct{}, 6)
	var wg sync.WaitGroup
	for i, image := range images {
		out[i] = imageCheck{Image: image, Status: "unknown"}
		if host, _, _ := registry.Split(image); cred.Host == "" || host != cred.Host {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			exists, err := r.imageExists(ctx, cred, image)
			switch {
			case err != nil:
				out[i].Text = err.Error()
			case exists:
				out[i].Status = "ready"
			default:
				out[i].Status = "missing"
			}
		}()
	}
	wg.Wait()
	return out
}

func (r *repos) imageExists(ctx context.Context, cred registry.Credentials, image string) (bool, error) {
	r.imagesMu.Lock()
	st, ok := r.images[image]
	r.imagesMu.Unlock()
	if ok && time.Now().Before(st.until) {
		return st.exists, nil
	}
	exists, err := registry.Exists(ctx, r.http, cred, image)
	if err != nil {
		return false, err
	}
	ttl := imageAbsentTTL
	if exists {
		ttl = imageThereTTL
	}
	r.imagesMu.Lock()
	if len(r.images) > 5000 {
		r.images = map[string]imageState{}
	}
	r.images[image] = imageState{exists, time.Now().Add(ttl)}
	r.imagesMu.Unlock()
	return exists, nil
}
