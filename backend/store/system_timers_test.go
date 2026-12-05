package store

import (
	"database/sql"
	"net/url"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"

	"modernc.org/sqlite"
)

// TestMigrate_systemTimers upgrades a database from before the system timer: the timers table is
// rebuilt, and the routine's bookmarks, the follow-up's event and every id survive, on a connection
// with foreign keys on, where dropping timers would cascade into bookmarks.
func TestMigrate_systemTimers(t *testing.T) {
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
		if strings.HasPrefix(e.Name(), "018_") {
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
			VALUES (4, 1, 'chat', 'm1', '{"text":"hi"}', 1)`,
		`INSERT INTO timers (id, bot_id, kind, name, prompt, schedule, paused, next_run_at, created_at,
			updated_at, skills) VALUES (5, 1, 'routine', 'Standup', 'Summarise.', 'daily 09:00', 0, 700,
			10, 11, '["triage"]')`,
		`INSERT INTO timers (id, bot_id, kind, name, prompt, key, after_event, next_run_at, created_at,
			updated_at) VALUES (9, 1, 'followup', 'Ping Sam', 'Ping.', 'k', 4, 800, 12, 13)`,
		`INSERT INTO bookmarks (timer_id, source, since, updated_at)
			VALUES (5, 'slack', 111, 222), (5, 'gmail', 333, 444)`,
	} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	var on int
	if err := db.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&on); err != nil || on != 1 {
		t.Fatalf("foreign_keys = %d, %v, want 1: the test would prove nothing", on, err)
	}

	if err := migrate(ctx, db, _migrations, noBackup); err != nil {
		t.Fatal(err)
	}

	lines := func(query string) []string {
		t.Helper()
		rows, err := db.QueryContext(ctx, query)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = rows.Close() }()
		var out []string
		for rows.Next() {
			var line string
			if err := rows.Scan(&line); err != nil {
				t.Fatal(err)
			}
			out = append(out, line)
		}
		return out
	}
	marks := lines(`SELECT timer_id || ' ' || source || ' ' || since || ' ' || updated_at FROM bookmarks
		ORDER BY source`)
	if want := []string{"5 gmail 333 444", "5 slack 111 222"}; !reflect.DeepEqual(marks, want) {
		t.Errorf("bookmarks %q, want %q", marks, want)
	}
	timers := lines(`SELECT id || '|' || bot_id || '|' || kind || '|' || name || '|' || prompt || '|' ||
		schedule || '|' || paused || '|' || COALESCE(next_run_at, '') || '|' || key || '|' ||
		COALESCE(after_event, '') || '|' || created_at || '|' || updated_at || '|' || skills
		FROM timers ORDER BY id`)
	want := []string{
		`5|1|routine|Standup|Summarise.|daily 09:00|0|700|||10|11|["triage"]`,
		`9|1|followup|Ping Sam|Ping.||0|800|k|4|12|13|[]`,
	}
	if !reflect.DeepEqual(timers, want) {
		t.Errorf("timers %q, want %q", timers, want)
	}
	if broken := lines("SELECT 'broken' FROM pragma_foreign_key_check"); len(broken) != 0 {
		t.Errorf("%d foreign keys broken", len(broken))
	}

	insert := `INSERT INTO timers (bot_id, kind, name, prompt, created_at, updated_at)
		VALUES (1, 'system', 'tidy-memory', '', 1, 1)`
	if _, err := db.ExecContext(ctx, insert); err != nil {
		t.Errorf("a system timer: %v", err)
	}
	if _, err := db.ExecContext(ctx, insert); err == nil {
		t.Error("a second system timer for the bot was stored")
	}
	if _, err := db.ExecContext(ctx, "DELETE FROM timers WHERE id = 5"); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM bookmarks").Scan(&left); err != nil || left != 0 {
		t.Errorf("%d bookmarks left after their routine went, %v: they still cascade", left, err)
	}
}
