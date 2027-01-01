package e2e

import (
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"reefbot/api"
	"reefbot/internal/fakeapi"
	"reefbot/internal/fakeslack"
)

// dayCopy waits for a reefd started on home to have made its daily copy.
func dayCopy(t *testing.T, home string) string {
	t.Helper()
	for end := time.Now().Add(30 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		// A date and no more: a copy being made ends in .tmp.
		got, _ := filepath.Glob(filepath.Join(home, "backups", "daily", "????-??-??"))
		if len(got) == 1 {
			return got[0]
		}
		if time.Now().After(end) {
			t.Fatalf("copies %q after 30 s, want one", got)
		}
	}
}

// backups are the copies Settings lists.
func backups(t *testing.T, r *reefd) []api.Backup {
	t.Helper()
	var list api.Backups
	decode(t, r.get(t, "/api/backups"), &list)
	return list.Copies
}

// restore restores the copy as Settings does: reefd exits cleanly by itself, and is started again as
// the app starts it.
func restore(t *testing.T, r *reefd, name string) *reefd {
	t.Helper()
	res := request(t, r.client, http.MethodPost, r.url+"/api/backups/"+name+"/restore", "")
	if res.StatusCode != http.StatusAccepted {
		t.Fatalf("restore %s: %d", name, res.StatusCode)
	}
	if err := r.wait(15 * time.Second); err != nil {
		t.Fatalf("reefd after the restore: %v", err)
	}
	return start(t, r.home, r.fake)
}

// copied starts reefd anew on home, whose copy of today is then of the home as it is now.
func copied(t *testing.T, r *reefd) (*reefd, string) {
	t.Helper()
	// This start's copy may still be being made.
	dayCopy(t, r.home)
	r.quit(t)
	if err := os.RemoveAll(filepath.Join(r.home, "backups")); err != nil {
		t.Fatal(err)
	}
	r = start(t, r.home, r.fake)
	return r, filepath.Base(dayCopy(t, r.home))
}

