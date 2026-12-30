package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

const orgSchema = `
CREATE TABLE IF NOT EXISTS organizations (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	slug       TEXT NOT NULL UNIQUE,
	name       TEXT NOT NULL,
	created_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS organization_members (
	org_id   INTEGER NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
	user_id  INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	added_at INTEGER NOT NULL,
	PRIMARY KEY (org_id, user_id)
);
CREATE INDEX IF NOT EXISTS idx_members_user ON organization_members(user_id);
`

// Organization owns projects, their runs and API tokens. Its members see and
// manage all of it; there is only one level of rights.
type Organization struct {
	ID        int64  `json:"id"`
	Slug      string `json:"slug"`
	Name      string `json:"name"`
	CreatedAt int64  `json:"created_at"`
	Projects  int    `json:"project_count"`
	Members   int    `json:"member_count"`
}

type Member struct {
	User
	AddedAt int64 `json:"added_at"`
}

var (
	ErrLastMember  = errors.New("the last member of an organization cannot leave it")
	ErrOrgNotEmpty = errors.New("the organization still has projects")
	ErrLastOrg     = errors.New("the last organization cannot be deleted")
)

// orgCond limits a query to organizations: nil means all of them, an empty list none.
func orgCond(column string, orgs []int64) (string, []any) {
	if orgs == nil {
		return "1=1", nil
	}
	if len(orgs) == 0 {
		return "0", nil
	}
	args := make([]any, len(orgs))
	for i, id := range orgs {
		args[i] = id
	}
	return column + " IN (?" + strings.Repeat(",?", len(orgs)-1) + ")", args
}

// EnsureOrganization creates the first organization when there is none and moves
// everything that existed before organizations into it, with every user as a member.
func (s *Store) EnsureOrganization(ctx context.Context, slug, name string) (created bool, err error) {
	err = s.tx(ctx, func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM organizations`).Scan(&n); err != nil || n > 0 {
			return err
		}
		id, err := insertOrg(ctx, tx, slug, name)
		if err != nil {
			return err
		}
		created = true
		for _, q := range []string{
			`UPDATE projects SET org_id=? WHERE org_id=0`,
			`UPDATE runs SET org_id=? WHERE org_id=0`,
			`UPDATE tokens SET org_id=? WHERE org_id=0 AND kind='api'`,
		} {
			if _, err := tx.ExecContext(ctx, q, id); err != nil {
				return err
			}
		}
		return addAllUsers(ctx, tx, id)
	})
	return created && err == nil, err
}

func insertOrg(ctx context.Context, tx *sql.Tx, slug, name string) (int64, error) {
	res, err := tx.ExecContext(ctx, `INSERT INTO organizations(slug,name,created_at) VALUES(?,?,?)`, slug, name, Now())
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func addAllUsers(ctx context.Context, tx *sql.Tx, orgID int64) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO organization_members(org_id,user_id,added_at) SELECT ?,id,? FROM users`, orgID, Now())
	return err
}

// CreateOrganization makes userID its first member. Without a user (login is
// off) every account becomes one, so that it stays reachable once login is on.
func (s *Store) CreateOrganization(ctx context.Context, slug, name string, userID int64) (*Organization, error) {
	err := s.tx(ctx, func(tx *sql.Tx) error {
		id, err := insertOrg(ctx, tx, slug, name)
		if err != nil {
			return err
		}
		if userID == 0 {
			return addAllUsers(ctx, tx, id)
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO organization_members(org_id,user_id,added_at) VALUES(?,?,?)`, id, userID, Now())
		return err
	})
	if err != nil {
		return nil, err
	}
	return s.GetOrganizationBySlug(ctx, slug)
}

const orgSelect = `SELECT o.id,o.slug,o.name,o.created_at,
	(SELECT COUNT(*) FROM projects p WHERE p.org_id=o.id),
	(SELECT COUNT(*) FROM organization_members m WHERE m.org_id=o.id) FROM organizations o`

func scanOrg(sc interface{ Scan(...any) error }) (*Organization, error) {
	var o Organization
	if err := sc.Scan(&o.ID, &o.Slug, &o.Name, &o.CreatedAt, &o.Projects, &o.Members); err != nil {
		return nil, notFound(err)
	}
	return &o, nil
}

func (s *Store) ListOrganizations(ctx context.Context, orgs []int64) ([]Organization, error) {
	cond, args := orgCond("o.id", orgs)
	rows, err := s.db.QueryContext(ctx, orgSelect+` WHERE `+cond+` ORDER BY o.id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Organization{}
	for rows.Next() {
		o, err := scanOrg(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *o)
	}
	return out, rows.Err()
}

func (s *Store) GetOrganizationBySlug(ctx context.Context, slug string) (*Organization, error) {
	return scanOrg(s.db.QueryRowContext(ctx, orgSelect+` WHERE o.slug=?`, slug))
}

func (s *Store) RenameOrganization(ctx context.Context, id int64, name string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE organizations SET name=? WHERE id=?`, name, id)
	return err
}

// DeleteOrganization deletes an organization without projects, with its API
// tokens. Runs left from deleted projects go to nobody until retention removes them.
func (s *Store) DeleteOrganization(ctx context.Context, id int64) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		var projects, all int
		if err := tx.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM projects WHERE org_id=?),(SELECT COUNT(*) FROM organizations)`, id).Scan(&projects, &all); err != nil {
			return err
		}
		switch {
		case projects > 0:
			return ErrOrgNotEmpty
		case all <= 1:
			return ErrLastOrg
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM tokens WHERE org_id=? AND kind='api'`, id); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM organizations WHERE id=?`, id)
		return err
	})
}

