package timers_test

import (
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"reefbot/api"
	"reefbot/store"
	"reefbot/timers"
)

type timer struct {
	id           int64
	schedule     string // "" for a follow-up
	paused, gone bool
	next         time.Time
}

type fire struct {
	of     *timer
	due    time.Time
	runNow bool
	n      int  // the order it was added in
	old    bool // left from before a restart
	tries  int
}

func (f fire) posts() bool { return !f.of.gone && (f.runNow || !f.of.paused) }

func TestRandomMixes(t *testing.T) {
	t.Parallel()
	t.Run("timers.73 random time, restarts, rate limits, pauses, edits, Run now, zone changes and deletes lose and double no fire", func(t *testing.T) {
		t.Parallel()
		for seed := range 15 {
			t.Run(fmt.Sprint("seed ", seed), func(t *testing.T) {
				t.Parallel()
				mix(t, uint64(seed))
			})
		}
	})
}

func mix(t *testing.T, seed uint64) {
	ctx, home, r := t.Context(), t.TempDir(), rand.New(rand.NewPCG(seed, 0))
	ok := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	one := func(of []string) string { return of[r.IntN(len(of))] }
	schedules := []string{"daily 02:30", "weekdays 09:00", "fridays 18:00", "sundays 00:30", "every 45m"}
	zones := []string{"Asia/Kolkata", "America/New_York", "Europe/London", "Australia/Lord_Howe", "America/Havana"}
	spans := []time.Duration{time.Minute, 29 * time.Minute, 3 * time.Hour, 13 * time.Hour, 26 * time.Hour, 4 * 24 * time.Hour}
	now, zone, loc := time.Date(2026, 3, 6, 8, 0, 0, 0, time.UTC), "UTC", time.UTC

	st, err := store.Open(ctx, home)
	ok(err)
	t.Cleanup(func() { _ = st.Close() })
	bots, err := st.Bots(ctx)
	ok(err)
	bot := bots[0].ID

	var all []*timer
	var waiting []fire
	var run *fire
	var runID int64
	briefs := 0

	nextOf := func(schedule string, after time.Time) time.Time {
		s, err := timers.Parse(schedule)
		ok(err)
		return s.Next(after, after, loc)
	}
	waits := func(m *timer) bool { return slices.ContainsFunc(waiting, func(w fire) bool { return w.of == m }) }
	left := func(m *timer) bool { return waits(m) || run != nil && run.of == m }
	// overtaken is a scheduled run cut off after a later fire of its routine was queued: it is not put back.
	overtaken := func() bool {
		return run.of.schedule != "" && !run.runNow &&
			slices.ContainsFunc(waiting, func(w fire) bool { return w.of == run.of && w.n > run.n })
	}
	added := 0
	add := func(f fire) {
		added++
		f.n = added
		if f.runNow || !waits(f.of) {
			waiting = append(waiting, f)
		}
	}
	drop := func(m *timer) { waiting = slices.DeleteFunc(waiting, func(w fire) bool { return w.of == m }) }
	rezone := func(z string) {
		_, err := st.UpdateBot(ctx, bot, store.BotPatch{Timezone: &z}, now, timers.Reslot)
		ok(err)
		zone = z
		loc, err = time.LoadLocation(z)
		ok(err)
		for _, m := range all {
			if !m.gone && !m.paused && m.schedule != "" && !strings.HasPrefix(m.schedule, "every") {
				m.next = nextOf(m.schedule, now)
			}
		}
	}
	pass := func() {
		now = now.Add(spans[r.IntN(len(spans))])
		_, err := st.FireDue(ctx, bot, now, timers.Rule)
		ok(err)
		for _, m := range all {
			switch {
			case m.gone || m.paused || m.next.IsZero() || m.next.After(now):
			case m.schedule == "":
				add(fire{of: m, due: m.next})
				m.next = time.Time{}
			default: // one slot at a time, so the model shares no Schedule.Due with the store
				s, err := timers.Parse(m.schedule)
				ok(err)
				slot := m.next
				for n := s.Next(slot, slot, loc); !n.After(now); n = s.Next(slot, slot, loc) {
					slot = n
				}
				m.next = s.Next(slot, slot, loc)
				if now.Sub(slot) <= s.Interval()/2 {
					// Fires left from before a restart give way to the slot.
					if !slices.ContainsFunc(waiting, func(w fire) bool { return w.of == m && !w.old }) {
						drop(m)
					}
					add(fire{of: m, due: slot})
				}
			}
		}
	}
	claim := func() {
		c, err := st.Claim(ctx, bot, store.KindTimer)
		ok(err)
		if c.RunID == 0 {
			if len(waiting) > 0 {
				t.Fatalf("lost: nothing to claim, %d fires should wait", len(waiting))
			}
			return
		}
		i := slices.IndexFunc(waiting, func(w fire) bool { return w.of.id == c.Timer.Timer && w.due.Equal(c.Timer.Due) })
		if i < 0 {
			t.Fatalf("claimed timer %d due %s, which should not wait", c.Timer.Timer, c.Timer.Due.In(loc))
		}
		f := waiting[i]
		f.tries++
		run, runID, waiting = &f, c.RunID, slices.Delete(waiting, i, i+1)
	}
	commit := func() {
		ok(st.CommitTimer(ctx, runID, "", &store.Said{Reply: "hi"}, store.Wrote{}, store.Meta{}))
		if run.posts() {
			briefs++
		}
		run = nil
	}
	limit := func() {
		ok(st.Defer(ctx, runID, store.Wait{Until: time.Unix(0, 0), Reason: "rate_limit"}))
		if run.posts() && !overtaken() {
			run.tries--
			waiting = append(waiting, *run)
		}
		run = nil
	}
	restart := func() {
		ok(st.Close())
		st, err = store.Open(ctx, home)
		ok(err)
		switch {
		case run == nil || !run.posts():
		case run.tries < 3:
			if !overtaken() {
				waiting = append(waiting, *run)
			}
		default: // cut off 3 times: the owner is told
			briefs++
		}
		for i := range waiting {
			waiting[i].old = true
		}
		run = nil
	}
	routine := func() {
		s := one(schedules)
		made, err := timers.Create(ctx, st, bot, api.NewRoutine{Name: fmt.Sprint("r", len(all)), Schedule: s, Prompt: "p"}, now)
		ok(err)
		all = append(all, &timer{id: made.ID, schedule: s, next: nextOf(s, now)})
	}
	followup := func() { // the store takes a follow-up only from a card
		name, at := fmt.Sprint("f", len(all)), now.Add(time.Duration(1+r.IntN(60))*time.Hour)
		told := func(store.Card) string { return "" }
		ok(st.AddMessage(ctx, bot, name, "later"))
		chat, err := st.Claim(ctx, bot, store.KindChat)
		ok(err)
		card, _, err := st.AddCard(ctx, chat.RunID, store.NewCard{Kind: api.CardFollowup, Key: name}, told)
		ok(err)
		_, _, err = st.MoveCard(ctx, bot, card.ID, api.CardPending, api.CardAnswered, "", "", told)
		ok(err)
		_, err = st.SetFollowupCard(ctx, bot, card.ID, store.NewFollowup{Name: name, Prompt: "p", At: at}, told)
		ok(err)
		ok(st.Commit(ctx, chat.RunID, "later", "ok", store.Meta{}, store.Session{}))
		live, err := st.Timers(ctx, bot)
		ok(err)
		i := slices.IndexFunc(live, func(l store.Timer) bool { return l.Name == name })
		all = append(all, &timer{id: live[i].ID, next: at})
	}
	change := func(op string) {
		if len(all) == 0 {
			return
		}
		m := all[r.IntN(len(all))]
		switch {
		case m.gone:
		case op == "delete" && m.schedule == "" && m.next.IsZero() && !left(m):
			if err := st.DeleteTimer(ctx, bot, m.id); !errors.Is(err, store.ErrFollowupOver) {
				t.Fatalf("cancel of follow-up %d, whose run ended: %v, want ErrFollowupOver", m.id, err)
			}
		case op == "delete":
			ok(st.DeleteTimer(ctx, bot, m.id))
			m.gone = true
			drop(m)
		case m.schedule == "":
		case op == "pause":
			p := !m.paused
			_, err := timers.Update(ctx, st, bot, m.id, api.UpdateRoutine{Paused: &p}, now)
			ok(err)
			if m.paused = p; p {
				drop(m)
			} else {
				m.next = nextOf(m.schedule, now)
			}
		case op == "edit":
			s := one(schedules)
			_, err := timers.Update(ctx, st, bot, m.id, api.UpdateRoutine{Schedule: &s}, now)
			ok(err)
			if s != m.schedule && !m.paused {
				m.next = nextOf(s, now)
			}
			m.schedule = s
		case op == "run now":
			now = now.Add(time.Millisecond)
			ok(st.RunNow(ctx, bot, m.id, now))
			add(fire{of: m, due: now, runNow: true})
		}
	}
	check := func() {
		live, err := st.Timers(ctx, bot)
		ok(err)
		got, want := map[int64]string{}, map[int64]string{}
		slot := func(paused bool, next time.Time) string {
			if paused {
				return "paused"
			}
			return next.In(loc).Format(time.RFC3339Nano)
		}
		for _, l := range live {
			got[l.ID] = slot(l.Paused, l.Next)
		}
		for _, m := range all {
			if !m.gone && m.schedule != "" && m.next.IsZero() {
				t.Fatalf("timer %d (%s) has no next slot", m.id, m.schedule)
			}
			if !m.gone && (m.schedule != "" || !m.next.IsZero() || left(m)) {
				want[m.id] = slot(m.paused, m.next)
			}
		}
		if !maps.Equal(got, want) {
			t.Fatalf("next slots %v, want %v", got, want)
		}
	}

	rezone(zones[0])
	for range 80 {
		op := one([]string{"pass", "pass", "pass", "claim", "claim", "routine", "followup", "pause",
			"edit", "delete", "run now", "zone", "commit", "rate limit", "restart"})
		t.Logf("%s %s: %s", now.In(loc).Format("2 Jan 15:04"), zone, op)
		switch {
		case op == "pass":
			pass()
		case op == "claim" && run == nil:
			claim()
		case op == "commit" && run != nil:
			commit()
		case op == "rate limit" && run != nil:
			limit()
		case op == "restart":
			restart()
		case op == "routine":
			routine()
		case op == "followup":
			followup()
		case op == "zone":
			if z := one(zones); z != zone {
				rezone(z)
			}
		default:
			change(op)
		}
		check()
	}
	// Every fire still waiting is there to claim, and no more.
	if run != nil {
		commit()
	}
	for len(waiting) > 0 {
		claim()
		commit()
	}
	claim()
	chat, err := st.Chat(ctx, bot, 1000)
	ok(err)
	posted := 0
	for _, msg := range chat.Messages {
		if msg.Brief != nil {
			posted++
		}
	}
	if posted != briefs {
		t.Fatalf("%d briefs, want %d", posted, briefs)
	}
}
