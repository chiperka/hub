package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"chiperka-hub/internal/cloud"
	"chiperka-hub/internal/registry"
	"chiperka-hub/internal/store"
)

func (s *Server) cloudImageRoutes(u func(string, http.HandlerFunc)) {
	u("GET /api/cloud/images", s.handleCloudImages)
	u("GET /api/cloud/images/contents", s.handleCloudImageContents)
	u("POST /api/cloud/images", s.handleCloudImageBuild)
	u("GET /api/cloud/images/{id}", s.handleCloudImage)
	u("POST /api/cloud/images/{id}/cancel", s.handleCloudImageCancel)
	u("DELETE /api/cloud/images/{id}", s.handleCloudImageDelete)
}

func (s *Server) handleCloudImages(w http.ResponseWriter, r *http.Request) {
	if !s.requireCloud(w) {
		return
	}
	state, err := s.cloud.ImageState(r.Context())
	if err != nil {
		storeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, state)
}

// handleCloudImageContents shows what a build started now would put in the image.
func (s *Server) handleCloudImageContents(w http.ResponseWriter, r *http.Request) {
	if !s.requireCloud(w) {
		return
	}
	writeJSON(w, http.StatusOK, s.cloud.ImageContents(r.Context()))
}

func (s *Server) handleCloudImageBuild(w http.ResponseWriter, r *http.Request) {
	if !s.requireCloud(w) || !requireJSON(w, r) {
		return
	}
	img, err := s.cloud.StartImageBuild(r.Context(), s.principalName(r))
	switch {
	case errors.Is(err, cloud.ErrBuildRunning):
		writeError(w, http.StatusConflict, err.Error())
	case err != nil:
		writeError(w, http.StatusBadRequest, err.Error())
	default:
		writeJSON(w, http.StatusCreated, img)
	}
}

func (s *Server) handleCloudImage(w http.ResponseWriter, r *http.Request) {
	img, err := s.store.GetCloudImage(r.Context(), pathInt(r, "id"))
	if err != nil {
		storeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, img)
}

func (s *Server) handleCloudImageCancel(w http.ResponseWriter, r *http.Request) {
	if !s.requireCloud(w) || !requireJSON(w, r) {
		return
	}
	if err := s.cloud.CancelImageBuild(pathInt(r, "id")); err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleCloudImageDelete(w http.ResponseWriter, r *http.Request) {
	if !s.requireCloud(w) {
		return
	}
	err := s.cloud.DeleteImage(r.Context(), pathInt(r, "id"))
	s.changed("cloud")
	switch {
	case errors.Is(err, store.ErrNotFound):
		storeError(w, err)
	case err != nil:
		writeError(w, http.StatusBadRequest, err.Error())
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// testImages finds the images the projects' tests run in, for the server image.
func (s *Server) testImages(ctx context.Context) cloud.ImageContents {
	var out cloud.ImageContents
	projects, err := s.store.ListProjects(ctx, nil)
	if err != nil {
		out.Notes = append(out.Notes, "the projects: "+err.Error())
		return out
	}
	for i := range projects {
		p := &projects[i]
		note := func(format string, args ...any) {
			out.Notes = append(out.Notes, p.Slug+": "+fmt.Sprintf(format, args...))
		}
		var cred registry.Credentials
		if sec, err := s.secretsOf(p); err != nil {
			note("cannot read the registry login: %v", err)
		} else if c, ok := configOf(p).credentials(sec); ok {
			cred = c
		}
		images, err := s.defaultBranchImages(ctx, p)
		if err != nil {
			images = s.lastImages(ctx, p)
			switch {
			case !errors.Is(err, errNoRepository):
				note("cannot read the tests of the default branch (%v); using the images of its last run", err)
			case len(images) > 0:
				note("not connected to GitLab; using the images of its last run")
			}
		}
		login := cloud.ImageLogin{Host: cred.Host, User: cred.Username, Password: cred.Password}
		for _, c := range s.repos.checkImages(ctx, cred, images) {
			host, _, _ := registry.Split(c.Image)
			switch {
			case c.Image == "":
			case c.Status == "missing":
				note("%s is not in the registry", c.Image)
			case host == "" || host == "docker.io":
				out.Images = append(out.Images, cloud.ImageItem{Image: c.Image, From: p.Slug})
			case host != cred.Host:
				note("%s needs a login to %s; add it in the project's settings", c.Image, host)
			default:
				login.Images = append(login.Images, c.Image)
				out.Images = append(out.Images, cloud.ImageItem{Image: c.Image, From: p.Slug})
			}
		}
		if len(login.Images) > 0 {
			out.Logins = append(out.Logins, login)
		}
	}
	return out
}

// defaultBranchImages lists the images of the tests on the default branch, at
// its latest commit CI has built images for.
func (s *Server) defaultBranchImages(ctx context.Context, p *store.Project) ([]string, error) {
	branch := s.defaultBranch(ctx, p)
	if branch == "" {
		gl, err := s.gitlab(p)
		if err != nil {
			return nil, err
		}
		project, err := gl.GetProject(ctx)
		if err != nil {
			return nil, err
		}
		branch = project.DefaultBranch
	}
	src, err := s.openSource(ctx, p, branch, "")
	if err != nil {
		return nil, err
	}
	images := src.tests.Images()
	if c := s.commitWithImages(ctx, src, s.repos.checkImages(ctx, src.cred, images)); c != nil {
		for i := range images {
			images[i] = strings.ReplaceAll(images[i], src.commit.ID, c.ID)
		}
	}
	return images, nil
}
