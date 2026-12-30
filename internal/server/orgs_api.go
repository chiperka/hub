package server

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"chiperka-hub/internal/store"
)

// can reports whether the caller may use what belongs to an organization.
func (p Principal) can(orgID int64) bool {
	return p.orgs == nil || slices.Contains(p.orgs, orgID)
}

// personal keeps API tokens out of accounts, memberships and tokens: a token
// reaches the projects of its organization, but cannot extend its own access.
func (s *Server) personal(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if principal(r).Kind == "token" {
			writeError(w, http.StatusForbidden, "an API token cannot manage accounts, organizations or tokens; sign in to the hub")
			return
		}
		next(w, r)
	}
}

// owned lets the request through when find returns an organization of the
// caller. Anything else looks as if it did not exist.
func (s *Server) owned(find func(r *http.Request) (int64, error), next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		org, err := find(r)
		if err == nil && !principal(r).can(org) {
			err = store.ErrNotFound
		}
		if err != nil {
			storeError(w, err)
			return
		}
		next(w, r)
	}
}

func (s *Server) orgOfRun(r *http.Request) (int64, error) {
	return s.store.RunOrg(r.Context(), strings.TrimPrefix(r.PathValue("id"), "cr-"))
}

func (s *Server) orgOfTest(r *http.Request) (int64, error) {
	if uuid := r.PathValue("uuid"); uuid != "" {
		return s.store.TestOrgByUUID(r.Context(), uuid)
	}
	return s.store.TestOrg(r.Context(), pathInt(r, "id"))
}

func (s *Server) orgOfJob(r *http.Request) (int64, error) {
	return s.store.JobOrg(r.Context(), pathInt(r, "id"))
}

var slugPattern = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// slugify turns a display name into a slug: "Nový Tým" → "novy-tym".
func slugify(name string) string {
	var b strings.Builder
	for _, c := range norm.NFD.String(strings.ToLower(name)) {
		switch {
		case c >= 'a' && c <= 'z' || c >= '0' && c <= '9':
			b.WriteRune(c)
		case c >= 0x300 && c <= 0x36f: // accents, apart from their letters
		case b.Len() > 0 && !strings.HasSuffix(b.String(), "-"):
			b.WriteByte('-')
		}
	}
	return strings.Trim(b.String(), "-")
}

const maxNameLength = 100

func cleanName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if utf8.RuneCountInString(name) > maxNameLength {
		return "", errString("the name is too long")
	}
	return name, nil
}

// EnsureOrganization creates the first organization, which takes over what the
// hub had before it knew organizations.
func (s *Server) EnsureOrganization(ctx context.Context, name string) error {
	slug := slugify(name)
	if slug == "" {
		return errString("the organization's name needs a letter or a digit")
	}
	created, err := s.store.EnsureOrganization(ctx, slug, strings.TrimSpace(name))
	if created {
		s.log.Info("first organization created", "organization", slug)
	}
	return err
}

// targetOrg is where the caller creates something: the named organization, else
// that of the token, else the caller's first one.
func (s *Server) targetOrg(r *http.Request, slug string) (*store.Organization, error) {
	orgs, err := s.store.ListOrganizations(r.Context(), principal(r).orgs)
	if err != nil {
		return nil, err
	}
	for i := range orgs {
		if slug == "" || orgs[i].Slug == slug {
			return &orgs[i], nil
		}
	}
	return nil, store.ErrNotFound
}

func (s *Server) orgFrom(w http.ResponseWriter, r *http.Request) *store.Organization {
	o, err := s.store.GetOrganizationBySlug(r.Context(), r.PathValue("org"))
	if err == nil && !principal(r).can(o.ID) {
		err = store.ErrNotFound
	}
	if err != nil {
		storeError(w, err)
		return nil
	}
	return o
}

func (s *Server) orgRoutes(u func(string, http.HandlerFunc)) {
	u("GET /api/orgs", s.handleOrgList)
	u("POST /api/orgs", s.personal(s.handleOrgCreate))
	u("GET /api/orgs/{org}", s.handleOrgGet)
	u("PATCH /api/orgs/{org}", s.personal(s.handleOrgUpdate))
	u("DELETE /api/orgs/{org}", s.personal(s.handleOrgDelete))
	u("GET /api/orgs/{org}/members", s.personal(s.handleMemberList))
	u("POST /api/orgs/{org}/members", s.personal(s.handleMemberAdd))
	u("DELETE /api/orgs/{org}/members/{id}", s.personal(s.handleMemberRemove))
}

func (s *Server) handleOrgList(w http.ResponseWriter, r *http.Request) {
	orgs, err := s.store.ListOrganizations(r.Context(), principal(r).orgs)
	if err != nil {
		storeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, orgs)
}

func (s *Server) handleOrgGet(w http.ResponseWriter, r *http.Request) {
	if o := s.orgFrom(w, r); o != nil {
		writeJSON(w, http.StatusOK, o)
	}
}

