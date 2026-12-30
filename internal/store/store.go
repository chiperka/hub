// Package store is the SQLite persistence layer of chiperka-hub.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	_ "modernc.org/sqlite"
)

// ErrNotFound is returned when a row does not exist.
var ErrNotFound = errors.New("not found")

type Store struct {
	db   *sql.DB
	path string
}

const schema = `
CREATE TABLE IF NOT EXISTS settings (
	key   TEXT PRIMARY KEY,
	value TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS users (
	id            INTEGER PRIMARY KEY AUTOINCREMENT,
	email         TEXT NOT NULL UNIQUE,
	password_hash TEXT NOT NULL,
	created_at    INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS sessions (
	token_hash TEXT PRIMARY KEY,
	user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	expires_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_sessions_user ON sessions(user_id);
CREATE TABLE IF NOT EXISTS tokens (
	id           INTEGER PRIMARY KEY AUTOINCREMENT,
	name         TEXT NOT NULL,
	kind         TEXT NOT NULL,
	token_hash   TEXT NOT NULL UNIQUE,
	prefix       TEXT NOT NULL,
	created_at   INTEGER NOT NULL,
	last_used_at INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS projects (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	slug       TEXT NOT NULL UNIQUE,
	name       TEXT NOT NULL,
	created_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS workers (
	id             TEXT PRIMARY KEY,
	name           TEXT NOT NULL,
	token_id       INTEGER,
	is_local       INTEGER NOT NULL DEFAULT 0,
	status         TEXT NOT NULL DEFAULT 'waiting',
	paused         INTEGER NOT NULL DEFAULT 0,
	hostname       TEXT NOT NULL DEFAULT '',
	version        TEXT NOT NULL DEFAULT '',
	concurrency    INTEGER NOT NULL DEFAULT 0,
	capacity       INTEGER NOT NULL DEFAULT 0,
	max_containers INTEGER NOT NULL DEFAULT 0,
	active_tests   INTEGER NOT NULL DEFAULT 0,
	current_run_id TEXT NOT NULL DEFAULT '',
	commands       TEXT NOT NULL DEFAULT '[]',
	created_at     INTEGER NOT NULL,
	registered_at  INTEGER NOT NULL DEFAULT 0,
	last_heartbeat INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS runs (
	id              TEXT PRIMARY KEY,
	project_id      INTEGER,
	status          TEXT NOT NULL,
	source          TEXT NOT NULL DEFAULT 'cli',
	version         TEXT NOT NULL DEFAULT '',
	total           INTEGER NOT NULL DEFAULT 0,
	passed          INTEGER NOT NULL DEFAULT 0,
	failed          INTEGER NOT NULL DEFAULT 0,
	errored         INTEGER NOT NULL DEFAULT 0,
	skipped         INTEGER NOT NULL DEFAULT 0,
	cancelled_tests INTEGER NOT NULL DEFAULT 0,
	pending         INTEGER NOT NULL DEFAULT 0,
	running         INTEGER NOT NULL DEFAULT 0,
	snapshots_ready INTEGER NOT NULL DEFAULT 1,
	cancelled       INTEGER NOT NULL DEFAULT 0,
	created_by      TEXT NOT NULL DEFAULT '',
	rerun_of        TEXT NOT NULL DEFAULT '',
	started_at      INTEGER NOT NULL,
	completed_at    INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_runs_started ON runs(started_at DESC);
CREATE TABLE IF NOT EXISTS suites (
	id        INTEGER PRIMARY KEY AUTOINCREMENT,
	run_id    TEXT NOT NULL REFERENCES runs(id) ON DELETE CASCADE,
	name      TEXT NOT NULL,
	file_path TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_suites_run ON suites(run_id);
CREATE TABLE IF NOT EXISTS tests (
	id            INTEGER PRIMARY KEY AUTOINCREMENT,
	uuid          TEXT NOT NULL UNIQUE,
	run_id        TEXT NOT NULL REFERENCES runs(id) ON DELETE CASCADE,
	suite_id      INTEGER NOT NULL REFERENCES suites(id) ON DELETE CASCADE,
	name          TEXT NOT NULL,
	description   TEXT NOT NULL DEFAULT '',
	tags          TEXT NOT NULL DEFAULT '',
	endpoint      TEXT NOT NULL DEFAULT '',
	status        TEXT NOT NULL,
	error_message TEXT NOT NULL DEFAULT '',
	duration_ms   INTEGER NOT NULL DEFAULT 0,
	definition    TEXT NOT NULL,
	job_id        INTEGER NOT NULL DEFAULT 0,
	worker_id     TEXT NOT NULL DEFAULT '',
	started_at    INTEGER NOT NULL DEFAULT 0,
	completed_at  INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_tests_run ON tests(run_id);
-- Deleting a run cascades to tests once per suite; without the index each one scans all tests.
CREATE INDEX IF NOT EXISTS idx_tests_suite ON tests(suite_id);
CREATE TABLE IF NOT EXISTS jobs (
	id               INTEGER PRIMARY KEY AUTOINCREMENT,
	run_id           TEXT NOT NULL REFERENCES runs(id) ON DELETE CASCADE,
	test_id          INTEGER NOT NULL REFERENCES tests(id) ON DELETE CASCADE,
	status           TEXT NOT NULL,
	result           TEXT NOT NULL DEFAULT '',
	dag              TEXT NOT NULL,
	weight           INTEGER NOT NULL DEFAULT 1,
	container_count  INTEGER NOT NULL DEFAULT 1,
	worker_id        TEXT NOT NULL DEFAULT '',
	token            TEXT NOT NULL DEFAULT '',
	retry_count      INTEGER NOT NULL DEFAULT 0,
	step_results     TEXT NOT NULL DEFAULT '',
	error_message    TEXT NOT NULL DEFAULT '',
	duration_ms      INTEGER NOT NULL DEFAULT 0,
	idempotency_key  TEXT NOT NULL DEFAULT '',
	created_at       INTEGER NOT NULL,
	claimed_at       INTEGER NOT NULL DEFAULT 0,
	acked_at         INTEGER NOT NULL DEFAULT 0,
	last_progress_at INTEGER NOT NULL DEFAULT 0,
	completed_at     INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_jobs_status ON jobs(status, id);
CREATE INDEX IF NOT EXISTS idx_jobs_test ON jobs(test_id);
CREATE INDEX IF NOT EXISTS idx_jobs_token ON jobs(token);
-- Per-worker job counts (worker list, autoscaler) and per-run job queries.
CREATE INDEX IF NOT EXISTS idx_jobs_worker ON jobs(worker_id, status, weight);
CREATE INDEX IF NOT EXISTS idx_jobs_run ON jobs(run_id);
CREATE TABLE IF NOT EXISTS step_progress (
	job_id      INTEGER NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
	step        TEXT NOT NULL,
	status      TEXT NOT NULL,
	duration_ms INTEGER NOT NULL DEFAULT 0,
	error       TEXT NOT NULL DEFAULT '',
	started_at  INTEGER NOT NULL DEFAULT 0,
	updated_at  INTEGER NOT NULL,
	PRIMARY KEY (job_id, step)
);
CREATE TABLE IF NOT EXISTS artifacts (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	test_id    INTEGER NOT NULL REFERENCES tests(id) ON DELETE CASCADE,
	job_id     INTEGER NOT NULL DEFAULT 0,
	name       TEXT NOT NULL,
	size       INTEGER NOT NULL,
	created_at INTEGER NOT NULL,
	UNIQUE (test_id, name)
);
CREATE TABLE IF NOT EXISTS run_snapshots (
	run_id TEXT NOT NULL REFERENCES runs(id) ON DELETE CASCADE,
	path   TEXT NOT NULL,
	size   INTEGER NOT NULL,
	PRIMARY KEY (run_id, path)
);
`

