package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"syscall"
	"testing"
	"testing/fstest"
	"time"

	"modernc.org/sqlite"
)

func open(t *testing.T, home string) *Store {
	t.Helper()
	s, err := Open(t.Context(), home)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

// openBot opens a fresh home and returns it with the seeded bot's id.
func openBot(t *testing.T) (*Store, int64) {
	t.Helper()
	s := open(t, t.TempDir())
	bots, err := s.Bots(t.Context())
	if err != nil || len(bots) != 1 {
		t.Fatalf("Bots = %v, %v", bots, err)
	}
	return s, bots[0].ID
}

func userVersion(t *testing.T, s *Store) int {
	t.Helper()
	var v int
	if err := s.db.QueryRowContext(t.Context(), "PRAGMA user_version").Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

// migrations is n migration files, each creating its own table.
func migrations(n int) fstest.MapFS {
	files := fstest.MapFS{}
	for i := 1; i <= n; i++ {
		files[fmt.Sprintf("migrations/%03d_t%d.sql", i, i)] =
			&fstest.MapFile{Data: fmt.Appendf(nil, "CREATE TABLE t%d (x INTEGER);", i)}
	}
	return files
}

func backupVersions(t *testing.T, dir string) []string {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(dir, "reef-*-v*.db"))
	if err != nil {
		t.Fatal(err)
	}
	var versions []string
	for _, p := range paths {
		versions = append(versions, p[strings.LastIndex(p, "-")+1:])
	}
	return versions
}

func TestHome(t *testing.T) {
	t.Parallel()

	t.Run("home.1 a second Open on the same home returns ErrLocked", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		first := open(t, home)

		_, err := Open(t.Context(), home)
		if !errors.Is(err, ErrLocked) {
			t.Fatalf("second Open error = %v, want ErrLocked", err)
		}
		if bots, err := first.Bots(t.Context()); err != nil || len(bots) != 1 {
			t.Fatalf("first Bots = %v, %v", bots, err)
		}
	})

	t.Run("home.2 each migration runs once", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		first, err := Open(t.Context(), home)
		if err != nil {
			t.Fatal(err)
		}
		if err := first.Close(); err != nil {
			t.Fatal(err)
		}

		s := open(t, home)
		files, err := _migrations.ReadDir("migrations")
		if err != nil {
			t.Fatal(err)
		}
		if got := userVersion(t, s); got != len(files) {
			t.Errorf("user_version = %d, want %d", got, len(files))
		}
		if bots, err := s.Bots(t.Context()); err != nil || len(bots) != 1 {
			t.Errorf("Bots = %v, %v, want one", bots, err)
		}
		if got := backupVersions(t, filepath.Join(home, _backupDir)); len(got) != 0 {
			t.Errorf("backups = %v, want none", got)
		}
	})

	t.Run("home.2 a migration the database already holds is not applied again", func(t *testing.T) {
		t.Parallel()
		s, _ := openBot(t)
		current := userVersion(t, s)
		tableMade := func(name string) int {
			t.Helper()
			var n int
			err := s.db.QueryRowContext(t.Context(),
				"SELECT count(*) FROM sqlite_master WHERE name = ?", name).Scan(&n)
			if err != nil {
				t.Fatal(err)
			}
			return n
		}
		for i, version := range []int{current, current - 1} {
			name := fmt.Sprintf("again%d", i)
			if err := apply(t.Context(), s.db, version, "CREATE TABLE "+name+" (x INTEGER)"); err != nil {
				t.Fatal(err)
			}
			if n := tableMade(name); n != 0 {
				t.Errorf("apply at version %d (user_version %d) ran the migration", version, current)
			}
		}
		if err := apply(t.Context(), s.db, current+1, "CREATE TABLE next (x INTEGER)"); err != nil {
			t.Fatal(err)
		}
		if n, got := tableMade("next"), userVersion(t, s); n != 1 || got != current+1 {
			t.Errorf("apply at the next version made %d tables, user_version %d, want 1 and %d", n, got, current+1)
		}
	})

	t.Run("home.3 a failed migration leaves the database as it was", func(t *testing.T) {
		t.Parallel()
		s, _ := openBot(t)
		current := userVersion(t, s)
		bad := fmt.Sprintf("%03d_bad.sql", current+1)
		files := migrations(current)
		files["migrations/"+bad] = &fstest.MapFile{
			Data: []byte("CREATE TABLE half (x INTEGER); NOT SQL;"),
		}

		err := migrate(t.Context(), s.db, files, func(int) error { return nil })
		if err == nil || !strings.Contains(err.Error(), bad) {
			t.Fatalf("migrate error = %v, want one naming %s", err, bad)
		}
		if got := userVersion(t, s); got != current {
			t.Errorf("user_version = %d, want %d", got, current)
		}
		var n int
		err = s.db.QueryRowContext(t.Context(),
			"SELECT count(*) FROM sqlite_master WHERE name = 'half'").Scan(&n)
		if err != nil || n != 0 {
			t.Errorf("table half exists = %d, %v, want 0", n, err)
		}
	})

	t.Run("home.6 a start that migrates takes one backup, of the database before it; the last 3 kept", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		s := open(t, home)
		if got := backupVersions(t, filepath.Join(home, _backupDir)); len(got) != 0 {
			t.Fatalf("backups of a fresh home = %v, want none", got)
		}
		start := func(n int) {
			t.Helper()
			if err := upgrade(t.Context(), s.db, home, migrations(n)); err != nil {
				t.Fatal(err)
			}
		}

		current := userVersion(t, s)
		start(current + 4)
		if got, want := backupVersions(t, filepath.Join(home, _backupDir)), []string{fmt.Sprintf("v%d.db", current)}; !slices.Equal(got, want) {
			t.Errorf("backups after four migrations in one start = %v, want %v", got, want)
		}
		start(current + 4)
		for n := current + 5; n <= current+7; n++ {
			start(n)
		}
		want := []string{
			fmt.Sprintf("v%d.db", current+4), fmt.Sprintf("v%d.db", current+5), fmt.Sprintf("v%d.db", current+6),
		}
		if got := backupVersions(t, filepath.Join(home, _backupDir)); !slices.Equal(got, want) {
			t.Errorf("backups = %v, want %v", got, want)
		}
	})

	t.Run("home.7 a migration that keeps failing keeps the backup from before the update", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		s := open(t, home)
		current := userVersion(t, s)
		files := migrations(current + 1)
		files[fmt.Sprintf("migrations/%03d_bad.sql", current+2)] = &fstest.MapFile{Data: []byte("NOT SQL;")}
		backups := filepath.Join(home, "backups")
		saved := filepath.Join(backups, "upgrade")
		want := []string{fmt.Sprintf("v%d.db", current)}
		if err := os.MkdirAll(saved, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(saved, "reef.db.tmp"), []byte("junk"), 0o600); err != nil {
			t.Fatal(err)
		}

		for i := 1; i <= 4; i++ {
			if err := upgrade(t.Context(), s.db, home, files); err == nil {
				t.Fatalf("start %d: want the bad migration's error", i)
			}
		}
		if got := backupVersions(t, saved); !slices.Equal(got, want) {
			t.Errorf("saved backups after four failed starts = %v, want %v", got, want)
		}
		if got := backupVersions(t, backups); len(got) != 0 {
			t.Errorf("backups after four failed starts = %v, want none", got)
		}

		if err := upgrade(t.Context(), s.db, home, migrations(current+2)); err != nil {
			t.Fatal(err)
		}
		if got := backupVersions(t, backups); !slices.Equal(got, want) {
			t.Errorf("backups after the start that applied every migration = %v, want %v", got, want)
		}
		if left, err := os.ReadDir(saved); err != nil || len(left) != 0 {
			t.Errorf("%s after it = %v, %v, want empty", saved, left, err)
		}
	})

	t.Run("home.5 a fresh home has one seeded bot", func(t *testing.T) {
		t.Parallel()
		s := open(t, t.TempDir())

		bots, err := s.Bots(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		for i := range bots {
			bots[i].ID, bots[i].LastActivity = 0, time.Time{}
		}
		want := []Bot{{
			Name:        "Reef",
			Persona:     "You help the owner with whatever they ask, plainly and briefly.",
			Model:       "sonnet",
			Effort:      "medium",
			Look:        "jellyfish",
			Colour:      "orange",
			Timezone:    localZone(),
			Connections: []string{},
			Coding:      "off",
		}}
		if !reflect.DeepEqual(bots, want) {
			t.Errorf("Bots = %+v, want %+v", bots, want)
		}
	})

	t.Run("home.9 a deleted bot's id goes to no new bot, on a home whose bots table predates AUTOINCREMENT too", func(t *testing.T) {
		t.Parallel()
		old := t.TempDir()
		files := fstest.MapFS{}
		entries, err := _migrations.ReadDir("migrations")
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			b, err := _migrations.ReadFile("migrations/" + e.Name())
			if err != nil {
				t.Fatal(err)
			}
			b = []byte(strings.Replace(string(b), " AUTOINCREMENT", "", 1))
			files["migrations/"+e.Name()] = &fstest.MapFile{Data: b}
		}
		conn, err := sqlite.NewConnector("file:" + filepath.Join(old, _dbFile))
		if err != nil {
			t.Fatal(err)
		}
		db := sql.OpenDB(conn)
		if err := migrate(t.Context(), db, files, func(int) error { return nil }); err != nil {
			t.Fatal(err)
		}
		_ = db.Close()

		for _, home := range []string{t.TempDir(), old} {
			s := open(t, home)
			n := NewBot{Name: "Gone", Model: "sonnet", Effort: "medium", Look: "jellyfish", Colour: "orange"}
			gone, err := s.CreateBot(t.Context(), n, "")
			if err != nil {
				t.Fatal(err)
			}
			if err := s.DeleteBot(t.Context(), gone.ID); err != nil {
				t.Fatal(err)
			}
			n.Name = "New"
			next, err := s.CreateBot(t.Context(), n, "")
			if err != nil {
				t.Fatal(err)
			}
			if next.ID != gone.ID+1 {
				t.Errorf("%s: the bot after deleted id %d got id %d, want %d", home, gone.ID, next.ID, gone.ID+1)
			}
		}
	})

	t.Run("home.12 the chat and sidebar queries find each reply's sort key through the events_run index", func(t *testing.T) {
		t.Parallel()
		s, _ := openBot(t)
		for name, q := range map[string]struct {
			sql  string
			args []any
		}{
			"find":     {_findQuery, []any{0, 1, 1, "m1"}},
			"messages": {_messagesQuery, []any{0, 1, 1, 1.5, 1, 1, 41}},
			"listBots": {_botsQuery, []any{0, 0}},
		} {
			rows, err := s.db.QueryContext(t.Context(), "EXPLAIN QUERY PLAN "+q.sql, q.args...)
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			var plan []string
			for rows.Next() {
				var id, parent, unused int
				var detail string
				if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
					t.Fatalf("%s: %v", name, err)
				}
				plan = append(plan, detail)
			}
			_ = rows.Close()
			const want = "SEARCH events USING INDEX events_run (bot_id=? AND run_id=?)"
			if !slices.Contains(plan, want) {
				t.Errorf("%s plan is %q, want a row %q", name, plan, want)
			}
		}
	})

	t.Run("home.13 a save made during a chat or sidebar read never gets SQLITE_BUSY: chat and sidebar reads return while a save holds the write lock", func(t *testing.T) {
		t.Parallel()
		s, bot := openBot(t)
		for _, id := range []string{"m1", "m2"} {
			if err := s.AddMessage(t.Context(), bot, id, "text"); err != nil {
				t.Fatal(err)
			}
		}
		save, err := s.db.BeginTx(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = save.Rollback() }()
		if _, err := save.ExecContext(t.Context(), "UPDATE bots SET name = name"); err != nil {
			t.Fatal(err)
		}

		within := func() context.Context {
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			t.Cleanup(cancel)
			return ctx
		}
		if _, err := s.Chat(within(), bot, 40); err != nil {
			t.Errorf("Chat: %v", err)
		}
		if _, err := s.Before(within(), bot, "m2", 40); err != nil {
			t.Errorf("Before: %v", err)
		}
		if _, err := s.Bots(within()); err != nil {
			t.Errorf("Bots: %v", err)
		}
	})

	t.Run("home.21 every foreign key into rows a bot's delete removes has an index to find them by", func(t *testing.T) {
		t.Parallel()
		s, _ := openBot(t)
		exempt := map[string]bool{
			"undos.card_id": true, // it is the table's rowid, which pragma_index_list does not list
		}
		// A delete removes one row of bots, so that parent costs each child table one scan at most.
		rows, err := s.db.QueryContext(t.Context(), `SELECT m.name || '.' || f."from"
			FROM sqlite_schema m, pragma_foreign_key_list(m.name) f
			WHERE m.type = 'table' AND f."table" != 'bots' AND NOT EXISTS (
				SELECT 1 FROM pragma_index_list(m.name) i, pragma_index_info(i.name) c
				WHERE NOT i.partial AND c.seqno = 0 AND c.name = f."from")`)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var column string
			if err := rows.Scan(&column); err != nil {
				t.Fatal(err)
			}
			if !exempt[column] {
				t.Errorf("%s has no index: each row deleted from its parent scans the whole table", column)
			}
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("home.22 deleting a bot with notices removes them and leaves another bot's", func(t *testing.T) {
		t.Parallel()
		s, kept := openBot(t)
		ctx := t.Context()
		b, err := s.CreateBot(ctx, NewBot{Name: "Gone", Model: "sonnet", Effort: "medium"}, "")
		if err != nil {
			t.Fatal(err)
		}
		for _, bot := range []int64{kept, b.ID} {
			if err := s.AddMessage(ctx, bot, "m1", "hi"); err != nil {
				t.Fatal(err)
			}
			c, err := s.Claim(ctx, bot, KindChat)
			if err != nil {
				t.Fatal(err)
			}
			if err := s.AddNotice(ctx, c.RunID, "remember", "people.md"); err != nil {
				t.Fatal(err)
			}
			if err := s.Commit(ctx, c.RunID, "hi", "hello", Meta{}, Session{}); err != nil {
				t.Fatal(err)
			}
			// A job's notice has no run.
			if _, err := s.db.ExecContext(ctx, `INSERT INTO notices (after_event, tool, file, created_at)
				SELECT max(id), 'job', 'artifacts/fares.md', 1 FROM events WHERE bot_id = ?`, bot); err != nil {
				t.Fatal(err)
			}
		}

		if err := s.DeleteBot(ctx, b.ID); err != nil {
			t.Fatalf("DeleteBot: %v", err)
		}

		chat, err := s.Chat(ctx, kept, 10)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, n := range chat.Notices {
			got = append(got, n.After+" "+n.File)
		}
		if want := []string{"m1 people.md", "m1 artifacts/fares.md"}; !slices.Equal(got, want) {
			t.Errorf("the other bot's notices = %q, want %q", got, want)
		}
		var left int
		if err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM notices").Scan(&left); err != nil || left != 2 {
			t.Errorf("notices stored = %d, %v, want 2", left, err)
		}
	})
}