// POST /api/orgs {"name","slug"} — the slug defaults to one made of the name.
func (s *Server) handleOrgCreate(w http.ResponseWriter, r *http.Request) {
	var req struct{ Name, Slug string }
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	name, err := cleanName(req.Name)
	if err != nil || name == "" {
		writeError(w, http.StatusBadRequest, "enter a name of up to 100 characters")
		return
	}
	slug := strings.TrimSpace(req.Slug)
	if slug == "" {
		slug = slugify(name)
	}
	if !slugPattern.MatchString(slug) || len(slug) > maxNameLength {
		writeError(w, http.StatusBadRequest, "the slug may have only lowercase letters, digits and single dashes between them")
		return
	}
	var userID int64
	if u := principal(r).user; u != nil {
		userID = u.ID
	}
	o, err := s.store.CreateOrganization(r.Context(), slug, name, userID)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			writeError(w, http.StatusConflict, "an organization with this slug already exists")
			return
		}
		storeError(w, err)
		return
	}
	s.log.Info("organization created", "organization", o.Slug, "by", principal(r).Name)
	writeJSON(w, http.StatusCreated, o)
}

func (s *Server) handleOrgUpdate(w http.ResponseWriter, r *http.Request) {
	o := s.orgFrom(w, r)
	if o == nil {
		return
	}
	var req struct{ Name string }
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	name, err := cleanName(req.Name)
	if err != nil || name == "" {
		writeError(w, http.StatusBadRequest, "enter a name of up to 100 characters")
		return
	}
	if err := s.store.RenameOrganization(r.Context(), o.ID, name); err != nil {
		storeError(w, err)
		return
	}
	o.Name = name
	writeJSON(w, http.StatusOK, o)
}

func (s *Server) handleOrgDelete(w http.ResponseWriter, r *http.Request) {
	o := s.orgFrom(w, r)
	if o == nil {
		return
	}
	switch err := s.store.DeleteOrganization(r.Context(), o.ID); {
	case errors.Is(err, store.ErrOrgNotEmpty), errors.Is(err, store.ErrLastOrg):
		writeError(w, http.StatusConflict, err.Error())
	case err != nil:
		storeError(w, err)
	default:
		s.log.Info("organization deleted", "organization", o.Slug, "by", principal(r).Name)
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	}
}

// ── members ─────────────────────────────────────────────────────────────────

func (s *Server) handleMemberList(w http.ResponseWriter, r *http.Request) {
	o := s.orgFrom(w, r)
	if o == nil {
		return
	}
	members, err := s.store.ListMembers(r.Context(), o.ID)
	if err != nil {
		storeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, members)
}

// POST /api/orgs/{org}/members {"email","name","password"}. The hub sends no
// emails, so it cannot invite: someone without an account gets one here, with a
// password that whoever adds them passes on. For an existing account the email is enough.
func (s *Server) handleMemberAdd(w http.ResponseWriter, r *http.Request) {
	o := s.orgFrom(w, r)
	if o == nil {
		return
	}
	var req struct{ Email, Name, Password string }
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	ctx := r.Context()
	u, _, err := s.store.GetUserByEmail(ctx, strings.ToLower(strings.TrimSpace(req.Email)))
	var userID int64
	switch {
	case err == nil:
		userID = u.ID
	case !errors.Is(err, store.ErrNotFound):
		storeError(w, err)
		return
	case req.Password == "":
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"code": "no_account",
			"error": "nobody has an account with this email yet; choose a password to create it"})
		return
	default:
		if userID, err = s.createUser(ctx, req.Email, req.Name, req.Password); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	added, err := s.store.AddMember(ctx, o.ID, userID)
	if err != nil {
		storeError(w, err)
		return
	}
	if !added {
		writeError(w, http.StatusConflict, "already a member")
		return
	}
	s.log.Info("member added", "organization", o.Slug, "user", userID, "by", principal(r).Name)
	writeJSON(w, http.StatusCreated, map[string]string{"status": "ok"})
}

func (s *Server) handleMemberRemove(w http.ResponseWriter, r *http.Request) {
	o := s.orgFrom(w, r)
	if o == nil {
		return
	}
	id := pathInt(r, "id")
	switch err := s.store.RemoveMember(r.Context(), o.ID, id); {
	case errors.Is(err, store.ErrLastMember):
		writeError(w, http.StatusConflict, err.Error())
	case err != nil:
		storeError(w, err)
	default:
		s.log.Info("member removed", "organization", o.Slug, "user", id, "by", principal(r).Name)
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	}
}

// ── profile ─────────────────────────────────────────────────────────────────

// PUT /api/me {"name"} — an empty name shows the email instead.
func (s *Server) handleProfileUpdate(w http.ResponseWriter, r *http.Request) {
	u := principal(r).user
	if u == nil {
		writeError(w, http.StatusBadRequest, "only signed-in users have a profile")
		return
	}
	var req struct{ Name string }
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	name, err := cleanName(req.Name)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.store.SetUserName(r.Context(), u.ID, name); err != nil {
		storeError(w, err)
		return
	}
	u.Name = name
	writeJSON(w, http.StatusOK, u)
}