// UserOrgs returns the organizations a user is a member of; never nil.
func (s *Store) UserOrgs(ctx context.Context, userID int64) ([]int64, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT org_id FROM organization_members WHERE user_id=? ORDER BY org_id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

func (s *Store) ListMembers(ctx context.Context, orgID int64) ([]Member, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT u.id,u.email,u.name,u.created_at,m.added_at FROM organization_members m
		JOIN users u ON u.id=m.user_id WHERE m.org_id=? ORDER BY m.added_at,u.id`, orgID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Member{}
	for rows.Next() {
		var m Member
		if err := rows.Scan(&m.ID, &m.Email, &m.Name, &m.CreatedAt, &m.AddedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// AddMember reports whether the user was not a member yet.
func (s *Store) AddMember(ctx context.Context, orgID, userID int64) (bool, error) {
	res, err := s.db.ExecContext(ctx, `INSERT INTO organization_members(org_id,user_id,added_at) VALUES(?,?,?) ON CONFLICT DO NOTHING`, orgID, userID, Now())
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

func (s *Store) RemoveMember(ctx context.Context, orgID, userID int64) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		var isMember, all int
		if err := tx.QueryRowContext(ctx, `SELECT COALESCE(SUM(user_id=?),0),COUNT(*) FROM organization_members WHERE org_id=?`, userID, orgID).Scan(&isMember, &all); err != nil {
			return err
		}
		switch {
		case isMember == 0:
			return ErrNotFound
		case all <= 1:
			return ErrLastMember
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM organization_members WHERE org_id=? AND user_id=?`, orgID, userID)
		return err
	})
}

// JoinAllOrganizations makes the first account a member of what already exists.
func (s *Store) JoinAllOrganizations(ctx context.Context, userID int64) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO organization_members(org_id,user_id,added_at) SELECT id,?,? FROM organizations WHERE true ON CONFLICT DO NOTHING`, userID, Now())
	return err
}

// SoleMemberOf names an organization that would be left without members.
func (s *Store) SoleMemberOf(ctx context.Context, userID int64) (string, error) {
	var name string
	err := s.db.QueryRowContext(ctx, `SELECT o.name FROM organizations o JOIN organization_members m ON m.org_id=o.id AND m.user_id=?
		WHERE (SELECT COUNT(*) FROM organization_members x WHERE x.org_id=o.id)=1 LIMIT 1`, userID).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return name, err
}

// The organization of a run, test or job; ErrNotFound when it does not exist.

func (s *Store) RunOrg(ctx context.Context, runID string) (int64, error) {
	return s.orgOf(ctx, `SELECT org_id FROM runs WHERE id=?`, runID)
}

func (s *Store) TestOrg(ctx context.Context, id int64) (int64, error) {
	return s.orgOf(ctx, `SELECT r.org_id FROM tests t JOIN runs r ON r.id=t.run_id WHERE t.id=?`, id)
}

func (s *Store) TestOrgByUUID(ctx context.Context, uuid string) (int64, error) {
	return s.orgOf(ctx, `SELECT r.org_id FROM tests t JOIN runs r ON r.id=t.run_id WHERE t.uuid=?`, uuid)
}

func (s *Store) JobOrg(ctx context.Context, id int64) (int64, error) {
	return s.orgOf(ctx, `SELECT r.org_id FROM jobs j JOIN runs r ON r.id=j.run_id WHERE j.id=?`, id)
}

func (s *Store) orgOf(ctx context.Context, query string, arg any) (int64, error) {
	var id int64
	err := s.db.QueryRowContext(ctx, query, arg).Scan(&id)
	return id, notFound(err)
}
