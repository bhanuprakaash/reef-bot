package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"testing"
	"time"
)

var (
	// _morning is 1 January 2030 08:00 UTC, and _nine that day's slot.
	_morning = time.UnixMilli(1893484800000)
	_nine    = time.UnixMilli(1893488400000)
	_later   = _nine.Add(30 * time.Minute)
	// _tomorrowNine is the slot after _nine.
	_tomorrowNine = time.UnixMilli(1893574800000)
)

type undoHome struct {
	s    *Store
	home string
	bot  int64
}

func newUndoHome(t *testing.T) *undoHome {
	t.Helper()
	h := &undoHome{home: t.TempDir()}
	h.s = open(t, h.home)
	bots, err := h.s.Bots(t.Context())
	if err != nil || len(bots) != 1 {
		t.Fatalf("Bots = %v, %v", bots, err)
	}
	h.bot = bots[0].ID
	return h
}

func (h *undoHome) restart(t *testing.T) {
	t.Helper()
	if err := h.s.Close(); err != nil {
		t.Fatal(err)
	}
	h.s = open(t, h.home)
}

func (h *undoHome) exec(t *testing.T, query string, args ...any) {
	t.Helper()
	if _, err := h.s.db.ExecContext(t.Context(), query, args...); err != nil {
		t.Fatal(err)
	}
}

func (h *undoHome) tx(t *testing.T, fn func(ctx context.Context, tx *sql.Tx) error) {
	t.Helper()
	if err := inTx(t.Context(), h.s.db, func(tx *sql.Tx) error { return fn(t.Context(), tx) }); err != nil {
		t.Fatal(err)
	}
}

func (h *undoHome) image(t *testing.T, id int64) (out string) {
	t.Helper()
	h.tx(t, func(ctx context.Context, tx *sql.Tx) (err error) {
		out, err = readImage(ctx, tx, id)
		return err
	})
	return out
}

// undo restarts the store first: an Undo comes from what was kept, whenever the owner clicks it.
// The bot keeps its zone: the next slot of every schedule here is _nine, then _tomorrowNine.
func (h *undoHome) undo(t *testing.T, before, after string, now time.Time) (why string) {
	t.Helper()
	h.restart(t)
	h.tx(t, func(ctx context.Context, tx *sql.Tx) (err error) {
		why, err = undoTimer(ctx, tx, h.bot, before, after, now, func(schedule string) (time.Time, error) {
			if schedule != "daily 09:00" {
				return time.Time{}, errors.New("next slot asked of " + schedule)
			}
			if now.Before(_nine) {
				return _nine, nil
			}
			return _tomorrowNine, nil
		})
		return err
	})
	return why
}

