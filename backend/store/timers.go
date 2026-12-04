package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"reefbot/api"
)

// _timerColumns are the columns every timer read selects, in scan order.
const _timerColumns = `id, bot_id, kind, name, prompt, schedule, paused, next_run_at`

var (
	// ErrNoTimer is returned for a timer id that is not the bot's, or not of the kind asked.
	ErrNoTimer = errors.New("no such timer")
	// ErrRoutineName is returned when the bot already has a routine of that name, in any case.
	ErrRoutineName = errors.New("the bot already has a routine of that name")
)

// Timer is a routine or a follow-up.
type Timer struct {
	ID       int64
	Bot      int64
	Kind     string // api.TimerRoutine or api.TimerFollowup
	Name     string
	Prompt   string
	Schedule string // "" for a follow-up
	Paused   bool
	Next     time.Time // its next slot; zero for a follow-up that fired or was cancelled
}

// Fire is what a due timer says to its bot, as the payload of its `timer` event and as a timer run
// takes it.
type Fire struct {
	Timer  int64     `json:"timer"`
	Kind   string    `json:"kind"`
	Name   string    `json:"name"`
	Prompt string    `json:"prompt"`
	Due    time.Time `json:"due"`   // the slot it was due
	Fired  time.Time `json:"fired"` // when reefd fired it
}

// Brief is the brief of this fire's run: what the run said, when its slot was due and when it fired.
func (f Fire) Brief(said Said) Brief {
	return Brief{
		Timer: f.Timer, Kind: f.Kind, Due: f.Due, Fired: f.Fired,
		Failed: append([]string{}, said.Failed...), Half: append([]string{}, said.Half...),
		Error: said.Error,
	}
}

// Due is what a timer's rule decides when its slot has come: Slot is the slot to fire, Fire is false
// to skip it, and Next is the timer's next slot, zero for none.
type Due struct {
	Slot time.Time
	Fire bool
	Next time.Time
}

// Fired is what a pass over a bot's due timers found.
type Fired struct {
	Moved     bool // a timer's next slot changed
	Scheduled bool // the bot has a timer that will come due
}

// NewRoutine is a routine to store. Next is its first slot, zero when it is made paused.
type NewRoutine struct {
	Name     string
	Schedule string
	Prompt   string
	Paused   bool
	Next     time.Time
}

// RoutinePatch is a partial update of a routine: nil fields stay. Next, when set, is its new next
// slot: the caller sets it when the schedule changed or the routine is unpaused.
type RoutinePatch struct {
	Name     *string
	Schedule *string
	Prompt   *string
	Paused   *bool
	Next     *time.Time
}

// Label is how the chat names a timer run: `Routine "name"` or `Follow-up "name"`.
func Label(kind, name string) string {
	title := "Routine"
	if kind == api.TimerFollowup {
		title = "Follow-up"
	}
	return title + ` "` + name + `"`
}

// Timezone returns the bot's time zone. ErrNoBot when there is no such bot.
func (s *Store) Timezone(ctx context.Context, botID int64) (string, error) {
	var zone string
	err := s.db.QueryRowContext(ctx, "SELECT timezone FROM bots WHERE id = ?", botID).Scan(&zone)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return "", ErrNoBot
	case err != nil:
		return "", fmt.Errorf("read time zone: %w", err)
	}
	return zone, nil
}

// Timer returns the bot's timer. ErrNoTimer when it has none by this id.
func (s *Store) Timer(ctx context.Context, botID, id int64) (Timer, error) {
	var t Timer
	err := inTx(ctx, s.db, func(tx *sql.Tx) error {
		found, err := timers(ctx, tx, "WHERE bot_id = ? AND id = ?", botID, id)
		if err != nil {
			return err
		}
		if len(found) == 0 {
			return ErrNoTimer
		}
		t = found[0]
		return nil
	})
	return t, err
}

