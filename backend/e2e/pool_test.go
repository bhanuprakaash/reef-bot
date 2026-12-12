package e2e

import (
	"fmt"
	"net/http"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"reefbot/api"
	"reefbot/internal/fakeapi"
)

// gauge samples a reefd's engines and open runs until stop and keeps the highest of each.
type gauge struct {
	engines, timers, runs int
	quit                  chan struct{}
	done                  chan struct{}
	once                  sync.Once
}

func sample(t *testing.T, r *reefd) *gauge {
	t.Helper()
	g := &gauge{quit: make(chan struct{}), done: make(chan struct{})}
	db := openDB(t, r.home)
	engine := filepath.Join(r.bin, "reef-engine")
	t.Cleanup(func() { g.stop() })
	go func() {
		defer close(g.done)
		for {
			out, err := exec.Command("ps", "-Ao", "pid=,args=").Output()
			if err != nil {
				t.Errorf("ps: %v", err)
				return
			}
			engines := 0
			for _, l := range strings.Split(string(out), "\n") {
				if f := strings.Fields(l); len(f) > 1 && f[1] == engine {
					engines++
				}
			}
			var timers, runs int
			err = db.QueryRow(`SELECT count(*) FILTER (WHERE kind = 'timer'), count(*)
				FROM runs WHERE ended_at IS NULL`).Scan(&timers, &runs)
			if err != nil {
				t.Errorf("count open runs: %v", err)
				return
			}
			g.engines, g.timers, g.runs = max(g.engines, engines), max(g.timers, timers), max(g.runs, runs)
			select {
			case <-g.quit:
				return
			case <-time.After(20 * time.Millisecond):
			}
		}
	}()
	return g
}

// stop ends the sampling and returns the most engines, open timer runs and open runs it saw.
func (g *gauge) stop() (engines, timers, runs int) {
	g.once.Do(func() { close(g.quit) })
	<-g.done
	return g.engines, g.timers, g.runs
}

// holdReply queues a reply for the model call whose request holds match, and holds it until the returned
// channel is closed.
func holdReply(fake *fakeapi.Server, match string) chan struct{} {
	release := make(chan struct{})
	fake.Queue(fakeapi.Reply{Match: match, Text: "Done.", Pause: release})
	return release
}

// letGo closes each channel that is still open.
func letGo(chs ...chan struct{}) {
	for _, ch := range chs {
		select {
		case <-ch:
		default:
			close(ch)
		}
	}
}

// moreBots makes n bots beside the seeded one and returns the ids, the seeded first.
func moreBots(t *testing.T, r *reefd, n int) []int64 {
	t.Helper()
	ids := []int64{r.bot}
	for i := 1; i <= n; i++ {
		ids = append(ids, r.create(t, fmt.Sprintf("Bot %d", i)))
	}
	return ids
}

// callsStay waits until the fake has had n model calls, and fails if more come within a second.
func callsStay(t *testing.T, fake *fakeapi.Server, n int) {
	t.Helper()
	answering(t, fake, n)
	time.Sleep(time.Second)
	if got := len(fake.Requests()); got != n {
		t.Fatalf("%d model calls, want %d: a run started without a slot", got, n)
	}
}

// eventOf is the bot's one chat event: the run that took it and how many runs have.
func eventOf(t *testing.T, home string, bot int64) (run *int64, attempts int) {
	t.Helper()
	err := openDB(t, home).QueryRow(`SELECT run_id, attempts FROM events WHERE bot_id = ? AND source = 'chat'`,
		bot).Scan(&run, &attempts)
	if err != nil {
		t.Fatal(err)
	}
	return run, attempts
}

// endedRuns is how many runs have ended: a new bot's greeting is one.
func endedRuns(t *testing.T, home string) int {
	t.Helper()
	var n int
	if err := openDB(t, home).QueryRow("SELECT count(*) FROM runs WHERE ended_at IS NOT NULL").Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// waitsFor wants the bot's chat event to stay untaken, with no open run of the bot, for a second.
func waitsFor(t *testing.T, home string, bot int64) {
	t.Helper()
	for end := time.Now().Add(time.Second); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		if run, attempts := eventOf(t, home, bot); run != nil || attempts != 0 {
			t.Fatalf("the message was claimed (run set %t, attempts %d) before it had a slot", run != nil, attempts)
		}
		var runs int
		err := openDB(t, home).QueryRow("SELECT count(*) FROM runs WHERE bot_id = ? AND ended_at IS NULL", bot).Scan(&runs)
		if err != nil {
			t.Fatal(err)
		}
		if runs != 0 {
			t.Fatalf("the bot has %d open runs before it had a slot, want 0", runs)
		}
	}
}