// Not parallel: the umask is the whole process's, and one that hides the group and others would hide
// a wrong mode.
func TestOpen_dbMode(t *testing.T) {
	t.Run("home.23 reef.db is created with mode 0600", func(t *testing.T) {
		was := syscall.Umask(0)
		t.Cleanup(func() { syscall.Umask(was) })
		home := t.TempDir()
		open(t, home)

		info, err := os.Stat(filepath.Join(home, "reef.db"))
		if err != nil {
			t.Fatal(err)
		}
		if got := info.Mode().Perm(); got != 0o600 {
			t.Errorf("reef.db mode = %o, want 600", got)
		}
	})
}

func keepSlot(t Timer, _ string, _ time.Time) (time.Time, error) { return t.Next, nil }

func TestTimezone(t *testing.T) {
	t.Parallel()

	t.Run("bots.20 a bot without a zone gets this Mac's when the store opens", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		s := open(t, home)
		if _, err := s.db.ExecContext(t.Context(), "UPDATE bots SET timezone = ''"); err != nil {
			t.Fatal(err)
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}

		bots, err := open(t, home).Bots(t.Context())
		if err != nil || len(bots) != 1 || bots[0].Timezone != localZone() {
			t.Fatalf("Bots = %+v, %v, want zone %q", bots, err, localZone())
		}
	})

	t.Run("bots.20 a claim carries the bot's zone as last saved", func(t *testing.T) {
		t.Parallel()
		s, bot := openBot(t)
		zone := "Pacific/Auckland"
		if _, err := s.UpdateBot(t.Context(), bot, BotPatch{Timezone: &zone}, time.Now(), keepSlot); err != nil {
			t.Fatal(err)
		}
		if err := s.AddMessage(t.Context(), bot, "m1", "hello"); err != nil {
			t.Fatal(err)
		}

		c, err := s.Claim(t.Context(), bot, KindChat)
		if err != nil || c.Timezone != zone {
			t.Fatalf("Claim zone = %q, %v, want %q", c.Timezone, err, zone)
		}
	})

	t.Run("timers.33 a new zone moves the unpaused routines, and the update returns the bot in it", func(t *testing.T) {
		t.Parallel()
		s, bot := openBot(t)
		ctx := t.Context()
		first := "Asia/Kolkata"
		if _, err := s.UpdateBot(ctx, bot, BotPatch{Timezone: &first}, time.Now(), keepSlot); err != nil {
			t.Fatal(err)
		}
		at := time.UnixMilli(1_800_000_000_000)
		moved := time.UnixMilli(1_800_003_600_000)
		daily, err := s.CreateRoutine(ctx, bot, NewRoutine{Name: "Daily", Schedule: "daily 09:00", Prompt: "Look.", Next: at})
		if err != nil {
			t.Fatal(err)
		}
		paused, err := s.CreateRoutine(ctx, bot, NewRoutine{Name: "Paused", Schedule: "daily 09:00", Prompt: "Look.", Paused: true})
		if err != nil {
			t.Fatal(err)
		}
		var zones []string
		reslot := func(_ Timer, zone string, _ time.Time) (time.Time, error) {
			zones = append(zones, zone)
			return moved, nil
		}

		same := first
		if _, err := s.UpdateBot(ctx, bot, BotPatch{Timezone: &same}, time.Now(), reslot); err != nil || len(zones) != 0 {
			t.Fatalf("UpdateBot to the same zone = %v, reslotted in %v, want none", err, zones)
		}

		second := "Pacific/Auckland"
		b, err := s.UpdateBot(ctx, bot, BotPatch{Timezone: &second}, time.Now(), reslot)
		if err != nil || b.ID != bot || b.Timezone != second {
			t.Fatalf("UpdateBot = %+v, %v, want bot %d in %s", b, err, bot, second)
		}
		if !slices.Equal(zones, []string{second}) {
			t.Errorf("routines moved into %v, want only the unpaused one into %s", zones, second)
		}
		for _, want := range []struct {
			id   int64
			next time.Time
		}{{daily.ID, moved}, {paused.ID, time.Time{}}} {
			if got, err := s.Timer(ctx, bot, want.id); err != nil || !got.Next.Equal(want.next) {
				t.Errorf("timer %d = %+v, %v, want next %v", want.id, got, err, want.next)
			}
		}
	})

	t.Run("timers.33 a routine that can't move leaves the zone as it was", func(t *testing.T) {
		t.Parallel()
		s, bot := openBot(t)
		ctx := t.Context()
		first := "Asia/Kolkata"
		if _, err := s.UpdateBot(ctx, bot, BotPatch{Timezone: &first}, time.Now(), keepSlot); err != nil {
			t.Fatal(err)
		}
		if _, err := s.CreateRoutine(ctx, bot, NewRoutine{Name: "Daily", Schedule: "daily 09:00", Prompt: "Look.", Next: time.UnixMilli(1_800_000_000_000)}); err != nil {
			t.Fatal(err)
		}
		stuck := errors.New("no slot")
		reslot := func(Timer, string, time.Time) (time.Time, error) { return time.Time{}, stuck }

		second := "Pacific/Auckland"
		if _, err := s.UpdateBot(ctx, bot, BotPatch{Timezone: &second}, time.Now(), reslot); !errors.Is(err, stuck) {
			t.Fatalf("UpdateBot error = %v, want %v", err, stuck)
		}
		if zone, err := s.Timezone(ctx, bot); err != nil || zone != first {
			t.Errorf("zone = %q, %v, want %q", zone, err, first)
		}
	})
}

