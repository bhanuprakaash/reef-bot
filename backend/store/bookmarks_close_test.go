package store

import (
	"slices"
	"testing"
	"time"
)

// bench is a store with one bot, and the chat run that closes an item.
type bench struct {
	*Store
	bot, chat int64
}

func (b bench) claim(t *testing.T, kind string) int64 {
	t.Helper()
	c, err := b.Claim(t.Context(), b.bot, kind)
	if err != nil || c.RunID == 0 {
		t.Fatalf("Claim = %+v, %v", c, err)
	}
	return c.RunID
}

func (b bench) commit(t *testing.T, run int64, items ...Item) {
	t.Helper()
	if err := b.CommitTimer(t.Context(), run, "", nil, Wrote{Items: items}, Meta{}); err != nil {
		t.Fatal(err)
	}
}

// ledger is each item's status and summary.
func (b bench) ledger(t *testing.T) []string {
	t.Helper()
	rows, err := b.db.QueryContext(t.Context(), "SELECT status || ' ' || summary FROM ledger ORDER BY rowid")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var all []string
	for rows.Next() {
		var l string
		if err := rows.Scan(&l); err != nil {
			t.Fatal(err)
		}
		all = append(all, l)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return all
}

func TestCloseItem(t *testing.T) {
	t.Parallel()
	const (
		minute = "slack:C_ENG:2026-12-24T10:10"
		stamp  = "slack:C_ENG:1798107005.000100"
	)
	now := time.Now()
	// waiting has the item open and the chat run that will close it, with two routine fires queued.
	waiting := func(t *testing.T, id string) bench {
		t.Helper()
		s, bot := openBot(t)
		for _, n := range []string{"First", "Second", "Third"} {
			if _, err := s.CreateRoutine(t.Context(), bot, NewRoutine{Name: n, Schedule: "every 30m", Prompt: "Go.", Next: now.Add(-time.Minute)}); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := s.FireDue(t.Context(), bot, now, every30); err != nil {
			t.Fatal(err)
		}
		b := bench{Store: s, bot: bot}
		b.commit(t, b.claim(t, KindTimer), Item{ID: id, Summary: "Lena waits", Status: "open"})
		if err := s.AddMessage(t.Context(), bot, "m1", "I sent it"); err != nil {
			t.Fatal(err)
		}
		b.chat = b.claim(t, KindChat)
		return b
	}
	closeIt := func(t *testing.T, b bench, id, line string) bool {
		t.Helper()
		closed, err := b.CloseItem(t.Context(), b.chat, b.bot, Item{ID: id, Summary: line})
		if err != nil {
			t.Fatal(err)
		}
		return closed
	}

	for _, c := range []struct{ name, open, report string }{
		{"under its id", stamp, stamp},
		{"under the other form of its Slack id", minute, stamp},
	} {
		t.Run("briefs.43 a routine that was running when the chat closed an item can't report it open again, "+c.name, func(t *testing.T) {
			t.Parallel()
			if c.open != c.report && !SameSlackItem(c.open, c.report) {
				t.Fatalf("%s and %s are two items", c.open, c.report)
			}
			b := waiting(t, c.open)
			running := b.claim(t, KindTimer)
			if !closeIt(t, b, c.open, "Invoice. You said it's sent.") {
				t.Fatal("the open item was not closed")
			}
			b.commit(t, running, Item{ID: c.report, Summary: "Lena still waits", Status: "open"})
			if got, want := b.ledger(t), []string{"resolved Invoice. You said it's sent."}; !slices.Equal(got, want) {
				t.Errorf("ledger %q, want %q", got, want)
			}
			// Times are kept to the millisecond, and a run that starts in the close's own counts as running.
			time.Sleep(2 * time.Millisecond)
			b.commit(t, b.claim(t, KindTimer), Item{ID: c.open, Summary: "Lena asks again", Status: "open"})
			if got, want := b.ledger(t), []string{"open Lena asks again"}; !slices.Equal(got, want) {
				t.Errorf("after a later routine's news the ledger is %q, want %q", got, want)
			}
		})
	}

	t.Run("briefs.43 an item a routine closed first is not closed again by the chat", func(t *testing.T) {
		t.Parallel()
		b := waiting(t, stamp)
		b.commit(t, b.claim(t, KindTimer), Item{ID: stamp, Summary: "She has it", Status: "resolved"})
		if closeIt(t, b, stamp, "Invoice. You said it's sent.") {
			t.Error("the chat closed it a second time")
		}
		if got, want := b.ledger(t), []string{"resolved She has it"}; !slices.Equal(got, want) {
			t.Errorf("ledger %q, want %q", got, want)
		}
		if got, err := b.ClosedFor(t.Context(), b.chat); err != nil || len(got) != 0 {
			t.Errorf("notices %q, %v, want none", got, err)
		}
	})

	t.Run("briefs.43 a message that is put back after its run closed an item still names what was closed", func(t *testing.T) {
		t.Parallel()
		b := waiting(t, stamp)
		closeIt(t, b, stamp, "Invoice. You said it's sent.")
		if err := b.Defer(t.Context(), b.chat, Wait{Until: time.Now().Add(-time.Second)}); err != nil {
			t.Fatal(err)
		}
		again := b.claim(t, KindChat)
		got, err := b.ClosedFor(t.Context(), again)
		if want := []string{"Invoice. You said it's sent."}; err != nil || !slices.Equal(got, want) {
			t.Errorf("closed for the message: %q, %v, want %q", got, err, want)
		}
	})

	t.Run("briefs.43 an item whose line can't be saved stays open", func(t *testing.T) {
		t.Parallel()
		b := waiting(t, stamp)
		if closed, err := b.CloseItem(t.Context(), b.chat+1, b.bot, Item{ID: stamp, Summary: "Invoice."}); closed || err == nil {
			t.Errorf("CloseItem = %v, %v, want an error", closed, err)
		}
		if got, want := b.ledger(t), []string{"open Lena waits"}; !slices.Equal(got, want) {
			t.Errorf("ledger %q, want %q", got, want)
		}
	})
}
