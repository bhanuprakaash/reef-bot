package e2e

import (
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"reefbot/api"
	"reefbot/claude"
	"reefbot/internal/fakeapi"
	"reefbot/internal/fakeslack"
)

const (
	_signedIn  = `{"loggedIn":true,"authMethod":"api_key"}`
	_signedOut = `{"loggedIn":false,"authMethod":"none"}`
	_tooOld    = "2.1.300"
)

// fakeClaude is a `claude` that says its version and sign-in as its files hold, and hands every
// other call to the real one, noting it in its ran file. path is a PATH that finds it and not the
// real one.
type fakeClaude struct {
	dir  string
	path string
}

func newFakeClaude(t *testing.T, version, auth string) *fakeClaude {
	t.Helper()
	return newFakeClaudeIn(t, t.TempDir(), version, auth)
}

func newFakeClaudeIn(t *testing.T, dir, version, auth string) *fakeClaude {
	t.Helper()
	claudePath, err := exec.LookPath("claude")
	if err != nil {
		t.Fatal("claude is not on PATH")
	}
	f := &fakeClaude{dir: dir}
	f.path = "PATH=" + f.dir + ":/usr/bin:/bin"
	writeFile(t, filepath.Join(f.dir, "claude"), `#!/bin/sh
here=$(dirname "$0")
case "$1" in
--version) echo version >> "$here/looks"; [ -e "$here/broken" ] && { echo "disk on fire" >&2; exit 1; }; echo "$(cat "$here/version") (Claude Code)"; exit 0 ;;
auth) cat "$here/auth"; grep -q '"loggedIn":true' "$here/auth" ;;
*) echo ran >> "$here/ran"; exec `+claudePath+` "$@" ;;
esac
`)
	if err := os.Chmod(filepath.Join(f.dir, "claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	f.set(t, version, auth)
	return f
}

// ran is whether an engine started this claude.
func (f *fakeClaude) ran() bool {
	_, err := os.Stat(filepath.Join(f.dir, "ran"))
	return err == nil
}

// starts is how many times an engine has started this claude.
func (f *fakeClaude) starts(t *testing.T) int {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(f.dir, "ran"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return strings.Count(string(b), "ran\n")
}

// looks is how many times `claude --version` has run.
func (f *fakeClaude) looks(t *testing.T) int {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(f.dir, "looks"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return strings.Count(string(b), "version\n")
}

// broke makes `claude --version` exit non-zero, until the next set.
func (f *fakeClaude) broke(t *testing.T) {
	t.Helper()
	writeFile(t, filepath.Join(f.dir, "broken"), "")
}

// set is `claude` updated, or signed in or out, while reefd runs.
func (f *fakeClaude) set(t *testing.T, version, auth string) {
	t.Helper()
	if err := os.Remove(filepath.Join(f.dir, "broken")); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(f.dir, "version"), version+"\n")
	writeFile(t, filepath.Join(f.dir, "auth"), auth+"\n")
}

func (r *reefd) claude(t *testing.T, method, path string) api.Claude {
	t.Helper()
	var c api.Claude
	res := request(t, r.client, method, r.url+path, "")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("%s %s: %d", method, path, res.StatusCode)
	}
	decode(t, res, &c)
	return c
}

// startBelowMinimum is a reefd whose claude is older than the minimum, with its chat watched.
func startBelowMinimum(t *testing.T) (*fakeapi.Server, *fakeClaude, *reefd, *feed) {
	t.Helper()
	fake := fakeapi.New(t)
	fc := newFakeClaude(t, _tooOld, _signedIn)
	r := start(t, t.TempDir(), fake, fc.path)
	return fake, fc, r, r.watch(t)
}

func TestClaude(t *testing.T) {
	t.Parallel()

	t.Run("claude.3 a missing, signed-out or too old claude says which, with its fix", func(t *testing.T) {
		t.Parallel()
		tests := []struct {
			name string
			env  func(t *testing.T) []string
			want api.Claude
		}{
			{"missing", func(t *testing.T) []string { return []string{"PATH=/usr/bin:/bin", "HOME=" + t.TempDir()} },
				api.Claude{Minimum: claude.Minimum, Problem: api.ClaudeMissing,
					Fix: "curl -fsSL https://claude.ai/install.sh | bash"}},
			{"signed out", func(t *testing.T) []string { return []string{newFakeClaude(t, claude.Minimum, _signedOut).path} },
				api.Claude{Version: claude.Minimum, Minimum: claude.Minimum, Problem: api.ClaudeSignedOut,
					Fix: "claude auth login"}},
			{"too old", func(t *testing.T) []string { return []string{newFakeClaude(t, _tooOld, _signedIn).path} },
				api.Claude{Version: _tooOld, Minimum: claude.Minimum, Problem: api.ClaudeOld, Fix: "claude update"}},
			{"working", func(t *testing.T) []string { return []string{newFakeClaude(t, "2.1.340", _signedIn).path} },
				api.Claude{Version: "2.1.340", Minimum: claude.Minimum, SignedIn: true, Method: "API key"}},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()
				r := start(t, t.TempDir(), fakeapi.New(t), tt.env(t)...)
				got := r.claude(t, http.MethodGet, "/api/claude")
				if tt.want.Problem != api.ClaudeMissing && !strings.HasSuffix(got.Path, "/claude") {
					t.Errorf("path %q, want the fake's", got.Path)
				}
				got.Path = ""
				if got != tt.want {
					t.Errorf("got %+v, want %+v", got, tt.want)
				}
			})
		}
	})

	t.Run("claude.7 a claude whose --version fails is Couldn't check: kept nowhere, blocking nothing", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		fc := newFakeClaude(t, "2.1.340", _signedIn)
		fc.broke(t)
		r := start(t, t.TempDir(), fake, fc.path)
		for _, call := range []struct{ method, path string }{
			{http.MethodGet, "/api/claude"}, {http.MethodPost, "/api/claude/refresh"},
		} {
			got := r.claude(t, call.method, call.path)
			if got.Problem != api.ClaudeUnchecked || !strings.Contains(got.Error, "exit status 1") ||
				got.Fix != "claude --version" || got.SignedIn || got.Version != "" {
				t.Errorf("%s %s: %+v, want an unchecked state with the error", call.method, call.path, got)
			}
		}
		feed := r.watch(t)
		fake.Queue(fakeapi.Reply{Text: "Morning."})
		r.send(t, "m1", "Hi")
		feed.until(t, "the message runs", func(s api.Snapshot) bool {
			return s.Running == nil && len(s.Messages) > 0 && s.Messages[len(s.Messages)-1].Text == "Morning."
		})
		fc.set(t, "2.1.340", _signedIn)
		if got := r.claude(t, http.MethodGet, "/api/claude"); got.Problem != "" || got.Version != "2.1.340" {
			t.Errorf("after claude works again, with no Check again: %+v, want it ready", got)
		}
		fc.set(t, "2.1.340", "not json")
		if got := r.claude(t, http.MethodPost, "/api/claude/refresh"); got.Problem != api.ClaudeUnchecked {
			t.Errorf("a sign-in status that isn't JSON: %+v, want unchecked, not signed out", got)
		}
	})

	t.Run("claude.4 a message and a routine start no claude, and say which version is needed", func(t *testing.T) {
		t.Parallel()
		fake, fc, r, feed := startBelowMinimum(t)
		const line = "Reef needs Claude Code 2.1.332 or newer. This Mac has 2.1.300: run `claude update`."

		r.send(t, "m1", "Morning")
		snap := feed.until(t, "the message fails", func(s api.Snapshot) bool {
			return s.Running == nil && len(s.Messages) == 1 && s.Messages[0].Error != ""
		})
		if got := snap.Messages[0].Error; got != line {
			t.Errorf("the message failed with %q, want %q", got, line)
		}
		tm := r.newRoutine(t, api.NewRoutine{Name: "Morning brief", Schedule: "daily 08:30",
			Prompt: "Read #eng."})
		r.runNow(t, tm.ID)
		snap = feed.until(t, "the routine ends", hasBriefs(1))
		if got := briefs(snap)[0].Brief.Error; got != "Couldn't run: "+line {
			t.Errorf("the routine's error box says %q", got)
		}
		if reqs := fake.Requests(); len(reqs) != 0 {
			t.Errorf("%d model calls, want none", len(reqs))
		}
		want := []api.Connection{{Name: "slack", Status: api.ConnectionFailed, Error: line},
			{Name: "github", Status: api.ConnectionMissing}}
		if got := r.connections(t, http.MethodGet); !slices.Equal(got, want) {
			t.Errorf("connections %+v, want Slack failed with the line and GitHub listed: %+v", got, want)
		}
		if fc.ran() {
			t.Error("an engine started claude")
		}
	})

	t.Run("claude.5 after claude is updated, Check again lifts the block and the next message runs", func(t *testing.T) {
		t.Parallel()
		fake, fc, r, feed := startBelowMinimum(t)

		r.claude(t, http.MethodGet, "/api/claude") // the first look, kept until Check again
		fc.set(t, "2.1.340", _signedIn)
		if got := r.claude(t, http.MethodGet, "/api/claude"); got.Problem != api.ClaudeOld {
			t.Fatalf("before Check again: %+v, want it as last checked", got)
		}
		if got := r.claude(t, http.MethodPost, "/api/claude/refresh"); got.Problem != "" || got.Version != "2.1.340" {
			t.Fatalf("Check again: %+v", got)
		}
		fake.Queue(fakeapi.Reply{Text: "Morning."})
		r.send(t, "m2", "Again")
		snap := feed.until(t, "the reply lands", func(s api.Snapshot) bool {
			return s.Running == nil && len(s.Messages) > 0 && s.Messages[len(s.Messages)-1].Text == "Morning."
		})
		if n := len(fake.Requests()); n != 1 {
			t.Errorf("%d model calls, want 1; chat %+v", n, snap.Messages)
		}
	})

	t.Run("claude.8 a claude outside PATH is found in ~/.local/bin, and a claude that appears later is the one every run starts", func(t *testing.T) {
		t.Parallel()
		reply := func(r *reefd, fake *fakeapi.Server, id, text string) {
			t.Helper()
			feed := r.watch(t)
			fake.Queue(fakeapi.Reply{Text: text})
			r.send(t, id, "Hi")
			feed.until(t, "the reply lands", func(s api.Snapshot) bool {
				return s.Running == nil && len(s.Messages) > 0 && s.Messages[len(s.Messages)-1].Text == text
			})
		}

		userHome := t.TempDir()
		installed := newFakeClaudeIn(t, filepath.Join(userHome, ".local", "bin"), "2.1.340", _signedIn)
		fake := fakeapi.New(t)
		r := start(t, t.TempDir(), fake, "PATH=/usr/bin:/bin", "HOME="+userHome)
		got := r.claude(t, http.MethodGet, "/api/claude")
		if got.Problem != "" || got.Path != filepath.Join(userHome, ".local", "bin", "claude") {
			t.Errorf("claude only in ~/.local/bin: %+v", got)
		}
		reply(r, fake, "m1", "Through the installer's claude.")
		if !installed.ran() {
			t.Error("the run didn't start the claude in ~/.local/bin")
		}

		first := newFakeClaude(t, "2.1.340", _signedIn)
		later := newFakeClaude(t, "2.1.340", _signedIn)
		hidden := filepath.Join(later.dir, "claude.hidden")
		if err := os.Rename(filepath.Join(later.dir, "claude"), hidden); err != nil {
			t.Fatal(err)
		}
		fake = fakeapi.New(t)
		r = start(t, t.TempDir(), fake, "PATH="+later.dir+":"+first.dir+":/usr/bin:/bin")
		if got := r.claude(t, http.MethodGet, "/api/claude"); !strings.HasPrefix(got.Path, first.dir) {
			t.Fatalf("before the later claude exists: %+v", got)
		}
		if err := os.Rename(hidden, filepath.Join(later.dir, "claude")); err != nil {
			t.Fatal(err)
		}
		if got := r.claude(t, http.MethodPost, "/api/claude/refresh"); !strings.HasPrefix(got.Path, later.dir) {
			t.Fatalf("Check again: %+v, want the later claude", got)
		}
		reply(r, fake, "m2", "Through the later claude.")
		if first.ran() || !later.ran() {
			t.Errorf("the run started the first claude %v, the later one %v; want the one Check again names", first.ran(), later.ran())
		}
	})

	t.Run("claude.4 with no claude a message fails with the install line and calls no model", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		r := start(t, t.TempDir(), fake, "PATH=/usr/bin:/bin", "HOME="+t.TempDir())
		feed := r.watch(t)
		r.send(t, "m1", "Morning")
		snap := feed.until(t, "the message fails", func(s api.Snapshot) bool {
			return s.Running == nil && len(s.Messages) == 1 && s.Messages[0].Error != ""
		})
		const line = "Reef can't find Claude Code on this Mac. Install it with `curl -fsSL https://claude.ai/install.sh | bash`."
		if got := snap.Messages[0].Error; got != line {
			t.Errorf("the message failed with %q, want %q", got, line)
		}
		if reqs := fake.Requests(); len(reqs) != 0 {
			t.Errorf("%d model calls, want none", len(reqs))
		}
	})

	t.Run("claude.5 a run that finds the block looks again, unless it can't check: an update lifts it with no Check again", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		fc := newFakeClaude(t, _tooOld, _signedIn)
		r := start(t, t.TempDir(), fake, fc.path)
		feed := r.watch(t)
		const line = "Reef needs Claude Code 2.1.332 or newer. This Mac has 2.1.300: run `claude update`."
		if got := r.claude(t, http.MethodGet, "/api/claude"); got.Problem != api.ClaudeOld {
			t.Fatalf("first check: %+v", got)
		}
		looked := fc.looks(t)
		looks := func() int {
			t.Helper()
			n := fc.looks(t) - looked
			looked += n
			return n
		}

		fc.broke(t)
		r.send(t, "m1", "Morning")
		snap := feed.until(t, "the message fails", func(s api.Snapshot) bool {
			return s.Running == nil && len(s.Messages) == 1 && s.Messages[0].Error != ""
		})
		if got := snap.Messages[0].Error; got != line {
			t.Errorf("with a check that can't run, the message failed with %q, want %q", got, line)
		}
		if n := looks(); n != 1 {
			t.Errorf("the run that found the block ran `claude --version` %d times, want 1", n)
		}

		fc.set(t, "2.1.340", _signedIn)
		fake.Queue(fakeapi.Reply{Text: "Morning."})
		r.send(t, "m2", "Again")
		feed.until(t, "the reply lands", func(s api.Snapshot) bool {
			return s.Running == nil && len(s.Messages) > 0 && s.Messages[len(s.Messages)-1].Text == "Morning."
		})
		if n := len(fake.Requests()); n != 1 {
			t.Errorf("%d model calls, want 1", n)
		}
		if n := looks(); n != 1 {
			t.Errorf("the run that lifted the block ran `claude --version` %d times, want 1", n)
		}
		if got := r.claude(t, http.MethodGet, "/api/claude"); got.Problem != "" || got.Version != "2.1.340" {
			t.Errorf("after the run: %+v, want the new check kept", got)
		}
		if n := looks(); n != 0 {
			t.Errorf("reading the kept check ran `claude --version` %d times, want 0", n)
		}

		fake.Queue(fakeapi.Reply{Text: "Evening."})
		r.send(t, "m3", "And again")
		feed.until(t, "the next reply lands", func(s api.Snapshot) bool {
			return s.Running == nil && len(s.Messages) > 0 && s.Messages[len(s.Messages)-1].Text == "Evening."
		})
		if n := looks(); n != 0 {
			t.Errorf("a run with no block ran `claude --version` %d times, want 0", n)
		}
	})

	t.Run("claude.4 below the minimum a follow-up that comes due ends with the line in its error box", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		fc := newFakeClaude(t, _tooOld, _signedIn)
		home := t.TempDir()
		r := start(t, home, fake, fc.path)
		r.quit(t)
		addFollowup(t, home, r.bot, "check-ravi", "Did Ravi reply?", time.Now().Add(-time.Minute))
		r = start(t, home, fake, fc.path)
		snap := r.watch(t).until(t, "the follow-up ends", hasBriefs(1))
		const line = "Reef needs Claude Code 2.1.332 or newer. This Mac has 2.1.300: run `claude update`."
		if got := briefs(snap)[0].Brief.Error; got != "Couldn't run: "+line {
			t.Errorf("the follow-up's error box says %q", got)
		}
		if reqs := fake.Requests(); len(reqs) != 0 {
			t.Errorf("%d model calls, want none", len(reqs))
		}
		if fc.ran() {
			t.Error("an engine started claude")
		}
	})

	t.Run("claude.4 below the minimum the nightly tidy is skipped", func(t *testing.T) {
		t.Parallel()
		fc := newFakeClaude(t, _tooOld, _signedIn)
		b := newTidyBot(t, fc.path)
		writeFile(t, b.shared("people.md"), _peopleHead+"- Ravi runs payments\n")
		b.night(t)
		if reqs := b.fake.Requests(); len(reqs) != 0 {
			t.Errorf("%d model calls, want none", len(reqs))
		}
		if n := number(t, b.home, "SELECT count(*) FROM runs WHERE kind = 'timer' AND error IS NULL"); n != 0 {
			t.Errorf("%d tidies ran", n)
		}
		if fc.ran() {
			t.Error("an engine started claude")
		}
	})
}