func TestEnginePool(t *testing.T) {
	t.Parallel()

	t.Run("chat.57 at most 4 engines work at once and at most 2 of them timer runs, and a waiting chat run starts before waiting routines", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		home := t.TempDir()
		r := start(t, home, fake)
		ids := moreBots(t, r, 5)
		slot := thisMinute().Add(-time.Minute)
		var timers []int64
		for i, id := range ids {
			timers = append(timers, r.as(id).newRoutine(t, api.NewRoutine{
				Name: "Watch", Schedule: dailyAt(slot), Prompt: fmt.Sprintf("zz-routine-%d: look around", i)}).ID)
		}
		r.quit(t)
		for _, id := range timers {
			setNext(t, home, id, slot) // every routine is due as reefd starts
		}
		before := endedRuns(t, home)
		var routines, chats []chan struct{}
		for i := range ids {
			routines = append(routines, holdReply(fake, fmt.Sprintf("zz-routine-%d", i)))
		}
		for i := range 3 {
			chats = append(chats, holdReply(fake, fmt.Sprintf("zz-chat-%d", i)))
		}
		t.Cleanup(func() { letGo(routines...); letGo(chats...) })
		r = start(t, home, fake)
		g := sample(t, r)

		callsStay(t, fake, 2) // the two background slots; the other four routines wait
		for i := range 3 {
			r.as(ids[i]).send(t, "m1", fmt.Sprintf("zz-chat-%d: hello", i))
		}
		callsStay(t, fake, 4) // two chats take the reserved slots; the third waits

		prompts := fake.Prompts()
		var running, waiting []int
		for i := range routines {
			if strings.Contains(strings.Join(prompts, "\n"), fmt.Sprintf("zz-routine-%d", i)) {
				running = append(running, i)
			}
		}
		for i := range chats {
			if !strings.Contains(strings.Join(prompts, "\n"), fmt.Sprintf("zz-chat-%d", i)) {
				waiting = append(waiting, i)
			}
		}
		if len(running) != 2 || len(waiting) != 1 {
			t.Fatalf("running routines %v, waiting chats %v, want 2 and 1; prompts %q", running, waiting, prompts)
		}

		letGo(routines[running[0]])
		answering(t, fake, 5)
		if got := fake.Prompts()[4]; !strings.Contains(got, fmt.Sprintf("zz-chat-%d", waiting[0])) {
			t.Fatalf("the next model call after a slot freed was %q, want the waiting chat zz-chat-%d before any routine",
				got, waiting[0])
		}

		letGo(routines...)
		letGo(chats...)
		runsEnded(t, home, before+9)
		engines, timerRuns, runs := g.stop()
		if engines != 4 || timerRuns != 2 || runs > 4 {
			t.Errorf("most engines %d, timer runs %d, open runs %d; want 4, 2 and at most 4", engines, timerRuns, runs)
		}
		if got := len(fake.Requests()); got != 9 {
			t.Errorf("%d model calls, want 9", got)
		}
	})

	t.Run("chat.58 a message that waits for a slot is claimed only when it gets one, and its run starts then", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		home := t.TempDir()
		r := start(t, home, fake)
		ids := moreBots(t, r, 4)
		var holds []chan struct{}
		for i := range 4 {
			holds = append(holds, holdReply(fake, fmt.Sprintf("zz-hold-%d", i)))
		}
		t.Cleanup(func() { letGo(holds...) })
		for i := range 4 {
			r.as(ids[i]).send(t, "m1", fmt.Sprintf("zz-hold-%d", i))
		}
		answering(t, fake, 4)
		fake.Queue(fakeapi.Reply{Match: "zz-late", Text: "Late."})
		r.as(ids[4]).send(t, "m1", "zz-late")
		waitsFor(t, home, ids[4])

		before := endedRuns(t, home)
		freed := time.Now()
		letGo(holds[0])
		answering(t, fake, 5)
		runsEnded(t, home, before+2)
		var started int64
		err := openDB(t, home).QueryRow(`SELECT started_at FROM runs
			WHERE id = (SELECT run_id FROM events WHERE bot_id = ? AND source = 'chat')`, ids[4]).Scan(&started)
		if err != nil {
			t.Fatal(err)
		}
		if started < freed.UnixMilli() {
			t.Errorf("the run started at %d, before the slot freed at %d", started, freed.UnixMilli())
		}
		if _, attempts := eventOf(t, home, ids[4]); attempts != 1 {
			t.Errorf("attempts %d, want 1", attempts)
		}
	})

	t.Run("chat.58 a restart while a message waits for a slot uses up none of its tries", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		home := t.TempDir()
		r := start(t, home, fake)
		ids := moreBots(t, r, 4)
		for i := range 4 {
			holdReply(fake, fmt.Sprintf("zz-hold-%d", i))
			r.as(ids[i]).send(t, "m1", fmt.Sprintf("zz-hold-%d", i))
		}
		answering(t, fake, 4)
		r.as(ids[4]).send(t, "m1", "zz-late")
		waitsFor(t, home, ids[4])

		r.quit(t)
		if run, attempts := eventOf(t, home, ids[4]); run != nil || attempts != 0 {
			t.Fatalf("after the quit the waiting message has a run %t, attempts %d, want none and 0", run != nil, attempts)
		}
		for i := range 4 {
			fake.Queue(fakeapi.Reply{Match: fmt.Sprintf("zz-hold-%d", i), Text: "Done."})
		}
		fake.Queue(fakeapi.Reply{Match: "zz-late", Text: "Late."})
		before := endedRuns(t, home)
		start(t, home, fake)
		// The four runs the quit left open end interrupted, then five runs end.
		runsEnded(t, home, before+9)
		if _, attempts := eventOf(t, home, ids[4]); attempts != 1 {
			t.Errorf("the message that waited has %d attempts, want 1", attempts)
		}
		var replies int
		if err := openDB(t, home).QueryRow("SELECT count(*) FROM outbox WHERE bot_id = ? AND reply = 'Late.'", ids[4]).Scan(&replies); err != nil {
			t.Fatal(err)
		}
		if replies != 1 {
			t.Errorf("the message that waited has %d replies of its own, want 1", replies)
		}
	})

	t.Run("chat.59 deleting a bot whose run waits for a slot returns at once", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		home := t.TempDir()
		r := start(t, home, fake)
		ids := moreBots(t, r, 4)
		var holds []chan struct{}
		for i := range 4 {
			holds = append(holds, holdReply(fake, fmt.Sprintf("zz-hold-%d", i)))
		}
		t.Cleanup(func() { letGo(holds...) })
		for i := range 4 {
			r.as(ids[i]).send(t, "m1", fmt.Sprintf("zz-hold-%d", i))
		}
		answering(t, fake, 4)
		r.as(ids[4]).send(t, "m1", "zz-late")
		waitsFor(t, home, ids[4])

		begun := time.Now()
		res := request(t, r.client, http.MethodDelete, fmt.Sprintf("%s/api/bots/%d", r.url, ids[4]), "")
		if res.StatusCode != http.StatusNoContent || time.Since(begun) > 2*time.Second {
			t.Fatalf("delete: %d after %s, want 204 within 2 s", res.StatusCode, time.Since(begun))
		}
		select {
		case <-r.exited:
			t.Fatal("reefd stopped when the bot was deleted")
		default:
		}
		if got := r.bots(t); len(got) != 4 {
			t.Errorf("bots %s, want 4 left", names(got))
		}
	})

	t.Run("chat.57 a card click's Send waits for a slot like a chat run", func(t *testing.T) {
		t.Parallel()
		d := newDeck(t)
		c := newest(t, d.propose(t, sendCall(_ship)))
		ids := moreBots(t, d.r, 4)[1:]
		var holds []chan struct{}
		for i, id := range ids {
			holds = append(holds, holdReply(d.fake, fmt.Sprintf("zz-hold-%d", i)))
			d.r.as(id).send(t, "m1", fmt.Sprintf("zz-hold-%d", i))
		}
		t.Cleanup(func() { letGo(holds...) })
		calls := len(d.fake.Requests()) + 4
		answering(t, d.fake, calls)

		d.goesOut(_shipOut)
		status := make(chan int, 1)
		go func() {
			res, err := d.r.client.Post(fmt.Sprintf("%s/api/bots/%d/cards/%d", d.r.url, d.r.bot, c.ID),
				"application/json", strings.NewReader(`{"accept":true}`))
			if err != nil {
				status <- 0
				return
			}
			_ = res.Body.Close()
			status <- res.StatusCode
		}()
		callsStay(t, d.fake, calls)
		if got := d.posted(); len(got) != 0 {
			t.Fatalf("sent %v while every slot was taken", got)
		}

		letGo(holds[0])
		if got := <-status; got != http.StatusOK {
			t.Fatalf("click: %d", got)
		}
		d.cardIn(t, c.ID, api.CardDone)
		if got := d.posted(); len(got) != 1 {
			t.Errorf("sent %v, want one send", got)
		}
	})
}