func TestLocalZone_fromTZ(t *testing.T) {
	was := time.Local
	t.Cleanup(func() { time.Local = was })
	loc, err := time.LoadLocation("America/St_Johns")
	if err != nil {
		t.Fatal(err)
	}
	time.Local = loc
	if got := localZone(); got != "America/St_Johns" {
		t.Errorf("localZone = %q, want America/St_Johns", got)
	}
}

func TestLocalZone_fromTheMacsSetting(t *testing.T) {
	was := time.Local
	t.Cleanup(func() { time.Local = was })
	time.Local = time.FixedZone("Local", 0) // what time.Local says when TZ is unset
	cmd := exec.CommandContext(t.Context(), "date", "+%z")
	cmd.Env = []string{}
	want, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	loc, err := time.LoadLocation(localZone())
	if err != nil {
		t.Fatal(err)
	}
	if got := time.Now().In(loc).Format("-0700"); got != strings.TrimSpace(string(want)) {
		t.Errorf("localZone = %q, at offset %s, want the Mac's offset %s", localZone(), got, want)
	}
}

func TestClaim(t *testing.T) {
	t.Parallel()
	t.Run("chat.10 messages sent during a run wait, then go together in the next run", func(t *testing.T) {
		s, bot := openBot(t)
		ctx := t.Context()
		for _, m := range []struct{ id, text string }{{"m1", "hello"}, {"m2", "there"}} {
			if err := s.AddMessage(ctx, bot, m.id, m.text); err != nil {
				t.Fatal(err)
			}
		}

		c, err := s.Claim(ctx, bot, KindChat)
		if err != nil {
			t.Fatal(err)
		}
		var texts []string
		for _, e := range c.Events {
			texts = append(texts, e.Text)
		}
		if want := []string{"hello", "there"}; !slices.Equal(texts, want) {
			t.Errorf("claimed %v, want %v", texts, want)
		}
		if chat, err := s.Chat(ctx, bot, 10); err != nil || chat.OpenRun != c.RunID {
			t.Errorf("open run = %d, %v, want %d", chat.OpenRun, err, c.RunID)
		}

		meta := Meta{CostUSD: 0.5, Duration: 1500 * time.Millisecond, Turns: 2}
		if err := s.Commit(ctx, c.RunID, "hello\nthere", "hi", meta, Session{}); err != nil {
			t.Fatal(err)
		}
		var stored string
		err = s.db.QueryRowContext(ctx, "SELECT meta FROM outbox").Scan(&stored)
		if want := `{"usd":0.5,"ms":1500,"turns":2}`; err != nil || stored != want {
			t.Errorf("meta = %q, %v, want %q", stored, err, want)
		}
		if err := s.Commit(ctx, c.RunID, "hello\nthere", "hi again", meta, Session{}); !errors.Is(err, ErrRunEnded) {
			t.Errorf("second Commit error = %v, want ErrRunEnded", err)
		}
		if again, err := s.Claim(ctx, bot, KindChat); err != nil || again.RunID != 0 || len(again.Events) != 0 {
			t.Errorf("Claim with nothing pending = %+v, %v, want zero", again, err)
		}
	})
}