// rows are the table's rows with every column, whatever columns it has.
func (h *undoHome) rows(t *testing.T, table string) []map[string]any {
	t.Helper()
	rows, err := h.s.db.QueryContext(t.Context(), "SELECT * FROM "+table+" ORDER BY 1, 2")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	cols, err := rows.Columns()
	if err != nil {
		t.Fatal(err)
	}
	var out []map[string]any
	for rows.Next() {
		values, into := make([]any, len(cols)), make([]any, len(cols))
		for i := range values {
			into[i] = &values[i]
		}
		if err := rows.Scan(into...); err != nil {
			t.Fatal(err)
		}
		row := map[string]any{}
		for i, col := range cols {
			row[col] = values[i]
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func (h *undoHome) timerRows(t *testing.T) string {
	t.Helper()
	return fmt.Sprint(h.rows(t, "timers"), h.rows(t, "bookmarks"))
}

func (h *undoHome) allRows(t *testing.T) string {
	t.Helper()
	return h.timerRows(t) + fmt.Sprint(h.rows(t, "events"))
}

// routine is a routine with no column left at its default, and its two bookmarks.
func (h *undoHome) routine(t *testing.T, name string) Timer {
	t.Helper()
	r, err := h.s.CreateRoutine(t.Context(), h.bot, NewRoutine{
		Name: name, Schedule: "daily 09:00", Prompt: "Poll Slack.", Next: _nine, Skills: []string{"standup"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.s.AddMessage(t.Context(), h.bot, "m-"+name, "hi"); err != nil {
		t.Fatal(err)
	}
	h.exec(t, `UPDATE timers SET key = 'k1', after_event = (SELECT max(id) FROM events),
		created_at = 500, updated_at = 600, last_outcome = 'told', last_outcome_at = 700 WHERE id = ?`, r.ID)
	h.exec(t, `INSERT INTO bookmarks (timer_id, source, since, updated_at)
		VALUES (?, 'slack', 800, 900), (?, 'slack:eng', 810, 910)`, r.ID, r.ID)
	return r
}

func (h *undoHome) patch(t *testing.T, id int64, p RoutinePatch) {
	t.Helper()
	if _, err := h.s.UpdateRoutine(t.Context(), h.bot, id, p); err != nil {
		t.Fatal(err)
	}
}

func (h *undoHome) remove(t *testing.T, id int64) {
	t.Helper()
	if err := h.s.DeleteTimer(t.Context(), h.bot, id); err != nil {
		t.Fatal(err)
	}
}

func (h *undoHome) followup(t *testing.T, at time.Time) (id int64) {
	t.Helper()
	h.tx(t, func(ctx context.Context, tx *sql.Tx) error {
		f, err := insertFollowup(ctx, tx, h.bot, NewFollowup{Name: "Check in", Prompt: "Ask Ravi.", At: at})
		id = f.ID
		return err
	})
	return id
}

func (h *undoHome) fire(t *testing.T, now time.Time) {
	t.Helper()
	_, err := h.s.FireDue(t.Context(), h.bot, now, func(t Timer, _ string, _ time.Time) (Due, error) {
		return Due{Slot: t.Next, Fire: true}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func ptr[T any](v T) *T { return &v }

func TestUndoTimer_image(t *testing.T) {
	t.Parallel()
	t.Run("home.14 an image holds every column of a timer and of its bookmarks", func(t *testing.T) {
		t.Parallel()
		h := newUndoHome(t)
		r := h.routine(t, "Poll")
		var image map[string]any
		if err := json.Unmarshal([]byte(h.image(t, r.ID)), &image); err != nil {
			t.Fatal(err)
		}
		marks, ok := image["bookmarks"].([]any)
		if !ok || len(marks) != 2 {
			t.Fatalf("bookmarks %v, want 2", image["bookmarks"])
		}
		mark, ok := marks[0].(map[string]any)
		if !ok {
			t.Fatalf("bookmark %v", marks[0])
		}
		delete(image, "bookmarks")
		for table, kept := range map[string]map[string]any{"timers": image, "bookmarks": mark} {
			got, want := slices.Sorted(maps.Keys(kept)), slices.Sorted(maps.Keys(h.rows(t, table)[0]))
			if !slices.Equal(got, want) {
				t.Errorf("%s: image holds %v, the table has %v", table, got, want)
			}
		}
	})
}

func TestUndoTimer_routine(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name   string
		change func(t *testing.T, h *undoHome, id int64)
	}{
		{"a changed routine", func(t *testing.T, h *undoHome, id int64) {
			h.patch(t, id, RoutinePatch{Prompt: ptr("Poll GitHub."), Schedule: ptr("every 30m"),
				Skills: ptr([]string{}), Next: ptr(_later)})
		}},
		{"a renamed routine", func(t *testing.T, h *undoHome, id int64) {
			h.patch(t, id, RoutinePatch{Name: ptr("Digest")})
		}},
		{"a paused routine", func(t *testing.T, h *undoHome, id int64) {
			h.patch(t, id, RoutinePatch{Paused: ptr(true)})
		}},
		{"a removed routine", func(t *testing.T, h *undoHome, id int64) { h.remove(t, id) }},
	} {
		t.Run("home.14 undoing "+tt.name+" leaves its row and bookmarks as they were", func(t *testing.T) {
			t.Parallel()
			h := newUndoHome(t)
			r := h.routine(t, "Poll")
			want, before := h.timerRows(t), h.image(t, r.ID)
			tt.change(t, h, r.ID)
			if why := h.undo(t, before, h.image(t, r.ID), _morning); why != "" {
				t.Fatalf("refused: %s", why)
			}
			if got := h.timerRows(t); got != want {
				t.Errorf("rows\n%s\nwant\n%s", got, want)
			}
		})
	}

	t.Run("timers.33 an Undo after a new zone puts a wall-time routine on its next slot there, and every Nm on the slot it had", func(t *testing.T) {
		t.Parallel()
		// What the new zone makes the next slot of a wall time.
		moved := _nine.Add(5 * time.Hour)
		for _, tt := range []struct {
			schedule string
			want     time.Time
		}{{"daily 09:00", moved}, {"weekdays 09:00", moved}, {"fridays 09:00", moved}, {"every 30m", _nine}} {
			for _, change := range []func(*undoHome, *testing.T, int64){
				(*undoHome).remove,
				func(h *undoHome, t *testing.T, id int64) { h.patch(t, id, RoutinePatch{Paused: ptr(true)}) },
			} {
				h := newUndoHome(t)
				r, err := h.s.CreateRoutine(t.Context(), h.bot, NewRoutine{
					Name: "Poll", Schedule: tt.schedule, Prompt: "Poll Slack.", Next: _nine})
				if err != nil {
					t.Fatal(err)
				}
				before := h.image(t, r.ID)
				change(h, t, r.ID)
				after := h.image(t, r.ID)
				h.tx(t, func(ctx context.Context, tx *sql.Tx) error {
					why, err := undoTimer(ctx, tx, h.bot, before, after, _morning,
						func(string) (time.Time, error) { return moved, nil })
					if why != "" {
						t.Fatalf("refused: %s", why)
					}
					return err
				})
				got, err := h.s.Routine(t.Context(), h.bot, "Poll")
				if err != nil {
					t.Fatal(err)
				}
				if !got.Next.Equal(tt.want) {
					t.Errorf("%s: next slot %d, want %d", tt.schedule, got.Next.UnixMilli(), tt.want.UnixMilli())
				}
			}
		}
	})

	t.Run("home.14 undoing an added routine leaves no row of it", func(t *testing.T) {
		t.Parallel()
		h := newUndoHome(t)
		h.routine(t, "Other")
		want := h.timerRows(t)
		r := h.routine(t, "Poll")
		if why := h.undo(t, "", h.image(t, r.ID), _morning); why != "" {
			t.Fatalf("refused: %s", why)
		}
		if got := h.timerRows(t); got != want {
			t.Errorf("rows\n%s\nwant\n%s", got, want)
		}
	})
}

func TestUndoTimer_queuedAndRead(t *testing.T) {
	t.Parallel()
	t.Run("home.15 undoing a change keeps its queued fire and what its runs have read since", func(t *testing.T) {
		t.Parallel()
		h := newUndoHome(t)
		r := h.routine(t, "Poll")
		before := h.image(t, r.ID)
		h.patch(t, r.ID, RoutinePatch{Prompt: ptr("Poll GitHub.")})
		after := h.image(t, r.ID)
		h.exec(t, "UPDATE bookmarks SET since = 5000 WHERE source = 'slack'")
		h.exec(t, "UPDATE timers SET last_outcome = 'quiet', last_outcome_at = 6000")
		if err := h.s.RunNow(t.Context(), h.bot, r.ID, _morning); err != nil {
			t.Fatal(err)
		}
		if why := h.undo(t, before, after, _morning); why != "" {
			t.Fatalf("refused: %s", why)
		}
		if n := queuedFires(t, h.s, h.bot); n != 1 {
			t.Errorf("%d fires queued, want 1", n)
		}
		if c, err := h.s.Claim(t.Context(), h.bot, KindTimer); err != nil || c.Timer == nil || c.Timer.Prompt != "Poll Slack." {
			t.Errorf("claimed %+v, %v; want the fire, with the prompt the undo put back", c.Timer, err)
		}
		got, err := h.s.Timer(t.Context(), h.bot, r.ID)
		if err != nil {
			t.Fatal(err)
		}
		marks, err := h.s.Bookmarks(t.Context(), r.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.Prompt != "Poll Slack." || got.LastOutcome != "quiet" || got.LastOutcomeAt.UnixMilli() != 6000 ||
			marks["slack"].UnixMilli() != 5000 {
			t.Errorf("prompt %q, outcome %q at %d, slack read to %d", got.Prompt, got.LastOutcome,
				got.LastOutcomeAt.UnixMilli(), marks["slack"].UnixMilli())
		}
	})

	t.Run("home.15 undoing a resume pauses the routine and drops its queued fire", func(t *testing.T) {
		t.Parallel()
		h := newUndoHome(t)
		r := h.routine(t, "Poll")
		h.patch(t, r.ID, RoutinePatch{Paused: ptr(true)})
		before := h.image(t, r.ID)
		h.patch(t, r.ID, RoutinePatch{Paused: ptr(false), Next: &_morning})
		after := h.image(t, r.ID)
		if err := h.s.RunNow(t.Context(), h.bot, r.ID, _morning); err != nil {
			t.Fatal(err)
		}
		if why := h.undo(t, before, after, _morning); why != "" {
			t.Fatalf("refused: %s", why)
		}
		if n := queuedFires(t, h.s, h.bot); n != 0 {
			t.Errorf("%d fires queued, want 0", n)
		}
	})
}

func TestUndoTimer_passedSlot(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name   string
		change func(t *testing.T, h *undoHome, id int64)
	}{
		{"a changed routine", func(t *testing.T, h *undoHome, id int64) {
			h.patch(t, id, RoutinePatch{Prompt: ptr("Poll GitHub.")})
		}},
		{"a removed routine", func(t *testing.T, h *undoHome, id int64) { h.remove(t, id) }},
	} {
		t.Run("home.16 "+tt.name+" whose slot passed meanwhile takes the next one", func(t *testing.T) {
			t.Parallel()
			h := newUndoHome(t)
			r := h.routine(t, "Poll")
			before := h.image(t, r.ID)
			tt.change(t, h, r.ID)
			if why := h.undo(t, before, h.image(t, r.ID), _later); why != "" {
				t.Fatalf("refused: %s", why)
			}
			got, err := h.s.Routine(t.Context(), h.bot, "Poll")
			if err != nil {
				t.Fatal(err)
			}
			if got.Next.UnixMilli() != 1893574800000 {
				t.Errorf("next slot %d, want 1893574800000", got.Next.UnixMilli())
			}
		})
	}

	t.Run("home.16 a routine paused with no slot gets none", func(t *testing.T) {
		t.Parallel()
		h := newUndoHome(t)
		r, err := h.s.CreateRoutine(t.Context(), h.bot, NewRoutine{
			Name: "Poll", Schedule: "daily 09:00", Prompt: "Poll Slack.", Paused: true})
		if err != nil {
			t.Fatal(err)
		}
		want, before := h.timerRows(t), h.image(t, r.ID)
		h.remove(t, r.ID)
		if why := h.undo(t, before, "", _later); why != "" {
			t.Fatalf("refused: %s", why)
		}
		if got := h.timerRows(t); got != want {
			t.Errorf("rows\n%s\nwant\n%s", got, want)
		}
	})
}

func TestUndoTimer_refused(t *testing.T) {
	t.Parallel()
	// Each makes a change, then what gets in the way of undoing it.
	for _, tt := range []struct {
		name string
		make func(t *testing.T, h *undoHome) (before, after string)
		why  string
	}{
		{"a routine changed again", func(t *testing.T, h *undoHome) (string, string) {
			r := h.routine(t, "Poll")
			before := h.image(t, r.ID)
			h.patch(t, r.ID, RoutinePatch{Prompt: ptr("Poll GitHub.")})
			after := h.image(t, r.ID)
			h.patch(t, r.ID, RoutinePatch{Schedule: ptr("every 30m")})
			return before, after
		}, "it was changed since"},
		{"an added routine changed again", func(t *testing.T, h *undoHome) (string, string) {
			r := h.routine(t, "Poll")
			after := h.image(t, r.ID)
			h.patch(t, r.ID, RoutinePatch{Skills: ptr([]string{"triage"})})
			return "", after
		}, "it was changed since"},
		{"a changed routine deleted", func(t *testing.T, h *undoHome) (string, string) {
			r := h.routine(t, "Poll")
			before := h.image(t, r.ID)
			h.patch(t, r.ID, RoutinePatch{Prompt: ptr("Poll GitHub.")})
			after := h.image(t, r.ID)
			h.remove(t, r.ID)
			return before, after
		}, "it was deleted since"},
		{"an added routine deleted and made again", func(t *testing.T, h *undoHome) (string, string) {
			r := h.routine(t, "Poll")
			after := h.image(t, r.ID)
			h.remove(t, r.ID)
			if _, err := h.s.CreateRoutine(t.Context(), h.bot, NewRoutine{
				Name: "Poll", Schedule: "daily 09:00", Prompt: "Poll Slack.", Next: _nine,
				Skills: []string{"standup"}}); err != nil {
				t.Fatal(err)
			}
			return "", after
		}, "it was deleted since"},
		{"a renamed routine whose name is taken", func(t *testing.T, h *undoHome) (string, string) {
			r := h.routine(t, "Poll")
			before := h.image(t, r.ID)
			h.patch(t, r.ID, RoutinePatch{Name: ptr("Digest")})
			after := h.image(t, r.ID)
			h.routine(t, "poll")
			return before, after
		}, "another routine has its name now"},
		{"a removed routine whose name is taken", func(t *testing.T, h *undoHome) (string, string) {
			r := h.routine(t, "Poll")
			before := h.image(t, r.ID)
			h.remove(t, r.ID)
			h.routine(t, "poll")
			return before, ""
		}, "another routine has its name now"},
	} {
		t.Run("home.17 undoing "+tt.name+" is refused and writes nothing", func(t *testing.T) {
			t.Parallel()
			h := newUndoHome(t)
			before, after := tt.make(t, h)
			want := h.allRows(t)
			if why := h.undo(t, before, after, _morning); why != tt.why {
				t.Errorf("why %q, want %q", why, tt.why)
			}
			if got := h.allRows(t); got != want {
				t.Errorf("rows\n%s\nwant\n%s", got, want)
			}
		})
	}
}

func TestUndoTimer_idTaken(t *testing.T) {
	t.Parallel()
	t.Run("home.18 a removed routine whose id is taken comes back under a new one", func(t *testing.T) {
		t.Parallel()
		h := newUndoHome(t)
		r := h.routine(t, "Poll")
		row, marks, before := h.rows(t, "timers")[0], h.rows(t, "bookmarks"), h.image(t, r.ID)
		h.remove(t, r.ID)
		other := h.routine(t, "Digest")
		if other.ID != r.ID {
			t.Fatalf("the new routine has id %d, want the removed one's %d", other.ID, r.ID)
		}
		others, otherMarks := h.rows(t, "timers")[0], h.rows(t, "bookmarks")
		if why := h.undo(t, before, "", _morning); why != "" {
			t.Fatalf("refused: %s", why)
		}
		back, err := h.s.Routine(t.Context(), h.bot, "Poll")
		if err != nil {
			t.Fatal(err)
		}
		row["id"] = back.ID
		for _, m := range marks {
			m["timer_id"] = back.ID
		}
		want := fmt.Sprint([]map[string]any{others, row}, append(otherMarks, marks...))
		if got := h.timerRows(t); got != want {
			t.Errorf("rows\n%s\nwant\n%s", got, want)
		}
	})
}

func TestUndoTimer_followup(t *testing.T) {
	t.Parallel()
	t.Run("home.19 undoing a pending follow-up leaves no row of it", func(t *testing.T) {
		t.Parallel()
		h := newUndoHome(t)
		h.routine(t, "Poll")
		want := h.timerRows(t)
		id := h.followup(t, _nine)
		if why := h.undo(t, "", h.image(t, id), _morning); why != "" {
			t.Fatalf("refused: %s", why)
		}
		if got := h.timerRows(t); got != want {
			t.Errorf("rows\n%s\nwant\n%s", got, want)
		}
	})

	t.Run("home.19 undoing a queued follow-up drops its fire too", func(t *testing.T) {
		t.Parallel()
		h := newUndoHome(t)
		id := h.followup(t, time.Now())
		after := h.image(t, id)
		h.fire(t, time.Now())
		if why := h.undo(t, "", after, time.Now()); why != "" {
			t.Fatalf("refused: %s", why)
		}
		if got := h.rows(t, "timers"); len(got) != 0 {
			t.Errorf("timers %v, want none", got)
		}
		if c, err := h.s.Claim(t.Context(), h.bot, KindTimer); err != nil || c.RunID != 0 {
			t.Errorf("Claim = run %d, %v; want nothing to run", c.RunID, err)
		}
	})

	t.Run("home.19 undoing a follow-up while it runs deletes its row, and it posts nothing", func(t *testing.T) {
		t.Parallel()
		h := newUndoHome(t)
		id := h.followup(t, time.Now())
		after := h.image(t, id)
		h.fire(t, time.Now())
		c, err := h.s.Claim(t.Context(), h.bot, KindTimer)
		if err != nil || c.RunID == 0 {
			t.Fatalf("Claim = run %d, %v", c.RunID, err)
		}
		h.tx(t, func(ctx context.Context, tx *sql.Tx) error { // not h.undo, whose restart ends the run
			why, err := undoTimer(ctx, tx, h.bot, "", after, time.Now(), nil)
			if why != "" {
				t.Errorf("refused: %s", why)
			}
			return err
		})
		if err := h.s.CommitTimer(t.Context(), c.RunID, "", &Said{Reply: "Hi."}, Wrote{}, Meta{}); err != nil {
			t.Fatal(err)
		}
		if rows, sent := h.rows(t, "timers"), h.rows(t, "outbox"); len(rows) != 0 || len(sent) != 0 {
			t.Errorf("timers %v, outbox %v, want none", rows, sent)
		}
	})

	t.Run("home.19 a follow-up that gets the id of a deleted routine that fired has not run", func(t *testing.T) {
		t.Parallel()
		h := newUndoHome(t)
		r, err := h.s.CreateRoutine(t.Context(), h.bot, NewRoutine{
			Name: "Poll", Schedule: "every 30m", Prompt: "Poll Slack.", Next: time.Now().Add(-2 * time.Minute)})
		if err != nil {
			t.Fatal(err)
		}
		h.fire(t, time.Now().Add(-time.Minute))
		h.remove(t, r.ID)
		id := h.followup(t, _nine)
		if id != r.ID {
			t.Fatalf("the follow-up has id %d, want the routine's %d", id, r.ID)
		}
		if why := h.undo(t, "", h.image(t, id), _morning); why != "" {
			t.Errorf("refused: %s", why)
		}
	})

	for _, tt := range []struct {
		name string
		then func(t *testing.T, h *undoHome, id int64)
		why  string
	}{
		{"that ran", func(t *testing.T, h *undoHome, _ int64) {
			h.fire(t, time.Now())
			c, err := h.s.Claim(t.Context(), h.bot, KindTimer)
			if err != nil || c.RunID == 0 {
				t.Fatalf("Claim = run %d, %v", c.RunID, err)
			}
			if err := h.s.CommitTimer(t.Context(), c.RunID, "", nil, Wrote{}, Meta{}); err != nil {
				t.Fatal(err)
			}
		}, "it already ran"},
		{"that was cancelled", func(t *testing.T, h *undoHome, id int64) { h.remove(t, id) },
			"it was cancelled since"},
		{"cancelled while it ran", func(t *testing.T, h *undoHome, id int64) {
			h.fire(t, time.Now())
			c, err := h.s.Claim(t.Context(), h.bot, KindTimer)
			if err != nil || c.RunID == 0 {
				t.Fatalf("Claim = run %d, %v", c.RunID, err)
			}
			h.remove(t, id)
			if err := h.s.CommitTimer(t.Context(), c.RunID, "", nil, Wrote{}, Meta{}); err != nil {
				t.Fatal(err)
			}
		}, "it was cancelled since"},
		{"cancelled while its fire waited", func(t *testing.T, h *undoHome, id int64) {
			h.fire(t, time.Now())
			h.remove(t, id)
		}, "it was cancelled since"},
	} {
		t.Run("home.20 undoing a follow-up "+tt.name+" is refused and writes nothing", func(t *testing.T) {
			t.Parallel()
			h := newUndoHome(t)
			id := h.followup(t, time.Now())
			after := h.image(t, id)
			tt.then(t, h, id)
			want := h.allRows(t)
			if why := h.undo(t, "", after, time.Now()); why != tt.why {
				t.Errorf("why %q, want %q", why, tt.why)
			}
			if got := h.allRows(t); got != want {
				t.Errorf("rows\n%s\nwant\n%s", got, want)
			}
		})
	}
}

func TestUndoTimer_openRun(t *testing.T) {
	t.Parallel()
	// made is a routine with its own creation time, which tells apart the routines that share an id.
	made := func(t *testing.T, h *undoHome, name string, created int64) int64 {
		t.Helper()
		r, err := h.s.CreateRoutine(t.Context(), h.bot, NewRoutine{
			Name: name, Schedule: "daily 09:00", Prompt: "Poll Slack.", Next: _nine})
		if err != nil {
			t.Fatal(err)
		}
		h.exec(t, "UPDATE timers SET created_at = ? WHERE id = ?", created, r.ID)
		return r.ID
	}
	run := func(t *testing.T, h *undoHome, id int64) int64 {
		t.Helper()
		if err := h.s.RunNow(t.Context(), h.bot, id, time.Now()); err != nil {
			t.Fatal(err)
		}
		c, err := h.s.Claim(t.Context(), h.bot, KindTimer)
		if err != nil || c.RunID == 0 {
			t.Fatalf("Claim = run %d, %v", c.RunID, err)
		}
		return c.RunID
	}
	remove := func(t *testing.T, h *undoHome, id int64) (before string) {
		t.Helper()
		before = h.image(t, id)
		h.remove(t, id)
		return before
	}
	// undo does not restart the store, as h.undo does: that would end the open run.
	undo := func(t *testing.T, h *undoHome, before string) {
		t.Helper()
		h.tx(t, func(ctx context.Context, tx *sql.Tx) error {
			why, err := undoTimer(ctx, tx, h.bot, before, "", _morning,
				func(string) (time.Time, error) { return _nine, nil })
			if why != "" {
				t.Fatalf("refused: %s", why)
			}
			return err
		})
	}
	for _, tt := range []struct {
		name string
		// play returns the open run, and the name of the routine its last Undo put back.
		play   func(t *testing.T, h *undoHome) (runID int64, back string)
		briefs int
	}{
		{"a run still going posts once an Undo puts its routine back", func(t *testing.T, h *undoHome) (int64, string) {
			id := made(t, h, "Poll", 500)
			open := run(t, h, id)
			undo(t, h, remove(t, h, id))
			return open, "Poll"
		}, 1},
		{"a run stays silent when its routine comes back under a new id", func(t *testing.T, h *undoHome) (int64, string) {
			id := made(t, h, "Poll", 500)
			open := run(t, h, id)
			before := remove(t, h, id)
			made(t, h, "Digest", 600)
			undo(t, h, before)
			return open, "Poll"
		}, 0},
		{"a deleted routine's run stays silent when a later owner of its id is put back", func(t *testing.T, h *undoHome) (int64, string) {
			id := made(t, h, "Poll", 500)
			open := run(t, h, id)
			h.remove(t, id)
			undo(t, h, remove(t, h, made(t, h, "Digest", 600)))
			return open, "Digest"
		}, 0},
		{"a deleted routine's run stays silent when an earlier owner of its id is put back", func(t *testing.T, h *undoHome) (int64, string) {
			before := remove(t, h, made(t, h, "Poll", 500))
			id := made(t, h, "Digest", 600)
			open := run(t, h, id)
			h.remove(t, id)
			undo(t, h, before)
			return open, "Poll"
		}, 0},
	} {
		t.Run("briefs.36 "+tt.name, func(t *testing.T) {
			t.Parallel()
			h := newUndoHome(t)
			runID, back := tt.play(t, h)
			if err := h.s.CommitTimer(t.Context(), runID, "", &Said{Reply: "News."}, Wrote{}, Meta{}); err != nil {
				t.Fatal(err)
			}
			var briefs int
			err := h.s.db.QueryRowContext(t.Context(), "SELECT count(*) FROM outbox WHERE run_id = ?", runID).
				Scan(&briefs)
			if err != nil {
				t.Fatal(err)
			}
			got, err := h.s.Routine(t.Context(), h.bot, back)
			if err != nil {
				t.Fatal(err)
			}
			outcome := map[int]string{0: "", 1: "told"}[tt.briefs]
			if briefs != tt.briefs || got.LastOutcome != outcome {
				t.Errorf("%d briefs, outcome %q; want %d, %q", briefs, got.LastOutcome, tt.briefs, outcome)
			}
		})
	}
}
