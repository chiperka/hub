package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
)

// A database created before cloud_servers.price_unknown existed gets the column.
func TestOpenAddsNewColumns(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hub.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE cloud_servers (id TEXT PRIMARY KEY, provider TEXT NOT NULL, status TEXT NOT NULL, created_at INTEGER NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO cloud_servers(id,provider,status,created_at) VALUES('ci-old','aws','deleted',1)`); err != nil {
		t.Fatal(err)
	}
	db.Close()

	for i := 0; i < 2; i++ { // the second open must not add it again
		s, err := Open(path)
		if err != nil {
			t.Fatalf("open %d: %v", i, err)
		}
		var unknown bool
		if err := s.db.QueryRowContext(context.Background(), `SELECT price_unknown FROM cloud_servers WHERE id='ci-old'`).Scan(&unknown); err != nil || unknown {
			t.Fatalf("open %d: price_unknown %v, %v", i, unknown, err)
		}
		s.Close()
	}
}

// A hub from before organizations moves what it has into the first one.
func TestEnsureOrganizationTakesOverExistingData(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "hub.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{ // the tables as 1.9.0 created them
		`CREATE TABLE users (id INTEGER PRIMARY KEY AUTOINCREMENT, email TEXT NOT NULL UNIQUE, password_hash TEXT NOT NULL, created_at INTEGER NOT NULL)`,
		`CREATE TABLE tokens (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL, kind TEXT NOT NULL, token_hash TEXT NOT NULL UNIQUE, prefix TEXT NOT NULL, created_at INTEGER NOT NULL, last_used_at INTEGER NOT NULL DEFAULT 0)`,
		`CREATE TABLE projects (id INTEGER PRIMARY KEY AUTOINCREMENT, slug TEXT NOT NULL UNIQUE, name TEXT NOT NULL, created_at INTEGER NOT NULL, config TEXT NOT NULL DEFAULT '', secrets TEXT NOT NULL DEFAULT '')`,
		`INSERT INTO users(email,password_hash,created_at) VALUES('a@x.cz','h',1),('b@x.cz','h',1)`,
		`INSERT INTO tokens(name,kind,token_hash,prefix,created_at) VALUES('ci','api','1','cpk_',1),('w','worker','2','spt_',1)`,
		`INSERT INTO projects(slug,name,created_at,secrets) VALUES('geobase','GEObase',1,'sealed'),('geoprice','geoprice',1,'')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()

	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.db.Exec(`INSERT INTO runs(id,project_id,status,started_at) VALUES('r1',1,'passed',1),('r2',NULL,'passed',1)`); err != nil {
		t.Fatal(err)
	}
	for i := range 2 { // the second start changes nothing
		if created, err := s.EnsureOrganization(ctx, "geomat", "Geomat"); err != nil || created != (i == 0) {
			t.Fatalf("start %d: created %v, %v", i, created, err)
		}
	}
	orgs, _ := s.ListOrganizations(ctx, nil)
	if len(orgs) != 1 || orgs[0].Projects != 2 || orgs[0].Members != 2 {
		t.Fatalf("organizations: %+v", orgs)
	}
	only := []int64{orgs[0].ID}
	projects, _ := s.ListProjects(ctx, only)
	if len(projects) != 2 || projects[0].Org != "geomat" || projects[0].Secrets != "sealed" {
		t.Fatalf("projects: %+v", projects)
	}
	if _, n, _ := s.ListRuns(ctx, RunFilter{Orgs: only}); n != 2 {
		t.Fatalf("%d runs", n)
	}
	if tokens, _ := s.ListAPITokens(ctx, only); len(tokens) != 1 || tokens[0].Name != "ci" {
		t.Fatalf("tokens: %+v", tokens)
	}
}