func TestFail(t *testing.T) {
	t.Parallel()
	t.Run("chat.25 a failed run's message reads failed with the error and is not retried", func(t *testing.T) {
		s, bot := openBot(t)
		ctx := t.Context()
		if err := s.AddMessage(ctx, bot, "m1", "hello"); err != nil {
			t.Fatal(err)
		}
		c, err := s.Claim(ctx, bot, KindChat)
		if err != nil {
			t.Fatal(err)
		}

		if err := s.Fail(ctx, c.RunID, "engine crashed"); err != nil {
			t.Fatal(err)
		}
		chat, err := s.Chat(ctx, bot, 10)
		if err != nil {
			t.Fatal(err)
		}
		if len(chat.Messages) != 1 || chat.Messages[0].Status != "failed" ||
			chat.Messages[0].Error != "engine crashed" || chat.OpenRun != 0 {
			t.Errorf("Chat = %+v, want one failed message with the error and no open run", chat)
		}
		if err := s.Fail(ctx, c.RunID, "again"); !errors.Is(err, ErrRunEnded) {
			t.Errorf("second Fail error = %v, want ErrRunEnded", err)
		}
		if again, err := s.Claim(ctx, bot, KindChat); err != nil || again.RunID != 0 {
			t.Errorf("Claim after Fail = %+v, %v, want no run", again, err)
		}
	})
}

