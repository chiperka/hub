package store

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A query whose context is cancelled while its rows are read must not keep a
// read transaction open: that blocked every WAL checkpoint in production and
// the WAL grew by gigabytes a day (GEO-1073).
func TestCancelledQueryKeepsWALCheckpointing(t *testing.T) {
	p := filepath.Join(t.TempDir(), "chiperka.db")
	s, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	for i := 0; i < 2000; i++ {
		if err := s.SetSetting(ctx, "k"+strings.Repeat("0", i%50)+string(rune('a'+i%26))+time.Now().String(), "v"); err != nil {
			t.Fatal(err)
		}
	}

	// Cancel at random points of the query, also after it produced its rows.
	for i := 0; i < 400; i++ {
		qctx, cancel := context.WithCancel(ctx)
		go func(d time.Duration) { time.Sleep(d); cancel() }(time.Duration(i%40) * 25 * time.Microsecond)
		rows, err := s.db.QueryContext(qctx, `SELECT a.key, b.value FROM settings a, settings b ORDER BY a.key, b.key LIMIT 50000`)
		if err == nil {
			for rows.Next() {
			}
			rows.Close()
		}
		cancel()
	}

	var busy, logFrames, checkpointed int
	if err := s.db.QueryRowContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`).Scan(&busy, &logFrames, &checkpointed); err != nil {
		t.Fatal(err)
	}
	if busy != 0 {
		t.Fatalf("checkpoint blocked by a reader left open by a cancelled query (log %d, checkpointed %d)", logFrames, checkpointed)
	}

	big := strings.Repeat("x", 8000)
	for i := 0; i < 5000; i++ {
		if err := s.SetSetting(ctx, "big", big+string(rune('a'+i%26))); err != nil {
			t.Fatal(err)
		}
	}
	fi, err := os.Stat(p + "-wal")
	if err != nil {
		t.Fatal(err)
	}
	if fi.Size() > 16<<20 {
		t.Fatalf("WAL grew to %d bytes: a cancelled query blocks checkpoints", fi.Size())
	}
}
