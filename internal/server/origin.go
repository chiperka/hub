package server

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"

	"chiperka-hub/internal/model"
	"chiperka-hub/internal/registry"
	"chiperka-hub/internal/store"
)

var commitInTag = regexp.MustCompile(`(?:^|[^0-9a-f])([0-9a-f]{40})(?:[^0-9a-f]|$)`)

// guessOrigin reads the commit from images tagged as CI usually tags them,
// registry/group/project/branch-slug:commit-name. The CLI sends the origin itself
// since 1.10.
func guessOrigin(services []model.Service) store.Origin {
	for _, s := range services {
		host, repository, tag := registry.Split(s.Image)
		m := commitInTag.FindStringSubmatch(tag)
		if m == nil {
			continue
		}
		o := store.Origin{Commit: m[1], Guessed: true}
		if i := strings.LastIndex(repository, "/"); i > 0 {
			o.Branch = repository[i+1:]
			if host == "registry.gitlab.com" {
				o.RepositoryURL = "https://gitlab.com/" + repository[:i]
			}
		}
		return o
	}
	return store.Origin{}
}

// cleanOrigin keeps only addresses a browser may open: they become links in the UI.
func cleanOrigin(o store.Origin) store.Origin {
	for _, u := range []*string{&o.RepositoryURL, &o.PipelineURL, &o.JobURL} {
		if !strings.HasPrefix(*u, "https://") && !strings.HasPrefix(*u, "http://") {
			*u = ""
		}
	}
	o.RepositoryURL = strings.TrimSuffix(o.RepositoryURL, "/")
	o.Guessed = false
	return o
}

// BackfillOrigins finds the commits of runs stored before the hub knew about them.
func (s *Server) BackfillOrigins(ctx context.Context) {
	defs, err := s.store.RunsWithoutOrigin(ctx)
	if err != nil {
		s.log.Error("cannot read the commits of older runs", "err", err)
		return
	}
	n := 0
	for id, def := range defs {
		var t model.Test
		if json.Unmarshal(def, &t) != nil {
			continue
		}
		if o := guessOrigin(t.Services); o.Commit != "" && s.store.SetRunOrigin(ctx, id, o) == nil {
			n++
		}
	}
	if n > 0 {
		s.log.Info("found the commits of older runs", "runs", n)
		s.changed("runs")
	}
}