func TestDefer(t *testing.T) {
	t.Parallel()
	s, bot := openBot(t)
	ctx := t.Context()
	for _, m := range []string{"m1", "m2"} {
		if err := s.AddMessage(ctx, bot, m, m); err != nil {
			t.Fatal(err)
		}
	}
	first, err := s.Claim(ctx, bot, KindChat)
	if err != nil || first.Waits != 0 {
		t.Fatalf("Claim = %+v, %v, want no waits yet", first, err)
	}
	until := time.Now().Add(time.Hour).Truncate(time.Millisecond)
	if err := s.Defer(ctx, first.RunID, Wait{Until: until, Reason: "rate_limit"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Defer(ctx, first.RunID, Wait{Until: until}); !errors.Is(err, ErrRunEnded) {
		t.Errorf("second Defer error = %v, want ErrRunEnded", err)
	}

	if c, err := s.Claim(ctx, bot, KindChat); err != nil || c.RunID != 0 || !c.Next.Equal(until) {
		t.Errorf("Claim while waiting = %+v, %v, want nothing and Next %s", c, err, until)
	}
	chat, err := s.Chat(ctx, bot, 10)
	if err != nil || chat.OpenRun != 0 || len(chat.Messages) != 2 ||
		chat.Messages[0].Status != "pending" || !chat.Messages[0].RetryAt.Equal(until) {
		t.Errorf("Chat = %+v, %v, want two pending messages, waiting until %s", chat, err, until)
	}

	if err := s.AddMessage(ctx, bot, "m3", "m3"); err != nil {
		t.Fatal(err)
	}
	for _, want := range []int{0, 1} {
		c, err := s.Claim(ctx, bot, KindChat)
		if err != nil || len(c.Events) != 1 || c.Events[0].Text != "m3" || c.Waits != want {
			t.Fatalf("Claim = %+v, %v, want m3 alone after %d waits", c, err, want)
		}
		past := Wait{Until: time.Now().Add(-time.Second), ServerError: true}
		if err := s.Defer(ctx, c.RunID, past); err != nil {
			t.Fatal(err)
		}
	}
}

func TestClaim_nextIsTheEarliestWait(t *testing.T) {
	t.Parallel()
	s, bot := openBot(t)
	ctx := t.Context()
	soon := time.Now().Add(time.Hour).Truncate(time.Millisecond)
	for _, m := range []struct {
		id string
		at time.Time
	}{{"m1", soon.Add(2 * time.Hour)}, {"m2", soon}, {"m3", soon.Add(time.Hour)}} {
		if err := s.AddMessage(ctx, bot, m.id, m.id); err != nil {
			t.Fatal(err)
		}
		if _, err := s.db.ExecContext(ctx, "UPDATE events SET not_before = ? WHERE source_id = ?", m.at.UnixMilli(), m.id); err != nil {
			t.Fatal(err)
		}
	}
	if c, err := s.Claim(ctx, bot, KindChat); err != nil || c.RunID != 0 || !c.Next.Equal(soon) {
		t.Errorf("Claim = %+v, %v, want nothing and Next %s", c, err, soon)
	}
}

func TestServerErrorWaits(t *testing.T) {
	// claimCut starts a run over the bot's message and ends it as a crash does.
	claimCut := func(t *testing.T, s *Store, bot int64) Claim {
		t.Helper()
		c, err := s.Claim(t.Context(), bot, KindChat)
		if err != nil || c.RunID == 0 {
			t.Fatalf("Claim = %+v, %v, want a run", c, err)
		}
		if err := recoverRuns(t.Context(), s.db); err != nil {
			t.Fatal(err)
		}
		return c
	}

	t.Run("chat.27 server-error waits don't use up the tries a crash leaves", func(t *testing.T) {
		t.Parallel()
		s, bot := openBot(t)
		if err := s.AddMessage(t.Context(), bot, "m1", "hello"); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			c, err := s.Claim(t.Context(), bot, KindChat)
			if err != nil || c.RunID == 0 {
				t.Fatalf("Claim = %+v, %v, want a run", c, err)
			}
			past := Wait{Until: time.Now().Add(-time.Second), ServerError: true}
			if err := s.Defer(t.Context(), c.RunID, past); err != nil {
				t.Fatal(err)
			}
		}

		claimCut(t, s, bot)
		claimCut(t, s, bot)
		if c, err := s.Claim(t.Context(), bot, KindChat); err != nil || c.RunID == 0 || c.Waits != 2 {
			t.Errorf("Claim after two waits and two crashes = %+v, %v, want a run with 2 waits", c, err)
		}
	})

	t.Run("chat.27 crashes don't use up the server-error waits", func(t *testing.T) {
		t.Parallel()
		s, bot := openBot(t)
		if err := s.AddMessage(t.Context(), bot, "m1", "hello"); err != nil {
			t.Fatal(err)
		}
		claimCut(t, s, bot)
		claimCut(t, s, bot)
		if c, err := s.Claim(t.Context(), bot, KindChat); err != nil || c.RunID == 0 || c.Waits != 0 {
			t.Errorf("Claim after two crashes = %+v, %v, want a run with no waits", c, err)
		}
	})
}

func TestRecoverRuns(t *testing.T) {
	t.Parallel()
	t.Run("chat.21 a message cut off by a crash for the third time fails", func(t *testing.T) {
		s, bot := openBot(t)
		ctx := t.Context()
		cut := func() {
			t.Helper()
			if _, err := s.Claim(ctx, bot, KindChat); err != nil {
				t.Fatal(err)
			}
			if err := recoverRuns(ctx, s.db); err != nil {
				t.Fatal(err)
			}
		}
		if err := s.AddMessage(ctx, bot, "m1", "first"); err != nil {
			t.Fatal(err)
		}
		cut()
		cut()
		if err := s.AddMessage(ctx, bot, "m2", "second"); err != nil {
			t.Fatal(err)
		}
		cut()

		got, err := s.Chat(ctx, bot, 10)
		if err != nil {
			t.Fatal(err)
		}
		type line struct{ ID, Status, Error string }
		var lines []line
		for _, m := range got.Messages {
			lines = append(lines, line{m.ID, m.Status, m.Error})
		}
		want := []line{{"m1", "failed", "interrupted"}, {"m2", "pending", ""}}
		if !slices.Equal(lines, want) || got.OpenRun != 0 {
			t.Errorf("Chat = %v open %d, want %v and no open run", lines, got.OpenRun, want)
		}

		if err := recoverRuns(ctx, s.db); err != nil {
			t.Fatal(err)
		}
		if again, err := s.Chat(ctx, bot, 10); err != nil || !reflect.DeepEqual(again, got) {
			t.Errorf("Chat after a second recover = %+v, %v, want %+v", again, err, got)
		}
	})
}

func TestAddMessage_sameID(t *testing.T) {
	t.Parallel()
	t.Run("chat.6 the same message id twice is one message", func(t *testing.T) {
		s, bot := openBot(t)
		ctx := t.Context()
		for _, text := range []string{"hello", "hello again"} {
			if err := s.AddMessage(ctx, bot, "m1", text); err != nil {
				t.Fatal(err)
			}
		}

		chat, err := s.Chat(ctx, bot, 10)
		if err != nil || len(chat.Messages) != 1 || chat.Messages[0].Text != "hello" {
			t.Errorf("Chat = %+v, %v, want one message \"hello\"", chat, err)
		}
	})
}

func TestChat_orderMidRun(t *testing.T) {
	t.Parallel()
	s, bot := openBot(t)
	ctx := t.Context()
	if err := s.AddMessage(ctx, bot, "m1", "first"); err != nil {
		t.Fatal(err)
	}
	c, err := s.Claim(ctx, bot, KindChat)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AddMessage(ctx, bot, "m2", "second"); err != nil {
		t.Fatal(err)
	}
	if err := s.Commit(ctx, c.RunID, "first", "reply to first", Meta{}, Session{}); err != nil {
		t.Fatal(err)
	}

	chat, err := s.Chat(ctx, bot, 10)
	if err != nil {
		t.Fatal(err)
	}
	type line struct {
		ID, Status string
		FromBot    bool
	}
	var lines []line
	for _, m := range chat.Messages {
		lines = append(lines, line{m.ID, m.Status, m.FromBot})
	}
	want := []line{{"m1", "done", false}, {"r1", "", true}, {"m2", "pending", false}}
	if !slices.Equal(lines, want) {
		t.Errorf("Chat = %v, want %v", lines, want)
	}
}

func TestChat_greeting(t *testing.T) {
	t.Run("setup.41 a new bot's chat shows its greeting, which no event gave a place", func(t *testing.T) {
		t.Parallel()
		s, _ := openBot(t)
		ctx := t.Context()
		b, err := s.CreateBot(ctx, NewBot{Name: "A", Model: "sonnet", Effort: "medium"}, "Hi, I'm A.")
		if err != nil {
			t.Fatal(err)
		}

		chat, err := s.Chat(ctx, b.ID, 10)
		if err != nil || len(chat.Messages) != 1 || chat.Messages[0].Text != "Hi, I'm A." {
			t.Errorf("Chat = %+v, %v, want the greeting alone", chat, err)
		}
	})
}

func TestChat_carriesTimersJobsAndZone(t *testing.T) {
	t.Parallel()
	s, bot := openBot(t)
	ctx := t.Context()
	zone := "Asia/Kolkata"
	if _, err := s.UpdateBot(ctx, bot, BotPatch{Timezone: &zone}, time.Now(), keepSlot); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateRoutine(ctx, bot, NewRoutine{Name: "Poll", Schedule: "every 30m", Prompt: "Poll.", Next: time.Now()}); err != nil {
		t.Fatal(err)
	}
	job := NewJob{ID: "j1", Key: "k", Bot: bot, Kind: "code", Brief: "{}", Repo: "/work/a", RepoName: "a"}
	if err := s.AddJob(ctx, job); err != nil {
		t.Fatal(err)
	}

	chat, err := s.Chat(ctx, bot, 10)
	if err != nil {
		t.Fatal(err)
	}
	var timers, jobs []string
	for _, tm := range chat.Timers {
		timers = append(timers, tm.Name)
	}
	for _, j := range chat.Jobs {
		jobs = append(jobs, j.ID)
	}
	if !slices.Equal(timers, []string{"Poll"}) || !slices.Equal(jobs, []string{"j1"}) || chat.Timezone != zone {
		t.Errorf("Chat has timers %v, jobs %v, zone %q, want [Poll], [j1], %q", timers, jobs, chat.Timezone, zone)
	}
}

func TestBefore_reorderedAndBriefRows(t *testing.T) {
	t.Parallel()
	s, bot := openBot(t)
	ctx := t.Context()
	if err := s.AddMessage(ctx, bot, "m1", "first"); err != nil {
		t.Fatal(err)
	}
	c, err := s.Claim(ctx, bot, KindChat)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AddMessage(ctx, bot, "m2", "second"); err != nil {
		t.Fatal(err)
	}
	if err := s.Commit(ctx, c.RunID, "first", "reply to first", Meta{}, Session{}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for _, name := range []string{"First", "Second"} {
		if _, err := s.CreateRoutine(ctx, bot, NewRoutine{
			Name: name, Schedule: "every 30m", Prompt: "Poll.", Next: now.Add(-time.Minute)}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.FireDue(ctx, bot, now, every30); err != nil {
		t.Fatal(err)
	}
	for i := range 2 { // no event between the two commits: both briefs take one fractional seq
		tc, err := s.Claim(ctx, bot, KindTimer)
		if err != nil || tc.Timer == nil {
			t.Fatalf("Claim = %+v, %v", tc, err)
		}
		if err := s.CommitTimer(ctx, tc.RunID, "", &Said{Reply: fmt.Sprintf("Brief %d.", i)}, Wrote{}, Meta{}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.AddMessage(ctx, bot, "m3", "third"); err != nil {
		t.Fatal(err)
	}

	want := []string{"first", "reply to first", "second", "Brief 0.", "Brief 1.", "third"}
	for _, limit := range []int{1, 2, 4} {
		chat, err := s.Chat(ctx, bot, limit)
		if err != nil {
			t.Fatal(err)
		}
		all := chat.Messages
		for range len(want) {
			older, err := s.Before(ctx, bot, all[0].ID, limit)
			if err != nil {
				t.Fatal(err)
			}
			if len(older.Messages) == 0 {
				break
			}
			all = append(older.Messages, all...)
		}
		var got []string
		for _, m := range all {
			got = append(got, m.Text)
		}
		if !slices.Equal(got, want) {
			t.Errorf("paging back %d at a time gave %q, want %q", limit, got, want)
		}
	}
}

func TestChat_briefAfterBotDelete(t *testing.T) {
	t.Parallel()
	t.Run("home.30 a bot's message sent after a brief stays after it when a bot with newer messages is deleted", func(t *testing.T) {
		s, bot := openBot(t)
		ctx := t.Context()
		other, err := s.CreateBot(ctx, NewBot{Name: "A", Model: "sonnet", Effort: "medium"}, "")
		if err != nil {
			t.Fatal(err)
		}
		now := time.Now()
		if _, err := s.CreateRoutine(ctx, bot, NewRoutine{
			Name: "Poll", Schedule: "every 30m", Prompt: "Poll.", Next: now.Add(-time.Minute)}); err != nil {
			t.Fatal(err)
		}
		if _, err := s.FireDue(ctx, bot, now, every30); err != nil {
			t.Fatal(err)
		}
		c, err := s.Claim(ctx, bot, KindTimer)
		if err != nil || c.Timer == nil {
			t.Fatalf("Claim = %+v, %v", c, err)
		}
		if err := s.AddMessage(ctx, other.ID, "o1", "to the other bot"); err != nil {
			t.Fatal(err)
		}
		if err := s.CommitTimer(ctx, c.RunID, "", &Said{Reply: "Brief."}, Wrote{}, Meta{}); err != nil {
			t.Fatal(err)
		}
		if err := s.DeleteBot(ctx, other.ID); err != nil {
			t.Fatal(err)
		}
		if err := s.AddMessage(ctx, bot, "m1", "after the brief"); err != nil {
			t.Fatal(err)
		}

		chat, err := s.Chat(ctx, bot, 10)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, m := range chat.Messages {
			got = append(got, m.Text)
		}
		if want := []string{"Brief.", "after the brief"}; !slices.Equal(got, want) {
			t.Errorf("the chat has %q, want %q", got, want)
		}
		bots, err := s.Bots(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if bots[0].Preview != "after the brief" {
			t.Errorf("preview %q, want %q", bots[0].Preview, "after the brief")
		}
	})
}

func TestBots_previewSameMillisecond(t *testing.T) {
	t.Parallel()
	s, _ := openBot(t)
	ctx := t.Context()
	b, err := s.CreateBot(ctx, NewBot{Name: "A", Model: "sonnet", Effort: "medium"}, "Hi, I'm A.")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AddMessage(ctx, b.ID, "m1", "hello"); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"events", "outbox"} {
		if _, err := s.db.ExecContext(ctx, "UPDATE "+table+" SET created_at = 1000"); err != nil {
			t.Fatal(err)
		}
	}

	bots, err := s.Bots(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, got := range bots {
		if got.ID == b.ID && got.Preview != "hello" {
			t.Errorf("Preview = %q, want %q", got.Preview, "hello")
		}
	}
}

func TestChat_notices(t *testing.T) {
	t.Parallel()
	s, bot := openBot(t)
	ctx := t.Context()
	if err := s.AddMessage(ctx, bot, "m1", "first"); err != nil {
		t.Fatal(err)
	}
	cut, err := s.Claim(ctx, bot, KindChat)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AddNotice(ctx, cut.RunID, "remember", "people.md"); err != nil {
		t.Fatal(err)
	}
	if err := s.Defer(ctx, cut.RunID, Wait{Until: time.Now().Add(-time.Second)}); err != nil {
		t.Fatal(err)
	}
	c, err := s.Claim(ctx, bot, KindChat)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond) // m2 is after the run started
	if err := s.AddMessage(ctx, bot, "m2", "second"); err != nil {
		t.Fatal(err)
	}
	if err := s.AddNotice(ctx, c.RunID, "save_progress", "progress/p1.md"); err != nil {
		t.Fatal(err)
	}
	if err := s.Commit(ctx, c.RunID, "first", "reply to first", Meta{}, Session{}); err != nil {
		t.Fatal(err)
	}

	chat, err := s.Chat(ctx, bot, 10)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, n := range chat.Notices {
		got = append(got, n.After+" "+n.File)
	}
	if want := []string{"m1 people.md", "m1 progress/p1.md"}; !slices.Equal(got, want) {
		t.Errorf("notices = %q, want %q", got, want)
	}
}

func TestChat_noticesBehindNewerMessage(t *testing.T) {
	t.Run("memory.14 a notice shows after the message its run answered, also behind a newer one", func(t *testing.T) {
		t.Parallel()
		s, bot := openBot(t)
		ctx := t.Context()
		if err := s.AddMessage(ctx, bot, "m1", "first"); err != nil {
			t.Fatal(err)
		}
		waiting, err := s.Claim(ctx, bot, KindChat)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.AddNotice(ctx, waiting.RunID, "remember", "people.md"); err != nil {
			t.Fatal(err)
		}
		wait := Wait{Until: time.Now().Add(time.Hour), ServerError: true}
		if err := s.Defer(ctx, waiting.RunID, wait); err != nil {
			t.Fatal(err)
		}

		// m2 runs alone while m1 waits; then m1's wait is over and it runs behind m2.
		if err := s.AddMessage(ctx, bot, "m2", "second"); err != nil {
			t.Fatal(err)
		}
		newer, err := s.Claim(ctx, bot, KindChat)
		if err != nil || len(newer.Events) != 1 || newer.Events[0].Text != "second" {
			t.Fatalf("Claim = %+v, %v, want m2 alone", newer, err)
		}
		if err := s.AddNotice(ctx, newer.RunID, "remember", "loops.md"); err != nil {
			t.Fatal(err)
		}
		if err := s.Commit(ctx, newer.RunID, "second", "reply to second", Meta{}, Session{}); err != nil {
			t.Fatal(err)
		}
		if _, err := s.db.ExecContext(ctx, "UPDATE events SET not_before = NULL"); err != nil {
			t.Fatal(err)
		}
		late, err := s.Claim(ctx, bot, KindChat)
		if err != nil || len(late.Events) != 1 || late.Events[0].Text != "first" {
			t.Fatalf("Claim = %+v, %v, want m1 alone", late, err)
		}
		if err := s.AddNotice(ctx, late.RunID, "save_progress", "progress/p1.md"); err != nil {
			t.Fatal(err)
		}
		if err := s.Commit(ctx, late.RunID, "first", "reply to first", Meta{}, Session{}); err != nil {
			t.Fatal(err)
		}

		chat, err := s.Chat(ctx, bot, 10)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, n := range chat.Notices {
			got = append(got, n.After+" "+n.File)
		}
		if want := []string{"m1 people.md", "m2 loops.md", "m1 progress/p1.md"}; !slices.Equal(got, want) {
			t.Errorf("notices = %q, want %q", got, want)
		}
	})
}

func TestOpen_relativeHome(t *testing.T) {
	t.Chdir(t.TempDir())
	s, err := Open(t.Context(), filepath.Join(".dev", "home"))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestCommit_together(t *testing.T) {
	t.Run("chat.11 a reply that can't be stored leaves its run open and its message running", func(t *testing.T) {
		t.Parallel()
		s, bot := openBot(t)
		if err := s.AddMessage(t.Context(), bot, "m1", "hi"); err != nil {
			t.Fatal(err)
		}
		c, err := s.Claim(t.Context(), bot, KindChat)
		if err != nil {
			t.Fatal(err)
		}
		// The outbox row fails after the run's end was written in the same transaction.
		if _, err := s.db.ExecContext(t.Context(), `CREATE TRIGGER no_outbox BEFORE INSERT ON outbox
			BEGIN SELECT RAISE(ABORT, 'disk full'); END`); err != nil {
			t.Fatal(err)
		}

		if err := s.Commit(t.Context(), c.RunID, "hi", "Hello.", Meta{}, Session{}); err == nil {
			t.Fatal("Commit stored a reply the outbox refused")
		}
		chat, err := s.Chat(t.Context(), bot, 40)
		if err != nil {
			t.Fatal(err)
		}
		if chat.OpenRun != c.RunID || len(chat.Messages) != 1 || chat.Messages[0].Status != "running" {
			t.Fatalf("open run %d, messages %+v", chat.OpenRun, chat.Messages)
		}
	})
}

func TestBots_needsYou(t *testing.T) {
	t.Parallel()
	s, bot := openBot(t)
	needs := func(want bool, when string) {
		t.Helper()
		bots, err := s.Bots(t.Context())
		if err != nil || len(bots) != 1 {
			t.Fatalf("Bots = %+v, %v", bots, err)
		}
		if bots[0].NeedsYou != want {
			t.Errorf("NeedsYou is %v %s, want %v", bots[0].NeedsYou, when, want)
		}
	}
	commit := func(run int64) {
		t.Helper()
		if err := s.Commit(t.Context(), run, "", "Here.", Meta{}, Session{}); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("bots.36 a bot needs its owner while a card is pending, and until the owner's next message after a setup question or a job's question", func(t *testing.T) {
		needs(false, "with nothing asked")

		run := claimed(t, s, bot, "m1", "tell eng")
		card := proposed(t, s, run.RunID, "A")
		commit(run.RunID)
		needs(true, "with a pending card")
		if err := s.AddMessage(t.Context(), bot, "m2", "not yet"); err != nil {
			t.Fatal(err)
		}
		needs(true, "with a card still pending after a message")
		if _, _, err := s.MoveCard(t.Context(), bot, card.ID, "pending", "discarded", "", "", told); err != nil {
			t.Fatal(err)
		}
		needs(false, "once the card is answered")

		run, err := s.Claim(t.Context(), bot, KindChat)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.AddQuestion(t.Context(), run.RunID, Question{Question: "Which channel?", Options: []string{"eng"}, N: 1, Total: 2}); err != nil {
			t.Fatal(err)
		}
		needs(false, "while the run that asks still works")
		commit(run.RunID)
		needs(true, "with an open setup question")
		run = claimed(t, s, bot, "m3", "eng")
		needs(false, "once the question is answered")
		commit(run.RunID)

		job := NewJob{ID: "j1", Key: "k", Bot: bot, Kind: "code", Brief: "{}", Repo: "/work/a", RepoName: "a"}
		if err := s.AddJob(t.Context(), job); err != nil {
			t.Fatal(err)
		}
		if err := s.RunJob(t.Context(), "j1"); err != nil {
			t.Fatal(err)
		}
		needs(false, "while a job works")
		if applied, err := s.EndJob(t.Context(), "j1", JobEnd{State: JobNeedsInput, Report: "which?"}, "waiting"); err != nil || !applied {
			t.Fatalf("EndJob = %v, %v", applied, err)
		}
		needs(true, "with a job waiting for an answer")
		if err := s.AddMessage(t.Context(), bot, "m4", "the first"); err != nil {
			t.Fatal(err)
		}
		needs(false, "once the owner answers")
	})
}