func TestBackup(t *testing.T) {
	t.Parallel()

	t.Run("backup.9 a started reefd copies the home, and the copy works as a home", func(t *testing.T) {
		t.Parallel()
		fake, home := fakeapi.New(t), t.TempDir()
		r := start(t, home, fake)
		newTalk(t, r, fake).say(t, remember("loops.md", "Call Dana back"))
		loops := func(r *reefd) string {
			var text api.MemoryText
			decode(t, request(t, r.client, http.MethodGet,
				fmt.Sprintf("%s/api/bots/%d/memory?file=loops.md", r.url, r.bot), ""), &text)
			return text.Text
		}
		chat, memory := r.watch(t).until(t, "the chat", committed(2)).Messages, loops(r)
		// This start's copy is from before the chat; without it the next start makes the day's anew.
		dayCopy(t, home)
		r.quit(t)
		if err := os.RemoveAll(filepath.Join(home, "backups")); err != nil {
			t.Fatal(err)
		}
		r = start(t, home, fake)
		day := dayCopy(t, home)
		r.quit(t)

		onCopy := start(t, day, fake)

		assertMessages(t, onCopy.watch(t).until(t, "the chat", committed(2)).Messages, chat)
		equal(t, "loops.md in the copy", loops(onCopy), memory)
	})

	t.Run("backup.12 a restore puts the home back as it was, and what it replaced can be restored", func(t *testing.T) {
		t.Parallel()
		fake, home := fakeapi.New(t), t.TempDir()
		r := start(t, home, fake)
		loops := func() string {
			var text api.MemoryText
			decode(t, r.get(t, fmt.Sprintf("/api/bots/%d/memory?file=loops.md", r.bot)), &text)
			return text.Text
		}
		newTalk(t, r, fake).say(t, remember("loops.md", "Call Dana back"))
		then, thenLoops := r.watch(t).until(t, "the chat", committed(2)).Messages, loops()
		r, day := copied(t, r)
		newTalk(t, r, fake).say(t, remember("loops.md", "Pay the rent"))
		later, laterLoops := r.watch(t).until(t, "the later chat", committed(4)).Messages, loops()
		for _, name := range []string{"2000-01-01", "..%2F..%2Fbots", "daily"} {
			res := request(t, r.client, http.MethodPost, r.url+"/api/backups/"+name+"/restore", "")
			if res.StatusCode != http.StatusNotFound {
				t.Errorf("restore %s: %d, want 404", name, res.StatusCode)
			}
		}
		calls := len(fake.Requests())

		r = restore(t, r, day)

		assertMessages(t, r.watch(t).until(t, "the old chat", committed(2)).Messages, then)
		equal(t, "loops.md", loops(), thenLoops)
		list := backups(t, r)
		if len(list) != 2 || !list[0].BeforeRestore || list[1].Name != day || list[1].BeforeRestore {
			t.Fatalf("copies %+v, want the one from before the restore and %s", list, day)
		}
		if got := len(fake.Requests()); got != calls {
			t.Errorf("the restored home made %d model calls, want none", got-calls)
		}

		r = restore(t, r, list[0].Name)

		assertMessages(t, r.watch(t).until(t, "the later chat", committed(4)).Messages, later)
		equal(t, "loops.md", loops(), laterLoops)
	})

	t.Run("backup.13 a restored home runs nothing it had left to do: the job, the run and the message are stopped", func(t *testing.T) {
		t.Parallel()
		c := newCoder(t)
		var day string
		c.r, day = copied(t, c.r)
		release := make(chan struct{})
		t.Cleanup(func() { close(release) })
		c.job("Add a.txt", fakeapi.Reply{Text: "Working.", Pause: release})
		c.say("add a.txt", call{"mcp__jobs__start", toolInput(map[string]any{
			"goal": "Add a.txt", "repo": c.repo, "kind": "code"})})
		job := c.soleJob(t)
		c.jobCalled(t, "Add a.txt", 1)
		c.feed = c.r.watch(t)
		c.ended(t, 2)
		c.sayUntil(release, "hold this")
		for end := time.Now().Add(30 * time.Second); len(c.requests("hold this")) == 0; time.Sleep(20 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal("the run made no model call")
			}
		}
		c.r.send(t, "waiting", "and this")
		state := func(r *reefd) string {
			var got api.JobDetail
			decode(t, r.get(t, fmt.Sprintf("/api/bots/%d/jobs/%s", r.bot, job)), &got)
			return got.Job.State
		}
		equal(t, "the job before", state(c.r), api.JobRunning)
		folder := filepath.Join(c.home+"-worktrees", job, "r.txt")
		// The daily copy is from before the job, so its folder is set aside.
		r := restore(t, c.r, day)
		if _, err := os.Lstat(folder); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("the job's folder is beside the restored home: %v", err)
		}
		calls := len(c.fake.Requests())

		r = restore(t, r, backups(t, r)[0].Name)

		snap := r.watch(t).until(t, "the chat from before", func(s api.Snapshot) bool { return len(s.Messages) == 4 })
		for i, text := range map[int]string{2: "hold this", 3: "and this"} {
			if m := snap.Messages[i]; m.Text != text || m.Status != api.StatusFailed {
				t.Errorf("message %d is %q, %s, want %q stopped", i, m.Text, m.Status, text)
			}
		}
		equal(t, "the job", state(r), api.JobStopped)
		equal(t, "the job's folder", readFile(t, folder), "r\n")
		// Only the new message reaches the model: nothing left over is taken up first.
		c.fake.Queue(fakeapi.Reply{Match: _bot, Text: "Here."})
		r.send(t, "after", "still there?")
		r.watch(t).until(t, "the run commits", committed(6))
		if got := len(c.fake.Requests()); got != calls+1 {
			t.Errorf("the restored home made %d model calls for the new message, want 1", got-calls)
		}
	})

	t.Run("backup.13 a reminder that came due since the copy runs once more", func(t *testing.T) {
		t.Parallel()
		s := newShelf(t, fakeslack.Config{})
		_, tomorrow, _ := inDays(1)
		newTalk(t, s.r, s.fake).say(t, scheduleCall("ping Ravi", tomorrow, "Has Ravi replied?"))
		id := followups(s.r.watch(t).until(t, "the chat", committed(2)))[0].ID
		var day string
		s.r, day = copied(t, s.r)
		s.r.quit(t)
		// Its time comes after the copy: it runs in the home as it is, and is still to run in the copy.
		due := time.Now()
		setNext(t, filepath.Join(s.home, "backups", "daily", day), id, due)
		setNext(t, s.home, id, due)
		s.tell(nil, "Ravi replied.")
		s.r = start(t, s.home, s.fake)
		s.r.watch(t).until(t, "the reminder's brief", hasBriefs(1))
		s.tell(nil, "Ravi replied.")

		s.r = restore(t, s.r, day)

		s.r.watch(t).until(t, "the reminder's brief, again", hasBriefs(1))
		calls := len(s.fake.Requests())
		s.restart(t)
		if got := eventsOf(t, s.home, id); len(got) != 1 {
			t.Errorf("the restored reminder's runs: %q, want one", got)
		}
		if got := len(s.fake.Requests()); got != calls {
			t.Errorf("%d model calls after the next start, want %d", got, calls)
		}
	})

	t.Run("backup.13 a send that was on its way when the copy was made is not sent again", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		c := newest(t, d.propose(t, sendCall(_ship)))
		// The send run is held in its model call, before it calls Slack.
		d.fake.Queue(fakeapi.Reply{Text: "Sending.", Pause: make(chan struct{}), Tool: &fakeapi.ToolUse{
			ID: "toolu_send", Name: "mcp__slack__slack_send_message", Input: _shipOut}})
		go func() { // answered by a reefd that stops
			res, err := d.r.client.Post(fmt.Sprintf("%s/api/bots/%d/cards/%d", d.r.url, d.r.bot, c.ID),
				"application/json", strings.NewReader(`{"accept":true}`))
			if err == nil {
				_ = res.Body.Close()
			}
		}()
		answering(t, d.fake, 3)
		d.cardIn(t, c.ID, api.CardAnswered)
		day := filepath.Join(d.home, "backups", "daily", "2000-01-01")
		if err := os.MkdirAll(day, 0o700); err != nil {
			t.Fatal(err)
		}
		if _, err := openDB(t, d.home).Exec("VACUUM INTO ?", filepath.Join(day, "reef.db")); err != nil {
			t.Fatal(err)
		}

		r := restore(t, d.r, "2000-01-01")

		got := newest(t, r.watch(t).until(t, "the card is unsure", func(s api.Snapshot) bool {
			return len(s.Cards) == 1 && s.Cards[0].State == api.CardUnsure
		}))
		if got.ID != c.ID {
			t.Errorf("card %+v", got)
		}
		if sent := d.posted(); len(sent) != 0 {
			t.Errorf("Slack was sent %v", sent)
		}
	})
}
