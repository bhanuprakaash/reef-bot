package memory_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"reefbot/protocol"
)

func put(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func text(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func same(t *testing.T, what, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("%s:\n%q\nwant:\n%q", what, got, want)
	}
}

// _now is 2 December in Asia/Kolkata: its last 30 days start on 2 November, and 15 days back is
// 17 November.
var _now = time.Date(2026, 12, 2, 6, 0, 0, 0, time.UTC)

const _zone = "Asia/Kolkata"

func TestTidyCode(t *testing.T) {
	t.Parallel()

	t.Run("memory.16 the code pass drops exact repeats, marks a loop dated 15 days ago once and deletes no loop", func(t *testing.T) {
		t.Parallel()
		m, home := newMemory(t)
		put(t, filepath.Join(home, "memory", "people.md"),
			"# People: who's who and how to reach them\n- 2026-11-01: Ravi Kumar: payments.\n"+
				"- 2026-11-01: Ravi Kumar: payments.\n\n- Priya Shah: infra lead.\n")
		put(t, filepath.Join(home, "memory", "me.md"),
			"# Me: who the owner is and how they like things\n- Sam likes IST.\n- Sam likes IST.\n")
		put(t, filepath.Join(home, "bots", "7", "memory", "loops.md"),
			"# Loops: open promises and people waiting\n"+
				"- 2026-11-17: Marta is waiting on Sam's sign-off.\n"+
				"- 2026-11-18: Ines is waiting on the forecast.\n"+
				"- 2026-11-18: Ines is waiting on the forecast.\n"+
				"- 2026-11-10: Omar is waiting on a review. [stale: open since 2026-11-10]\n"+
				"- 2026-11-01: Kim is waiting on the budget.\n")

		for range 2 {
			if err := m.TidyCode(7, _now, _zone, nil); err != nil {
				t.Fatal(err)
			}
		}

		same(t, "people.md", text(t, filepath.Join(home, "memory", "people.md")),
			"# People: who's who and how to reach them\n- 2026-11-01: Ravi Kumar: payments.\n\n"+
				"- Priya Shah: infra lead.\n")
		same(t, "loops.md", text(t, filepath.Join(home, "bots", "7", "memory", "loops.md")),
			"# Loops: open promises and people waiting\n"+
				"- 2026-11-17: Marta is waiting on Sam's sign-off. [stale: open since 2026-11-17]\n"+
				"- 2026-11-18: Ines is waiting on the forecast.\n"+
				"- 2026-11-10: Omar is waiting on a review. [stale: open since 2026-11-10]\n"+
				"- 2026-11-01: Kim is waiting on the budget. [stale: open since 2026-11-01]\n")
		same(t, "me.md", text(t, filepath.Join(home, "memory", "me.md")),
			"# Me: who the owner is and how they like things\n- Sam likes IST.\n- Sam likes IST.\n")
	})

	t.Run("memory.16 one pass fixes people.md and loops.md and rolls done.md", func(t *testing.T) {
		t.Parallel()
		m, home := newMemory(t)
		put(t, filepath.Join(home, "memory", "people.md"),
			"# People: who's who and how to reach them\n- Priya Shah: infra lead.\n- Priya Shah: infra lead.\n")
		put(t, filepath.Join(home, "bots", "7", "memory", "loops.md"),
			"# Loops: open promises and people waiting\n- 2026-11-01: Kim is waiting on the budget.\n")
		put(t, filepath.Join(home, "bots", "7", "memory", "done.md"),
			"# Done: closed loops and how they closed\n- 2026-09-14: Sent Aiko the retry budget.\n")

		if err := m.TidyCode(7, _now, _zone, nil); err != nil {
			t.Fatal(err)
		}

		same(t, "people.md", text(t, filepath.Join(home, "memory", "people.md")),
			"# People: who's who and how to reach them\n- Priya Shah: infra lead.\n")
		same(t, "loops.md", text(t, filepath.Join(home, "bots", "7", "memory", "loops.md")),
			"# Loops: open promises and people waiting\n- 2026-11-01: Kim is waiting on the budget. [stale: open since 2026-11-01]\n")
		same(t, "done.md", text(t, filepath.Join(home, "bots", "7", "memory", "done.md")),
			"# Done: closed loops and how they closed\n")
		same(t, "done/2026-09.md", text(t, filepath.Join(home, "bots", "7", "memory", "done", "2026-09.md")),
			"# Done in 2026-09: closed loops archived from done.md\n- 2026-09-14: Sent Aiko the retry budget.\n")
	})

	t.Run("memory.17 done.md keeps 30 days in the bot's zone, older dated lines move to done/YYYY-MM.md, and read_memory reads it", func(t *testing.T) {
		t.Parallel()
		m, home := newMemory(t)
		const head = "# Done: closed loops and how they closed\n"
		put(t, filepath.Join(home, "bots", "7", "memory", "done.md"), head+
			"- 2026-09-14: Sent Aiko the retry budget.\n"+
			"- 2026-10-01: Closed the schema review with Bruno.\n"+
			"- 2026-10-31: Chen got the on-call swap.\n"+
			"- 2026-11-01: Dara's flaky test fixed.\n"+
			"a line with no date\n"+
			"- 2026-11-02: Elif got the dashboard access.\n"+
			"- 2026-12-01: Femi signed the vendor contract.\n")
		put(t, filepath.Join(home, "bots", "7", "memory", "done", "2026-10.md"),
			"# Done in 2026-10: closed loops archived from done.md\n- 2026-10-01: an earlier roll.\n")
		own := func(name string) string { return text(t, filepath.Join(home, "bots", "7", "memory", name)) }

		for range 2 { // the second roll the same day moves nothing
			if err := m.TidyCode(7, _now, _zone, nil); err != nil {
				t.Fatal(err)
			}
		}

		same(t, "done.md", own("done.md"), head+"a line with no date\n"+
			"- 2026-11-02: Elif got the dashboard access.\n- 2026-12-01: Femi signed the vendor contract.\n")
		same(t, "done/2026-09.md", own("done/2026-09.md"),
			"# Done in 2026-09: closed loops archived from done.md\n- 2026-09-14: Sent Aiko the retry budget.\n")
		same(t, "done/2026-10.md", own("done/2026-10.md"),
			"# Done in 2026-10: closed loops archived from done.md\n- 2026-10-01: an earlier roll.\n"+
				"- 2026-10-01: Closed the schema review with Bruno.\n- 2026-10-31: Chen got the on-call swap.\n")
		same(t, "done/2026-11.md", own("done/2026-11.md"),
			"# Done in 2026-11: closed loops archived from done.md\n- 2026-11-01: Dara's flaky test fixed.\n")

		got := call(m, 7, "memory", "read_memory", `{"file":"done/2026-10.md"}`)
		if !strings.Contains(got, "- 2026-10-31: Chen got the on-call swap.\n") {
			t.Errorf("read_memory done/2026-10.md = %q", got)
		}
		put(t, filepath.Join(home, "secret.md"), "outside\n")
		for _, file := range []string{"../secret.md", "done/../../secret.md", "done/../../secret"} {
			if got := call(m, 7, "memory", "read_memory", `{"file":"`+file+`"}`); strings.Contains(got, "outside") {
				t.Errorf("read_memory %s read outside memory: %q", file, got)
			}
		}
		snap, err := m.Snapshot(7)
		if err != nil {
			t.Fatal(err)
		}
		if want := "- done/2026-10.md: Done in 2026-10: closed loops archived from done.md\n"; !strings.Contains(snap.Known, want) {
			t.Errorf("<known> lacks the archive's line %q:\n%s", want, snap.Known)
		}
	})
}

func TestTidyClaim(t *testing.T) {
	t.Parallel()

	t.Run("memory.21 a shared file one bot's tidy took is skipped by another's until it changes; two tidies at once don't both take it", func(t *testing.T) {
		t.Parallel()
		m, home := newMemory(t)
		for _, bot := range []int64{1, 2} {
			if _, err := m.Snapshot(bot); err != nil {
				t.Fatal(err)
			}
		}
		claims := make([][]string, 2)
		lefts := make([]map[string]string, 2)
		var wg sync.WaitGroup
		for i := range claims {
			wg.Go(func() {
				var err error
				if claims[i], lefts[i], err = m.TidyClaim(int64(i + 1)); err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()

		shared := 0
		for _, files := range claims {
			if slices.Contains(files, "people.md") {
				shared++
			}
			if !slices.Contains(files, "loops.md") || !slices.Contains(files, "done.md") {
				t.Errorf("a bot's tidy took %v, want its own loops.md and done.md", files)
			}
		}
		if shared != 1 {
			t.Errorf("%d tidies took people.md, want 1: %v", shared, claims)
		}

		if err := m.TidySave(1, lefts[0]); err != nil {
			t.Fatal(err)
		}
		later, _, err := m.TidyClaim(2)
		if err != nil || !slices.Equal(later, []string{"loops.md", "done.md"}) {
			t.Errorf("a later tidy took %v, %v, want its own files only", later, err)
		}
		put(t, filepath.Join(home, "memory", "people.md"), "# People: who's who\n- Nadia: data.\n")
		later, _, err = m.TidyClaim(2)
		if err != nil || !slices.Equal(later, []string{"people.md", "loops.md", "done.md"}) {
			t.Errorf("after people.md changed a tidy took %v, %v, want it too", later, err)
		}
	})

	t.Run("memory.21 a shared file this tidy's own writes changed stays taken, also when the tidy fails", func(t *testing.T) {
		t.Parallel()
		m, home := newMemory(t)
		for _, bot := range []int64{1, 2} {
			if _, err := m.Snapshot(bot); err != nil {
				t.Fatal(err)
			}
		}
		people := filepath.Join(home, "memory", "people.md")
		put(t, people, "# People: who's who\n- Nadia: data.\n- Nadia: data.\n- Priya: infra.\n")
		files, left, err := m.TidyClaim(1)
		if err != nil || !slices.Contains(files, "people.md") {
			t.Fatalf("bot 1 took %v, %v, want people.md", files, err)
		}
		if err := m.TidyCode(1, _now, _zone, left); err != nil {
			t.Fatal(err)
		}
		same(t, "people.md after the code pass", text(t, people), "# People: who's who\n- Nadia: data.\n- Priya: infra.\n")
		later, _, err := m.TidyClaim(2)
		if err != nil || slices.Contains(later, "people.md") {
			t.Errorf("after bot 1's code pass bot 2 took %v, %v, want no people.md", later, err)
		}

		edit := protocol.CallToolParams{Server: "memory", Tool: "edit_memory",
			Input: json.RawMessage(`{"file":"people.md","old":"Priya: infra.","new":"Priya Shah: infra lead."}`)}
		if res, saved := m.TidyCall(1, "UTC", edit, left); saved != "people.md" || res.IsError {
			t.Fatalf("edit: %+v, saved %q", res, saved)
		}
		later, _, err = m.TidyClaim(2)
		if err != nil || slices.Contains(later, "people.md") {
			t.Errorf("after bot 1's model pass bot 2 took %v, %v, want no people.md", later, err)
		}

		put(t, people, "# People: who's who\n- Nadia: data.\n")
		later, _, err = m.TidyClaim(2)
		if err != nil || !slices.Contains(later, "people.md") {
			t.Errorf("after someone else wrote people.md bot 2 took %v, %v, want it", later, err)
		}
	})

	t.Run("memory.19 a write by someone else during a tidy is taken by the next tidy", func(t *testing.T) {
		t.Parallel()
		m, _ := newMemory(t)
		for _, bot := range []int64{1, 2} {
			if _, err := m.Snapshot(bot); err != nil {
				t.Fatal(err)
			}
		}
		_, left, err := m.TidyClaim(1)
		if err != nil {
			t.Fatal(err)
		}
		call(m, 1, "memory", "remember", `{"file":"loops.md","line":"Send Ravi the deck."}`)
		call(m, 2, "memory", "remember", `{"file":"people.md","line":"Dan: new hire."}`)
		if err := m.TidySave(1, left); err != nil {
			t.Fatal(err)
		}
		later, _, err := m.TidyClaim(1)
		if err != nil || !slices.Equal(later, []string{"people.md", "loops.md"}) {
			t.Errorf("the next tidy took %v, %v, want people.md and loops.md", later, err)
		}
	})

	t.Run("the saved marks show in no listing", func(t *testing.T) {
		t.Parallel()
		m, _ := newMemory(t)
		_, left, err := m.TidyClaim(7)
		if err != nil {
			t.Fatal(err)
		}
		if err := m.TidySave(7, left); err != nil {
			t.Fatal(err)
		}
		snap, err := m.Snapshot(7)
		if err != nil {
			t.Fatal(err)
		}
		files, err := m.Files(7)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(snap.Known, "tidy") || len(files) != 2 || len(snap.Hashes) != 4 {
			t.Errorf("<known> %q, files %v, hashes %v: want only the four memory files", snap.Known, files, snap.Hashes)
		}
	})
}

func TestClearDeleted(t *testing.T) {
	t.Parallel()

	t.Run("memory.24 the nightly pass removes folders in deleted/ more than 30 days old by the time in their names, and leaves the rest", func(t *testing.T) {
		t.Parallel()
		m, home := newMemory(t)
		now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
		dir := func(name string) string { return filepath.Join(home, "deleted", name) }
		gone := []string{
			"3-20261101T100000Z", "3-20261101T100000Z-skills", "3-20261101T100000Z-skills-2",
			"3-20261101T100000Z-artifacts", "3-20261101T100000Z-artifacts-2",
			"4-20261101T100000Z-2", "8-20261105T115959Z",
		}
		stays := []string{
			"5-20261110T100000Z", "5-20261110T100000Z-skills", "5-20261110T100000Z-artifacts", "6-20261105T120000Z",
			"9-20261201T100000Z",
			"notes", "7-20269999T000000Z", "9-20250101T000000Z.bak",
		}
		for _, name := range append(slices.Clone(gone), stays...) {
			put(t, filepath.Join(dir(name), "loops.md"), "x\n")
		}
		// A folder's own time is no guide: a name that says 4 days stays though its time says 2020,
		// and a name that says 34 days goes though its time is now.
		old := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
		if err := os.Chtimes(dir("9-20261201T100000Z"), old, old); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(dir("3-20261101T100000Z"), now, now); err != nil {
			t.Fatal(err)
		}
		put(t, filepath.Join(home, "deleted", "2-20250101T000000Z"), "a file, not a folder\n")
		put(t, filepath.Join(home, "memory", "me.md"), "# Me\n")
		put(t, filepath.Join(home, "bots", "1", "memory", "loops.md"), "# Loops\n")

		if err := m.ClearDeleted(now); err != nil {
			t.Fatal(err)
		}

		exists := func(path string) bool { _, err := os.Lstat(path); return err == nil }
		for _, name := range gone {
			if exists(dir(name)) {
				t.Errorf("%s is still there", name)
			}
		}
		for _, name := range append(slices.Clone(stays), "2-20250101T000000Z") {
			if !exists(dir(name)) {
				t.Errorf("%s was removed", name)
			}
		}
		for _, path := range []string{filepath.Join(home, "memory", "me.md"),
			filepath.Join(home, "bots", "1", "memory", "loops.md")} {
			if !exists(path) {
				t.Errorf("%s was removed", path)
			}
		}
	})
}