// CreateRoutine stores a routine. ErrRoutineName when the bot has one of that name.
func (s *Store) CreateRoutine(ctx context.Context, botID int64, n NewRoutine) (Timer, error) {
	var t Timer
	err := inTx(ctx, s.db, func(tx *sql.Tx) error {
		if err := checkName(ctx, tx, botID, 0, n.Name); err != nil {
			return err
		}
		now := nowMs()
		res, err := tx.ExecContext(ctx, `INSERT INTO timers (bot_id, kind, name, prompt, schedule,
			paused, next_run_at, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			botID, api.TimerRoutine, n.Name, n.Prompt, n.Schedule, n.Paused, nullMs(n.Next), now, now)
		if err != nil {
			return fmt.Errorf("create routine: %w", err)
		}
		id, err := res.LastInsertId()
		if err != nil {
			return fmt.Errorf("create routine: %w", err)
		}
		made, err := timers(ctx, tx, "WHERE id = ?", id)
		if err != nil {
			return err
		}
		t = made[0]
		return nil
	})
	return t, err
}

// UpdateRoutine applies the patch to the bot's routine and returns it. ErrNoTimer when the bot has
// no routine by this id, ErrRoutineName when the new name is another routine's.
func (s *Store) UpdateRoutine(ctx context.Context, botID, id int64, p RoutinePatch) (Timer, error) {
	var t Timer
	err := inTx(ctx, s.db, func(tx *sql.Tx) error {
		if p.Name != nil {
			if err := checkName(ctx, tx, botID, id, *p.Name); err != nil {
				return err
			}
		}
		var next *int64
		if p.Next != nil {
			ms := p.Next.UnixMilli()
			next = &ms
		}
		res, err := tx.ExecContext(ctx, `UPDATE timers SET name = COALESCE(?, name),
			schedule = COALESCE(?, schedule), prompt = COALESCE(?, prompt),
			paused = COALESCE(?, paused), next_run_at = COALESCE(?, next_run_at), updated_at = ?
			WHERE bot_id = ? AND id = ? AND kind = ?`,
			p.Name, p.Schedule, p.Prompt, p.Paused, next, nowMs(), botID, id, api.TimerRoutine)
		if err != nil {
			return fmt.Errorf("update routine: %w", err)
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			return errors.Join(ErrNoTimer, err)
		}
		found, err := timers(ctx, tx, "WHERE id = ?", id)
		if err != nil {
			return err
		}
		t = found[0]
		return nil
	})
	return t, err
}

// DeleteTimer removes the bot's routine, or cancels its follow-up: it keeps its row and has no next
// slot. ErrNoTimer when the bot has none by this id.
func (s *Store) DeleteTimer(ctx context.Context, botID, id int64) error {
	return inTx(ctx, s.db, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM timers
			WHERE bot_id = ? AND id = ? AND kind = ?`, botID, id, api.TimerRoutine)
		if err != nil {
			return fmt.Errorf("delete routine: %w", err)
		}
		if n, err := res.RowsAffected(); err != nil || n > 0 {
			return err
		}
		res, err = tx.ExecContext(ctx, `UPDATE timers SET next_run_at = NULL, updated_at = ?
			WHERE bot_id = ? AND id = ? AND kind = ?`, nowMs(), botID, id, api.TimerFollowup)
		if err != nil {
			return fmt.Errorf("cancel follow-up: %w", err)
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			return errors.Join(ErrNoTimer, err)
		}
		return nil
	})
}

// RunNow makes the bot's routine come due at once: a timer event that its bot claims next, with the
// routine's next slot unchanged. ErrNoTimer when the bot has no routine by this id.
func (s *Store) RunNow(ctx context.Context, botID, id int64, now time.Time) error {
	return inTx(ctx, s.db, func(tx *sql.Tx) error {
		found, err := timers(ctx, tx, "WHERE bot_id = ? AND id = ? AND kind = ?", botID, id,
			api.TimerRoutine)
		if err != nil {
			return err
		}
		if len(found) == 0 {
			return ErrNoTimer
		}
		t := found[0]
		return addFire(ctx, tx, t, strconv.FormatInt(t.ID, 10)+":now:"+strconv.FormatInt(now.UnixMilli(), 10),
			now, now)
	})
}

