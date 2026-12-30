// Package collection reads the tests, endpoints and services of a repository the way the chiperka CLI
// does, but from an archive instead of a checkout.
package collection

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"path"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"chiperka-hub/internal/compile"
	"chiperka-hub/internal/model"
)

const (
	maxFile  = 64 << 20
	maxTotal = 512 << 20
)

// Files maps paths from the repository's root to their content.
type Files map[string][]byte

// ReadArchive unpacks a tar.gz whose entries share one top directory, as GitLab
// builds it. Nothing is written to disk; links and other special files are skipped.
func ReadArchive(r io.Reader) (Files, error) {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return nil, fmt.Errorf("the archive cannot be read: %w", err)
	}
	files, total := Files{}, int64(0)
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return files, nil
		}
		if err != nil {
			return nil, fmt.Errorf("the archive cannot be read: %w", err)
		}
		_, name, ok := strings.Cut(h.Name, "/")
		if h.Typeflag != tar.TypeReg || !ok || name == "" || name != path.Clean(name) || strings.HasPrefix(name, "../") {
			continue
		}
		if total += h.Size; h.Size > maxFile || total > maxTotal {
			return nil, errors.New("the archive is too large")
		}
		data, err := io.ReadAll(tr)
		if err != nil {
			return nil, fmt.Errorf("the archive cannot be read: %w", err)
		}
		files[name] = data
	}
}

var variable = regexp.MustCompile(`\$CHIPERKA_[A-Za-z0-9_]+`)

// Discovery returns the directories with tests that the configuration file names.
func Discovery(config []byte) ([]string, error) {
	var cfg struct {
		Discovery []string `yaml:"discovery"`
	}
	if err := yaml.Unmarshal(config, &cfg); err != nil {
		return nil, fmt.Errorf("the configuration cannot be read: %w", err)
	}
	if len(cfg.Discovery) == 0 {
		return []string{"."}, nil
	}
	for i, d := range cfg.Discovery {
		cfg.Discovery[i] = path.Clean(d)
	}
	return cfg.Discovery, nil
}

// Within reports whether every directory lies in dir.
func Within(dirs []string, dir string) bool {
	for _, d := range dirs {
		if d != dir && !strings.HasPrefix(d, dir+"/") {
			return false
		}
	}
	return true
}

// Suite is one file with tests.
type Suite struct {
	Name     string
	FilePath string
	Tests    []model.Test // services resolved, snapshot paths from the repository's root
}

type Collection struct {
	Suites    []Suite
	Endpoints []model.Endpoint
	Services  []model.ServiceTemplate
	Variables []string // $CHIPERKA_* names used by the files
	Undefined []string // of them, those without a value
	Errors    []string // files and tests that were left out
}

// Parse reads everything found in the directories, replacing $CHIPERKA_* by variables.
func Parse(files Files, dirs []string, variables map[string]string) *Collection {
	c := &Collection{}
	fail := func(format string, args ...any) { c.Errors = append(c.Errors, fmt.Sprintf(format, args...)) }
	names := make([]string, 0, len(files))
	for name := range files {
		if strings.HasSuffix(name, ".chiperka") && inAny(name, dirs) {
			names = append(names, name)
		}
	}
	sort.Strings(names)

	used := map[string]bool{}
	services := model.NewServiceTemplateCollection()
	endpoints := model.NewEndpointCollection()
	var tests []model.Test
	for _, name := range names {
		data := variable.ReplaceAllFunc(files[name], func(m []byte) []byte {
			used[string(m[1:])] = true
			return []byte(variables[string(m[1:])])
		})
		dec := yaml.NewDecoder(bytes.NewReader(data))
		for {
			var node yaml.Node
			if err := dec.Decode(&node); errors.Is(err, io.EOF) {
				break
			} else if err != nil {
				fail("%s: %v", name, err)
				break
			}
			var peek struct {
				Kind string `yaml:"kind"`
			}
			if err := node.Decode(&peek); err != nil {
				fail("%s: %v", name, err)
				continue
			}
			switch peek.Kind {
			case model.KindTest:
				var t model.Test
				if err := node.Decode(&t); err != nil {
					fail("%s: %v", name, err)
				} else if t.Name == "" {
					fail("%s: the test has no metadata.name", name)
				} else {
					t.FilePath = name
					tests = append(tests, t)
				}
			case model.KindService:
				var s model.ServiceTemplate
				if err := node.Decode(&s); err != nil {
					fail("%s: %v", name, err)
				} else if s.Name == "" || services.GetTemplate(s.Name) != nil {
					fail("%s: the service has no name of its own (%q)", name, s.Name)
				} else {
					s.FilePath = name
					services.AddTemplate(&s)
					c.Services = append(c.Services, s)
				}
			case model.KindEndpoint: // describes the API, tests run without it
				var e model.Endpoint
				if err := node.Decode(&e); err != nil {
					fail("%s: %v", name, err)
				} else if e.Name == "" || endpoints.GetEndpoint(e.Name) != nil {
					fail("%s: the endpoint has no name of its own (%q)", name, e.Name)
				} else {
					e.FilePath = name
					endpoints.AddEndpoint(&e)
					c.Endpoints = append(c.Endpoints, e)
				}
			default:
				fail("%s: unknown kind %q", name, peek.Kind)
			}
		}
	}
	for name := range used {
		c.Variables = append(c.Variables, name)
		if variables[name] == "" {
			c.Undefined = append(c.Undefined, name)
		}
	}
	sort.Strings(c.Variables)
	sort.Strings(c.Undefined)

next:
	for _, t := range tests {
		resolved := make([]model.Service, len(t.Services))
		for i, s := range t.Services {
			r, err := services.ResolveService(s)
			if err != nil {
				fail("%s: %s: %v", t.FilePath, t.Name, err)
				continue next
			}
			resolved[i] = r
		}
		t.Services = resolved
		compile.NormalizeSnapshotPaths(&t, t.FilePath)
		c.Suites = append(c.Suites, Suite{Name: t.Name, FilePath: t.FilePath, Tests: []model.Test{t}})
	}
	return c
}

func inAny(name string, dirs []string) bool {
	for _, d := range dirs {
		if d == "." || name == d || strings.HasPrefix(name, d+"/") {
			return true
		}
	}
	return false
}

// Images lists the images of all services, without repeats.
func (c *Collection) Images() []string {
	seen := map[string]bool{}
	out := []string{}
	for _, su := range c.Suites {
		for _, t := range su.Tests {
			for _, s := range t.Services {
				if s.Image != "" && !seen[s.Image] {
					seen[s.Image] = true
					out = append(out, s.Image)
				}
			}
		}
	}
	sort.Strings(out)
	return out
}