func TestClaude_Clicks(t *testing.T) {
	t.Parallel()
	const line = "Reef needs Claude Code 2.1.332 or newer. This Mac has 2.1.300: run `claude update`."

	t.Run("claude.4 below the minimum a job card and a send card fail with the line and start no claude", func(t *testing.T) {
		t.Parallel()
		fc := newFakeClaude(t, "2.1.340", _signedIn)
		c := newCoderWith(t, api.CodingCode, &fakeslack.Config{Slack: fakeslack.Default(t)}, fc.path)
		c.say("read eng, then fix it and tell eng", slackCall("read_channel", `{"channel_id":"eng"}`),
			startCall("K4 fix", c.repo), sendCall(_ship))
		snap := c.ended(t, 2)
		if len(snap.Cards) != 2 {
			t.Fatalf("cards %+v, want a job card and a send card", snap.Cards)
		}
		fc.set(t, _tooOld, _signedIn)
		if got := c.r.claude(t, http.MethodPost, "/api/claude/refresh"); got.Problem != api.ClaudeOld {
			t.Fatalf("Check again: %+v", got)
		}
		calls, started := len(c.fake.Requests()), fc.starts(t)
		for _, card := range snap.Cards {
			res := request(t, c.r.client, http.MethodPost,
				fmt.Sprintf("%s/api/bots/%d/cards/%d", c.r.url, c.r.bot, card.ID), `{"accept":true}`)
			var done api.Card
			decode(t, res, &done)
			if done.State != api.CardFailed || done.Result != line {
				t.Errorf("%s card ended %s %q, want failed with the line", card.Kind, done.State, done.Result)
			}
		}
		if ids := jobIDs(t, c.home); len(ids) != 0 {
			t.Errorf("jobs %v, want none", ids)
		}
		if n := len(c.fake.Requests()); n != calls {
			t.Errorf("%d model calls after the clicks, want none", n-calls)
		}
		if n := fc.starts(t); n != started {
			t.Errorf("%d engines started after the clicks, want none", n-started)
		}
	})

	t.Run("claude.4 below the minimum a job a restart would resume fails with the line", func(t *testing.T) {
		t.Parallel()
		fc := newFakeClaude(t, "2.1.340", _signedIn)
		c := newCoder(t, fc.path)
		c.job("R4", held())
		c.say("go", startCall("R4 x", c.repo))
		c.ended(t, 2)
		id := c.soleJob(t)
		c.jobCalled(t, "R4", 1)

		c.r.kill(t)
		fc.set(t, _tooOld, _signedIn)
		calls, started := len(c.fake.Requests()), fc.starts(t)
		c.r = start(t, c.home, c.fake, fc.path)
		equal(t, "the report", jobIn(t, c.home, id, "failed"), line)
		if n := len(c.fake.Requests()); n != calls {
			t.Errorf("%d model calls after the restart, want none", n-calls)
		}
		if n := fc.starts(t); n != started {
			t.Errorf("%d engines started after the restart, want none", n-started)
		}
	})

	t.Run("claude.4 below the minimum a queued job fails with the line when a slot frees", func(t *testing.T) {
		t.Parallel()
		fc := newFakeClaude(t, "2.1.340", _signedIn)
		c := newCoder(t, fc.path)
		repos := []string{c.repo, newRepo(t), newRepo(t), newRepo(t)}
		release := make(chan struct{})
		var calls []call
		for i, repo := range repos {
			marker := fmt.Sprintf("QM%d", i+1)
			switch i {
			case 0:
				c.job(marker, holds(release))
			case 1, 2:
				c.job(marker, held())
			}
			calls = append(calls, startCall(marker+" work", repo))
		}
		c.say("four jobs", calls...)
		c.ended(t, 2)
		ids := c.jobsStarted(t, 4)
		for i := range 3 {
			c.jobCalled(t, fmt.Sprintf("QM%d", i+1), 1)
		}
		if state, _ := jobState(t, c.home, ids[3]); state != "queued" {
			t.Fatalf("the 4th job is %s, want queued", state)
		}
		fc.set(t, _tooOld, _signedIn)
		if got := c.r.claude(t, http.MethodPost, "/api/claude/refresh"); got.Problem != api.ClaudeOld {
			t.Fatalf("Check again: %+v", got)
		}
		started := fc.starts(t)
		close(release)
		equal(t, "the queued job's report", jobIn(t, c.home, ids[3], "failed"), line)
		if n := len(c.requests("Goal: QM4")); n != 0 {
			t.Errorf("the queued job made %d model calls, want none", n)
		}
		if n := fc.starts(t); n != started {
			t.Errorf("%d engines started after a slot freed, want none", n-started)
		}
	})
}