// FireDue turns the bot's due timers (not paused, next slot at or before now) into timer events and
// moves each on, in one transaction. rule decides each, in the bot's zone. A slot that already has
// its event makes no second one.
func (s *Store) FireDue(ctx context.Context, botID int64, now time.Time,
	rule func(t Timer, zone string, now time.Time) (Due, error)) (Fired, error) {
	var f Fired
	err := inTx(ctx, s.db, func(tx *sql.Tx) error {
		var zone string
		err := tx.QueryRowContext(ctx, "SELECT timezone FROM bots WHERE id = ?", botID).Scan(&zone)
		if err != nil {
			return fmt.Errorf("read time zone: %w", err)
		}
		due, err := timers(ctx, tx, `WHERE bot_id = ? AND paused = 0 AND next_run_at <= ?
			ORDER BY next_run_at`, botID, now.UnixMilli())
		if err != nil {
			return err
		}
		for _, t := range due {
			d, err := rule(t, zone, now)
			if err != nil {
				return fmt.Errorf("timer %d: %w", t.ID, err)
			}
			if d.Fire {
				sourceID := strconv.FormatInt(t.ID, 10) + ":" + strconv.FormatInt(d.Slot.UnixMilli(), 10)
				if err := addFire(ctx, tx, t, sourceID, d.Slot, now); err != nil {
					return err
				}
			}
			_, err = tx.ExecContext(ctx, "UPDATE timers SET next_run_at = ?, updated_at = ? WHERE id = ?",
				nullMs(d.Next), nowMs(), t.ID)
			if err != nil {
				return fmt.Errorf("move timer %d on: %w", t.ID, err)
			}
			f.Moved = true
		}
		err = tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM timers
			WHERE bot_id = ? AND paused = 0 AND next_run_at IS NOT NULL)`, botID).Scan(&f.Scheduled)
		if err != nil {
			return fmt.Errorf("find scheduled timers: %w", err)
		}
		return nil
	})
	return f, err
}

// addFire stores the timer event for slot due, once per source id.
func addFire(ctx context.Context, tx *sql.Tx, t Timer, sourceID string, due, fired time.Time) error {
	payload, err := json.Marshal(Fire{
		Timer: t.ID, Kind: t.Kind, Name: t.Name, Prompt: t.Prompt, Due: due, Fired: fired,
	})
	if err != nil {
		return fmt.Errorf("encode timer event: %w", err)
	}
	_, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO events (bot_id, source, source_id, payload,
		created_at) VALUES (?, 'timer', ?, ?, ?)`, t.Bot, sourceID, string(payload), fired.UnixMilli())
	if err != nil {
		return fmt.Errorf("fire timer %d: %w", t.ID, err)
	}
	return nil
}

// checkName is ErrRoutineName when a routine other than id has the name.
func checkName(ctx context.Context, tx *sql.Tx, botID, id int64, name string) error {
	var taken bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM timers WHERE bot_id = ?
		AND kind = ? AND name = ? COLLATE NOCASE AND id <> ?)`, botID, api.TimerRoutine, name, id).
		Scan(&taken)
	switch {
	case err != nil:
		return fmt.Errorf("find routine: %w", err)
	case taken:
		return ErrRoutineName
	}
	return nil
}

// timers reads the timers where selects.
func timers(ctx context.Context, tx *sql.Tx, where string, args ...any) ([]Timer, error) {
	rows, err := tx.QueryContext(ctx, "SELECT "+_timerColumns+" FROM timers "+where, args...)
	if err != nil {
		return nil, fmt.Errorf("list timers: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Timer
	for rows.Next() {
		var t Timer
		var next sql.NullInt64
		err := rows.Scan(&t.ID, &t.Bot, &t.Kind, &t.Name, &t.Prompt, &t.Schedule, &t.Paused, &next)
		if err != nil {
			return nil, fmt.Errorf("scan timer: %w", err)
		}
		if next.Valid {
			t.Next = time.UnixMilli(next.Int64)
		}
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list timers: %w", err)
	}
	return out, nil
}

// botTimers are the bot's routines by name, then its follow-ups that haven't run, soonest first.
func botTimers(ctx context.Context, tx *sql.Tx, botID int64) ([]Timer, error) {
	return timers(ctx, tx, `WHERE bot_id = ? AND (kind = 'routine' OR next_run_at IS NOT NULL)
		ORDER BY kind = 'followup', (CASE kind WHEN 'routine' THEN name END) COLLATE NOCASE,
		next_run_at`, botID)
}

// nullMs is t as unix ms, NULL for the zero time.
func nullMs(t time.Time) *int64 {
	if t.IsZero() {
		return nil
	}
	ms := t.UnixMilli()
	return &ms
}