// Open opens (and migrates) the SQLite database at path.
func Open(path string) (*Store, error) {
	// journal_size_limit shrinks the WAL back to 64 MB after a checkpoint, so a
	// burst of writes does not keep its disk space for good.
	dsn := fmt.Sprintf("file:%s?_pragma=busy_timeout(10000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)&_pragma=journal_size_limit(%d)", path, walSizeLimit)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	// A single connection serialises all access and avoids SQLITE_BUSY entirely.
	// A separate read-only pool beside it was tried in 1.4.7 and stalled every
	// write in production with 4 cloud servers, so reads stay here too.
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema + cloudSchema + performanceSchema + orgSchema); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}
	// Columns added after a table was first created; CREATE TABLE IF NOT EXISTS skips them.
	for _, c := range []struct{ table, column, def string }{
		{"cloud_servers", "price_unknown", "INTEGER NOT NULL DEFAULT 0"},
		{"cloud_servers", "purpose", "TEXT NOT NULL DEFAULT ''"},
		{"cloud_servers", "image", "TEXT NOT NULL DEFAULT ''"},
		{"projects", "config", "TEXT NOT NULL DEFAULT ''"},
		{"projects", "secrets", "TEXT NOT NULL DEFAULT ''"},
		{"runs", "branch", "TEXT NOT NULL DEFAULT ''"},
		{"runs", "commit_sha", "TEXT NOT NULL DEFAULT ''"},
		{"runs", "origin", "TEXT NOT NULL DEFAULT ''"},
		{"users", "name", "TEXT NOT NULL DEFAULT ''"},
		{"projects", "org_id", "INTEGER NOT NULL DEFAULT 0"},
		{"runs", "org_id", "INTEGER NOT NULL DEFAULT 0"},
		{"tokens", "org_id", "INTEGER NOT NULL DEFAULT 0"}, // API tokens only; workers serve all organizations
	} {
		if err := addColumn(db, c.table, c.column, c.def); err != nil {
			db.Close()
			return nil, fmt.Errorf("migrate %s.%s: %w", c.table, c.column, err)
		}
	}
	if _, err := db.Exec(`CREATE INDEX IF NOT EXISTS idx_runs_branch ON runs(project_id, branch, started_at)`); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}
	return &Store{db: db, path: path}, nil
}

