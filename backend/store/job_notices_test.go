package store

import (
	"database/sql"
	"net/url"
	"path/filepath"
	"reflect"
	"testing"
	"testing/fstest"

	"modernc.org/sqlite"
)

// TestMigrate_jobNotices upgrades a database from before a notice could be a job's: the notices
// table is rebuilt, the notices it holds survive and the chat shows them, and a notice with no run
// can be stored.
func TestMigrate_jobNotices(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	uri := url.URL{Scheme: "file", Path: filepath.Join(t.TempDir(), _dbFile), RawQuery: _dsnParams}
	conn, err := sqlite.NewConnector(uri.String())
	if err != nil {
		t.Fatal(err)
	}
	db := sql.OpenDB(conn)
	t.Cleanup(func() { _ = db.Close() })
	noBackup := func(int) error { return nil }

	before := fstest.MapFS{}
	entries, err := _migrations.ReadDir("migrations")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() >= "024_" {
			continue
		}
		body, err := _migrations.ReadFile("migrations/" + e.Name())
		if err != nil {
			t.Fatal(err)
		}
		before["migrations/"+e.Name()] = &fstest.MapFile{Data: body}
	}
	if err := migrate(ctx, db, before, noBackup); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO events (id, bot_id, source, source_id, payload, created_at)
			VALUES (4, 1, 'chat', 'm1', '{"text":"hi"}', 1000)`,
		`INSERT INTO runs (id, bot_id, started_at, ended_at) VALUES (7, 1, 1100, 1200)`,
		`INSERT INTO notices (id, run_id, after_event, tool, file, created_at)
			VALUES (3, 7, 4, 'Write', 'artifacts/job-hunt.md', 2000)`,
	} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}

	if err := migrate(ctx, db, _migrations, noBackup); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO notices (after_event, tool, file, created_at)
		VALUES (4, 'job', 'artifacts/fares.md', 3000)`); err != nil {
		t.Fatalf("a notice with no run: %v", err)
	}

	chat, err := (&Store{db: db, read: db}).Chat(ctx, 1, 40)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, n := range chat.Notices {
		got = append(got, n.After+" "+n.Tool+" "+n.File)
	}
	if want := []string{"m1 Write artifacts/job-hunt.md", "m1 job artifacts/fares.md"}; !reflect.DeepEqual(got, want) {
		t.Errorf("the chat's notices %q, want %q", got, want)
	}
}