func addColumn(db *sql.DB, table, column, def string) error {
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info(?) WHERE name=?`, table, column).Scan(&n); err != nil || n > 0 {
		return err
	}
	_, err := db.Exec(fmt.Sprintf(`ALTER TABLE %s ADD COLUMN %s %s`, table, column, def))
	return err
}

func (s *Store) Close() error { return s.db.Close() }

// Path is the database file; its WAL sits beside it with a -wal suffix.
func (s *Store) Path() string { return s.path }

const walSizeLimit = 64 << 20

// Checkpoint copies the WAL into the database without waiting for anyone
// (PRAGMA wal_checkpoint(PASSIVE)). It reports the WAL frames and how many of
// them are in the database: fewer means a reader holds an old snapshot, and
// while one does the WAL can only grow.
func (s *Store) Checkpoint(ctx context.Context) (frames, checkpointed int, err error) {
	var busy int
	err = s.db.QueryRowContext(ctx, `PRAGMA wal_checkpoint(PASSIVE)`).Scan(&busy, &frames, &checkpointed)
	return frames, checkpointed, err
}

// DBStats reports the connection pool: WaitCount and WaitDuration show how
// long callers queued for the single connection.
func (s *Store) DBStats() sql.DBStats { return s.db.Stats() }

// Now returns the current time in unix milliseconds — the time unit of every column.
func Now() int64 { return time.Now().UnixMilli() }

func (s *Store) tx(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}

// GetSetting returns a setting value or "" when unset.
func (s *Store) GetSetting(ctx context.Context, key string) string {
	var v string
	s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key=?`, key).Scan(&v)
	return v
}

func (s *Store) SetSetting(ctx context.Context, key, value string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, value)
	return err
}

func notFound(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}
