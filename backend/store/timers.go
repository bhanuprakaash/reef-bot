package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"reefbot/api"
)

// _timerColumns are the columns every timer read selects, in scan order. Every chat read has them, so
// each looks its events up by run_id: the pending ones and the open run's. One over all of the bot's
// events reads every fire it ever had.
const _timerColumns = `id, bot_id, kind, name, prompt, schedule, paused, next_run_at, skills,
	COALESCE(last_outcome, ''), last_outcome_at,
	EXISTS (SELECT 1 FROM events e WHERE e.bot_id = timers.bot_id AND e.run_id IS NULL
		AND e.not_before IS NULL AND e.source = 'timer' AND e.payload->>'timer' = timers.id),
	EXISTS (SELECT 1 FROM runs r CROSS JOIN events e WHERE r.bot_id = timers.bot_id AND r.ended_at IS NULL
		AND e.bot_id = r.bot_id AND e.run_id = r.id AND e.source = 'timer'
		AND e.payload->>'timer' = timers.id AND e.payload->>'deleted' IS NULL),
	(SELECT min(e.not_before) FROM events e WHERE e.bot_id = timers.bot_id AND e.source = 'timer'
		AND e.payload->>'timer' = timers.id AND e.run_id IS NULL)`

// How a timer's latest fire ended.
const (
	_told    = "told"    // its run told the owner something
	_quiet   = "quiet"   // its run had nothing to tell
	_skipped = "skipped" // its slot was too late to run
	_failed  = "failed"  // its run couldn't run
	_waiting = "waiting" // a rate limit put its fire back to wait
)

// TimerSystem is the kind of a bot's nightly memory tidy: no tool, list or Work shows it.
const TimerSystem = "system"

var (
	// ErrNoTimer is returned for a timer id that is not the bot's, or not of the kind asked.
	ErrNoTimer = errors.New("no such timer")
	// ErrRoutineName is returned when the bot already has a routine of that name, in any case.
	ErrRoutineName = errors.New("the bot already has a routine of that name")
	// ErrFollowupOver is returned by a cancel of a follow-up whose run ended, or that was cancelled.
	ErrFollowupOver = errors.New("the follow-up already ran or was cancelled")
)

// Timer is a routine or a follow-up.
type Timer struct {
	ID       int64
	Bot      int64
	Kind     string // api.TimerRoutine, api.TimerFollowup or TimerSystem
	Name     string
	Prompt   string
	Schedule string // "" for a follow-up
	Paused   bool
	Next     time.Time // its next slot; zero for a follow-up that fired or was cancelled
	Skills   []string  // the bot's skills its run is given
	// LastOutcome is how its latest fire ended, "" before it first fires, and LastOutcomeAt when.
	LastOutcome   string
	LastOutcomeAt time.Time
	// Queued is a fire about to run, and Running one that runs. One a rate limit, a server error or no
	// internet put back to wait is neither, and RetryAt is when that one runs again: zero with none
	// waiting.
	Queued  bool
	Running bool
	RetryAt time.Time
}

// Fire is what a due timer says to its bot, as the payload of its `timer` event and as a timer run
// takes it.
type Fire struct {
	// Restarted is whether reefd started again while this fire was ready to run or ran.
	Restarted bool `json:"restarted"`

	Timer  int64     `json:"timer"`
	Kind   string    `json:"kind"`
	Name   string    `json:"name"`
	Prompt string    `json:"prompt"`
	Skills []string  `json:"skills"`
	Due    time.Time `json:"due"`   // the slot it was due
	Fired  time.Time `json:"fired"` // when reefd fired it
	// Offline is whether the fire was last put back to wait for the internet, with no word from Claude
	// since (see BackOnline).
	Offline bool `json:"offline"`
	// Schedule is the timer's when its run is claimed, "" for a follow-up.
	Schedule string `json:"-"`
}

// Brief is the brief of this fire's run: what the run said, when its slot was due and when it fired.
func (f Fire) Brief(said Said) Brief {
	return Brief{
		Timer: f.Timer, Kind: f.Kind, Due: f.Due, Fired: f.Fired, Restarted: f.Restarted,
		Failed: append([]string{}, said.Failed...), Half: append([]string{}, said.Half...),
		Skipped: said.Skipped, Closed: said.Closed, Error: said.Error,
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
	Moved bool // a timer's next slot changed
}

// NewRoutine is a routine to store. Next is its first slot, zero when it is made paused.
type NewRoutine struct {
	Name     string
	Schedule string
	Prompt   string
	Paused   bool
	Next     time.Time
	Skills   []string
}

// RoutinePatch is a partial update of a routine: nil fields stay. Next, when set, is its new next
// slot: the caller sets it when the schedule changed or the routine is unpaused.
type RoutinePatch struct {
	Name     *string
	Schedule *string
	Prompt   *string
	Paused   *bool
	Next     *time.Time
	Skills   *[]string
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

// Timer returns the bot's timer, its system timer aside. ErrNoTimer when it has none by this id.
func (s *Store) Timer(ctx context.Context, botID, id int64) (Timer, error) {
	var t Timer
	err := inTx(ctx, s.db, func(tx *sql.Tx) error {
		found, err := timers(ctx, tx, "WHERE bot_id = ? AND id = ? AND kind <> ?", botID, id,
			TimerSystem)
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
	err := inTx(ctx, s.db, func(tx *sql.Tx) (err error) {
		t, err = createRoutine(ctx, tx, botID, n)
		return err
	})
	return t, err
}

func createRoutine(ctx context.Context, tx *sql.Tx, botID int64, n NewRoutine) (Timer, error) {
	if err := checkName(ctx, tx, botID, 0, n.Name); err != nil {
		return Timer{}, err
	}
	skills, err := encodeNames(n.Skills)
	if err != nil {
		return Timer{}, fmt.Errorf("encode skills: %w", err)
	}
	now := nowMs()
	res, err := tx.ExecContext(ctx, `INSERT INTO timers (bot_id, kind, name, prompt, schedule,
		paused, next_run_at, skills, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		botID, api.TimerRoutine, n.Name, n.Prompt, n.Schedule, n.Paused, nullMs(n.Next), skills, now, now)
	if err != nil {
		return Timer{}, fmt.Errorf("create routine: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Timer{}, fmt.Errorf("create routine: %w", err)
	}
	made, err := timers(ctx, tx, "WHERE id = ?", id)
	if err != nil {
		return Timer{}, err
	}
	return made[0], nil
}

// UpdateRoutine applies the patch to the bot's routine and returns it. ErrNoTimer when the bot has
// no routine by this id, ErrRoutineName when the new name is another routine's.
func (s *Store) UpdateRoutine(ctx context.Context, botID, id int64, p RoutinePatch) (Timer, error) {
	var t Timer
	err := inTx(ctx, s.db, func(tx *sql.Tx) (err error) {
		t, err = updateRoutine(ctx, tx, botID, id, p)
		return err
	})
	return t, err
}

func updateRoutine(ctx context.Context, tx *sql.Tx, botID, id int64, p RoutinePatch) (Timer, error) {
	if p.Name != nil {
		if err := checkName(ctx, tx, botID, id, *p.Name); err != nil {
			return Timer{}, err
		}
	}
	var next *int64
	if p.Next != nil {
		ms := p.Next.UnixMilli()
		next = &ms
	}
	var skills *string
	if p.Skills != nil {
		encoded, err := encodeNames(*p.Skills)
		if err != nil {
			return Timer{}, fmt.Errorf("encode skills: %w", err)
		}
		skills = &encoded
	}
	res, err := tx.ExecContext(ctx, `UPDATE timers SET name = COALESCE(?, name),
		schedule = COALESCE(?, schedule), prompt = COALESCE(?, prompt),
		paused = COALESCE(?, paused), next_run_at = COALESCE(?, next_run_at),
		skills = COALESCE(?, skills), updated_at = ?
		WHERE bot_id = ? AND id = ? AND kind = ?`,
		p.Name, p.Schedule, p.Prompt, p.Paused, next, skills, nowMs(), botID, id, api.TimerRoutine)
	if err != nil {
		return Timer{}, fmt.Errorf("update routine: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return Timer{}, errors.Join(ErrNoTimer, err)
	}
	if p.Paused != nil && *p.Paused {
		if err := dropQueued(ctx, tx, id); err != nil {
			return Timer{}, err
		}
	}
	found, err := timers(ctx, tx, "WHERE id = ?", id)
	if err != nil {
		return Timer{}, err
	}
	return found[0], nil
}

// DeleteTimer removes the bot's routine, or cancels its follow-up: it keeps its row and has no next
// slot. A run of it still going writes nothing more (see routinePosts). ErrNoTimer when the bot has none
// by this id. ErrFollowupOver, with nothing changed, when the follow-up has no next slot and no fire left.
func (s *Store) DeleteTimer(ctx context.Context, botID, id int64) error {
	return inTx(ctx, s.db, func(tx *sql.Tx) error { return deleteTimer(ctx, tx, botID, id) })
}

func deleteTimer(ctx context.Context, tx *sql.Tx, botID, id int64) error {
	var fired bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM timers
		WHERE bot_id = ? AND id = ? AND kind = ? AND next_run_at IS NULL)`,
		botID, id, api.TimerFollowup).Scan(&fired)
	if err != nil {
		return fmt.Errorf("find follow-up: %w", err)
	}
	if fired {
		if left, err := fireLeft(ctx, tx, id); err != nil {
			return err
		} else if !left {
			return ErrFollowupOver
		}
	}
	if err := dropQueued(ctx, tx, id); err != nil {
		return err
	}
	var created int64
	err = tx.QueryRowContext(ctx, `DELETE FROM timers
		WHERE bot_id = ? AND id = ? AND kind = ? RETURNING created_at`, botID, id, api.TimerRoutine).
		Scan(&created)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("delete routine: %w", err)
	}
	if err == nil {
		return markDeleted(ctx, tx, botID, id, created)
	}
	err = tx.QueryRowContext(ctx, `UPDATE timers SET next_run_at = NULL, updated_at = ?
		WHERE bot_id = ? AND id = ? AND kind = ? RETURNING created_at`, nowMs(), botID, id,
		api.TimerFollowup).Scan(&created)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNoTimer
	}
	if err != nil {
		return fmt.Errorf("cancel follow-up: %w", err)
	}
	return markDeleted(ctx, tx, botID, id, created)
}

// markDeleted tells the timer's run still going that its timer is gone: the next one made can get the
// same id. The mark names the timer by when it was made, for insertImage; json_insert keeps a later
// owner of the id from taking it.
func markDeleted(ctx context.Context, tx *sql.Tx, botID, id, created int64) error {
	_, err := tx.ExecContext(ctx, `UPDATE events SET payload = json_insert(payload, '$.deleted', ?)
		WHERE source = 'timer' AND payload->>'timer' = ?
		AND run_id IN (SELECT id FROM runs WHERE bot_id = ? AND ended_at IS NULL)`, created, id, botID)
	if err != nil {
		return fmt.Errorf("mark deleted timer's run: %w", err)
	}
	return nil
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

// reslotRoutines moves each unpaused routine of the bot, and its system timer, to the slot reslot
// gives in zone.
func reslotRoutines(ctx context.Context, tx *sql.Tx, botID int64, zone string, now time.Time,
	reslot func(t Timer, zone string, now time.Time) (time.Time, error)) error {
	routines, err := timers(ctx, tx, "WHERE bot_id = ? AND kind IN (?, ?) AND paused = 0", botID,
		api.TimerRoutine, TimerSystem)
	if err != nil {
		return err
	}
	for _, t := range routines {
		next, err := reslot(t, zone, now)
		if err != nil {
			return fmt.Errorf("timer %d: %w", t.ID, err)
		}
		_, err = tx.ExecContext(ctx, "UPDATE timers SET next_run_at = ?, updated_at = ? WHERE id = ?",
			nullMs(next), nowMs(), t.ID)
		if err != nil {
			return fmt.Errorf("move timer %d: %w", t.ID, err)
		}
	}
	return nil
}

// FireDue turns the bot's due timers (not paused, next slot at or before now) into timer events and
// moves each on, in one transaction. rule decides each, in the bot's zone. A slot that already has
// its event makes no second one. A bot that is gone has nothing to fire: no error, nothing moved.
func (s *Store) FireDue(ctx context.Context, botID int64, now time.Time,
	rule func(t Timer, zone string, now time.Time) (Due, error)) (Fired, error) {
	var f Fired
	err := inTx(ctx, s.db, func(tx *sql.Tx) error {
		var zone string
		err := tx.QueryRowContext(ctx, "SELECT timezone FROM bots WHERE id = ?", botID).Scan(&zone)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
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
			queued, err := hasQueued(ctx, tx, t.ID)
			if err != nil {
				return err
			}
			// A fire left from before a restart, or waiting for the internet, gives way to the new slot:
			// left queued, it could give up as late with no internet and this slot would be lost with it.
			if d.Fire && queued {
				yields, err := givesWay(ctx, tx, t.ID)
				if err != nil {
					return err
				}
				if yields {
					if err := dropQueued(ctx, tx, t.ID); err != nil {
						return err
					}
					queued = false
				}
			}
			if d.Fire && !queued {
				sourceID := strconv.FormatInt(t.ID, 10) + ":" + strconv.FormatInt(d.Slot.UnixMilli(), 10)
				if err := addFire(ctx, tx, t, sourceID, d.Slot, now); err != nil {
					return err
				}
			}
			if !d.Fire {
				_, err = tx.ExecContext(ctx, "UPDATE timers SET last_outcome = ?, last_outcome_at = ? WHERE id = ?",
					_skipped, nowMs(), t.ID)
				if err != nil {
					return fmt.Errorf("record skipped timer %d: %w", t.ID, err)
				}
			}
			_, err = tx.ExecContext(ctx, "UPDATE timers SET next_run_at = ?, updated_at = ? WHERE id = ?",
				nullMs(d.Next), nowMs(), t.ID)
			if err != nil {
				return fmt.Errorf("move timer %d on: %w", t.ID, err)
			}
			f.Moved = true
		}
		return nil
	})
	return f, err
}

// addFire stores the timer event for slot due, once per source id.
func addFire(ctx context.Context, tx *sql.Tx, t Timer, sourceID string, due, fired time.Time) error {
	payload, err := json.Marshal(Fire{
		Timer: t.ID, Kind: t.Kind, Name: t.Name, Prompt: t.Prompt, Skills: t.Skills, Due: due,
		Fired: fired,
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
		var next, outcomeAt, retryAt sql.NullInt64
		var skills string
		err := rows.Scan(&t.ID, &t.Bot, &t.Kind, &t.Name, &t.Prompt, &t.Schedule, &t.Paused, &next,
			&skills, &t.LastOutcome, &outcomeAt, &t.Queued, &t.Running, &retryAt)
		if err != nil {
			return nil, fmt.Errorf("scan timer: %w", err)
		}
		if t.Skills, err = decodeNames(skills); err != nil {
			return nil, fmt.Errorf("decode skills of timer %d: %w", t.ID, err)
		}
		if next.Valid {
			t.Next = time.UnixMilli(next.Int64)
		}
		if outcomeAt.Valid {
			t.LastOutcomeAt = time.UnixMilli(outcomeAt.Int64)
		}
		if retryAt.Valid {
			t.RetryAt = time.UnixMilli(retryAt.Int64)
		}
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list timers: %w", err)
	}
	return out, nil
}

// botTimers are the bot's routines by name, then its follow-ups whose run hasn't ended, soonest first.
func botTimers(ctx context.Context, tx *sql.Tx, botID int64) ([]Timer, error) {
	return timers(ctx, tx, `WHERE bot_id = ? AND kind <> 'system'
		AND (kind = 'routine' OR next_run_at IS NOT NULL OR EXISTS (SELECT 1 FROM events e
			WHERE e.bot_id = timers.bot_id AND e.run_id IS NULL AND e.source = 'timer'
			AND e.payload->>'timer' = timers.id)
			OR EXISTS (SELECT 1 FROM runs r CROSS JOIN events e WHERE r.bot_id = timers.bot_id
			AND r.ended_at IS NULL AND e.bot_id = r.bot_id AND e.run_id = r.id AND e.source = 'timer'
			AND e.payload->>'timer' = timers.id AND e.payload->>'deleted' IS NULL))
		ORDER BY kind = 'followup', (CASE kind WHEN 'routine' THEN name END) COLLATE NOCASE,
		next_run_at`, botID)
}

// Timers returns the bot's routines by name, then its follow-ups whose run hasn't ended, soonest first.
func (s *Store) Timers(ctx context.Context, botID int64) (out []Timer, err error) {
	err = inTx(ctx, s.db, func(tx *sql.Tx) (err error) {
		out, err = botTimers(ctx, tx, botID)
		return err
	})
	return out, err
}

// Routine returns the bot's routine of this name, in any case. ErrNoTimer when it has none.
func (s *Store) Routine(ctx context.Context, botID int64, name string) (Timer, error) {
	var t Timer
	err := inTx(ctx, s.db, func(tx *sql.Tx) (err error) {
		t, err = routineNamed(ctx, tx, botID, name)
		return err
	})
	return t, err
}

func routineNamed(ctx context.Context, tx *sql.Tx, botID int64, name string) (Timer, error) {
	found, err := timers(ctx, tx, "WHERE bot_id = ? AND kind = ? AND name = ? COLLATE NOCASE",
		botID, api.TimerRoutine, name)
	if err != nil {
		return Timer{}, err
	}
	if len(found) == 0 {
		return Timer{}, ErrNoTimer
	}
	return found[0], nil
}

// EnsureTidy gives the bot its system timer, the nightly memory tidy, unless it has one: on
// schedule, with its first slot as next says in the bot's zone.
func (s *Store) EnsureTidy(ctx context.Context, botID int64, schedule string,
	next func(zone string) (time.Time, error)) error {
	return inTx(ctx, s.db, func(tx *sql.Tx) error {
		var zone string
		err := tx.QueryRowContext(ctx, "SELECT timezone FROM bots WHERE id = ?", botID).Scan(&zone)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNoBot
		} else if err != nil {
			return fmt.Errorf("read time zone: %w", err)
		}
		first, err := next(zone)
		if err != nil {
			return fmt.Errorf("first slot of the tidy: %w", err)
		}
		now := nowMs()
		_, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO timers (bot_id, kind, name, prompt, schedule,
			next_run_at, created_at, updated_at) VALUES (?, ?, 'tidy-memory', '', ?, ?, ?, ?)`,
			botID, TimerSystem, schedule, nullMs(first), now, now)
		if err != nil {
			return fmt.Errorf("add the tidy timer: %w", err)
		}
		return nil
	})
}

// NewFollowup is a follow-up to store.
type NewFollowup struct {
	Name   string
	Prompt string
	At     time.Time
	Skills []string
}

// insertFollowup stores the follow-up.
func insertFollowup(ctx context.Context, tx *sql.Tx, botID int64, n NewFollowup) (Timer, error) {
	skills, err := encodeNames(n.Skills)
	if err != nil {
		return Timer{}, fmt.Errorf("encode skills: %w", err)
	}
	now := nowMs()
	res, err := tx.ExecContext(ctx, `INSERT INTO timers (bot_id, kind, name, prompt, schedule, paused,
		next_run_at, skills, created_at, updated_at) VALUES (?, ?, ?, ?, '', 0, ?, ?, ?, ?)`,
		botID, api.TimerFollowup, n.Name, n.Prompt, n.At.UnixMilli(), skills, now, now)
	if err != nil {
		return Timer{}, fmt.Errorf("add follow-up: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Timer{}, fmt.Errorf("add follow-up: %w", err)
	}
	made, err := timers(ctx, tx, "WHERE id = ?", id)
	if err != nil {
		return Timer{}, err
	}
	return made[0], nil
}

// RoutineSettings are a routine's settings as a routine card saw them.
type RoutineSettings struct {
	Schedule string
	Prompt   string
	Paused   bool
	Skills   []string
}

// RoutineSet is what Set on a routine card writes. Was is the routine as the card saw it, nil when
// the bot had none of this name: the card is stale if the routine is no longer so.
type RoutineSet struct {
	Name   string
	Was    *RoutineSettings
	Remove bool
	New    NewRoutine   // written when Was is nil
	Patch  RoutinePatch // written to the routine otherwise
}

// SetRoutineCard ends the bot's answered card by writing the routine and moving the card to done,
// in one transaction. A routine that is no longer as the card saw it is not written, and the card
// ends stale. A card that is not answered is returned as it is. ErrNoCard when the bot has no such
// card.
func (s *Store) SetRoutineCard(ctx context.Context, botID, id int64, w RoutineSet,
	told Told) (Card, error) {
	return s.endCard(ctx, botID, id, told, func(tx *sql.Tx) (string, string, error) {
		cur, err := routineNamed(ctx, tx, botID, w.Name)
		if err != nil && !errors.Is(err, ErrNoTimer) {
			return "", "", err
		}
		found := err == nil
		if (w.Was == nil && found) || (w.Was != nil && (!found || cur.Schedule != w.Was.Schedule ||
			cur.Prompt != w.Was.Prompt || cur.Paused != w.Was.Paused ||
			!slices.Equal(cur.Skills, w.Was.Skills))) {
			return "stale", "the routine changed since", nil
		}
		var before, after string
		if found {
			if before, err = readImage(ctx, tx, cur.ID); err != nil {
				return "", "", err
			}
		}
		switch {
		case w.Remove:
			err = deleteTimer(ctx, tx, botID, cur.ID)
		case w.Was == nil:
			cur, err = createRoutine(ctx, tx, botID, w.New)
		default:
			cur, err = updateRoutine(ctx, tx, botID, cur.ID, w.Patch)
		}
		if err == nil && !w.Remove {
			after, err = readImage(ctx, tx, cur.ID)
		}
		if err != nil {
			return "", "", err
		}
		return "done", "", keepUndo(ctx, tx, id, before, after)
	})
}

// SetFollowupCard ends the bot's answered card by storing the follow-up and moving the card to
// done, in one transaction. A card that is not answered is returned as it is. ErrNoCard when the
// bot has no such card.
func (s *Store) SetFollowupCard(ctx context.Context, botID, id int64, n NewFollowup,
	told Told) (Card, error) {
	return s.endCard(ctx, botID, id, told, func(tx *sql.Tx) (string, string, error) {
		made, err := insertFollowup(ctx, tx, botID, n)
		if err != nil {
			return "", "", err
		}
		after, err := readImage(ctx, tx, made.ID)
		if err != nil {
			return "", "", err
		}
		return "done", "", keepUndo(ctx, tx, id, "", after)
	})
}

// ReplaceSkill renames the skill in the skills of every timer of the bot that names it, or removes
// it from them when to is "". was is the skills of each timer it changed, as they were, for
// RestoreSkills.
func (s *Store) ReplaceSkill(ctx context.Context, botID int64, from, to string) (was map[int64][]string,
	err error) {
	was = map[int64][]string{}
	err = inTx(ctx, s.db, func(tx *sql.Tx) error {
		named, err := timers(ctx, tx, "WHERE bot_id = ? AND skills <> '[]'", botID)
		if err != nil {
			return err
		}
		for _, t := range named {
			var skills []string
			for _, name := range t.Skills {
				switch {
				case name != from:
					skills = append(skills, name)
				case to != "":
					skills = append(skills, to)
				}
			}
			if slices.Equal(skills, t.Skills) {
				continue
			}
			if err := setSkills(ctx, tx, t.ID, skills); err != nil {
				return err
			}
			was[t.ID] = t.Skills
		}
		return nil
	})
	return was, err
}

// RestoreSkills puts the skills ReplaceSkill changed back as they were.
func (s *Store) RestoreSkills(ctx context.Context, was map[int64][]string) error {
	return inTx(ctx, s.db, func(tx *sql.Tx) error {
		for id, skills := range was {
			if err := setSkills(ctx, tx, id, skills); err != nil {
				return err
			}
		}
		return nil
	})
}

func setSkills(ctx context.Context, tx *sql.Tx, id int64, skills []string) error {
	encoded, err := encodeNames(skills)
	if err != nil {
		return fmt.Errorf("encode skills: %w", err)
	}
	_, err = tx.ExecContext(ctx, "UPDATE timers SET skills = ?, updated_at = ? WHERE id = ?",
		encoded, nowMs(), id)
	if err != nil {
		return fmt.Errorf("update skills of timer %d: %w", id, err)
	}
	return nil
}

// nullMs is t as unix ms, NULL for the zero time.
func nullMs(t time.Time) *int64 {
	if t.IsZero() {
		return nil
	}
	ms := t.UnixMilli()
	return &ms
}

// hasQueued is whether the timer has a fire its bot hasn't claimed yet: one waiting behind a chat
// run, or put back by a rate limit, a server error, no internet or a restart. A slot that comes due
// meanwhile makes no second one, so there is no backfill; it may take the fire's place (see givesWay).
func hasQueued(ctx context.Context, tx *sql.Tx, timerID int64) (bool, error) {
	var queued bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM events
		WHERE source = 'timer' AND run_id IS NULL AND payload->>'timer' = ?)`, timerID).Scan(&queued)
	if err != nil {
		return false, fmt.Errorf("find queued fire: %w", err)
	}
	return queued, nil
}

// fireLeft is whether the follow-up has a fire that waits or runs, and wasn't cancelled.
func fireLeft(ctx context.Context, tx *sql.Tx, timerID int64) (bool, error) {
	var left bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM events e LEFT JOIN runs r ON r.id = e.run_id
		WHERE e.source = 'timer' AND e.payload->>'timer' = ? AND e.payload->>'deleted' IS NULL
		AND r.ended_at IS NULL)`, timerID).Scan(&left)
	if err != nil {
		return false, fmt.Errorf("find follow-up's fire: %w", err)
	}
	return left, nil
}

// givesWay is whether every fire of the timer its bot hasn't claimed waits for the internet or is left
// from before a restart (see recoverRuns).
func givesWay(ctx context.Context, tx *sql.Tx, timerID int64) (bool, error) {
	var yields bool
	err := tx.QueryRowContext(ctx, `SELECT COALESCE(min(COALESCE(payload->>'offline', 0) OR COALESCE(payload->>'restarted', 0)), 0)
		FROM events WHERE source = 'timer' AND run_id IS NULL AND payload->>'timer' = ?`, timerID).Scan(&yields)
	if err != nil {
		return false, fmt.Errorf("read queued fires: %w", err)
	}
	return yields, nil
}

// BackOnline ends the timer run's wait for the internet: if a quit now cuts the run off, its fire is
// recovered as any other, and doesn't end for a lack of internet it no longer has.
func (s *Store) BackOnline(ctx context.Context, runID int64) error {
	_, err := s.db.ExecContext(ctx, `UPDATE events SET payload = json_remove(payload, '$.offline')
		WHERE source = 'timer' AND run_id = ?`, runID)
	if err != nil {
		return fmt.Errorf("end wait for the internet: %w", err)
	}
	return nil
}

// _dropped is the error of the run dropQueued ends a fire on. Undo tells by it a fire that never ran.
const _dropped = "dropped before it ran"

// dropQueued ends the timer's fires its bot hasn't claimed, for a timer deleted, cancelled or
// paused, or a new slot that takes their place: none of them may run after. They end on a run that
// is already over rather than being deleted, since a fire put back to wait or by a restart keeps
// what its earlier try made.
func dropQueued(ctx context.Context, tx *sql.Tx, timerID int64) error {
	const queued = `source = 'timer' AND run_id IS NULL AND payload->>'timer' = ?`
	now := nowMs()
	res, err := tx.ExecContext(ctx, `INSERT INTO runs (bot_id, started_at, ended_at, error, kind)
		SELECT bot_id, ?, ?, ?, 'timer' FROM events WHERE `+queued+`
		LIMIT 1`, now, now, _dropped, timerID)
	if err != nil {
		return fmt.Errorf("drop queued fires: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("drop queued fires: %w", err)
	}
	if n == 0 {
		return nil
	}
	runID, err := res.LastInsertId()
	if err != nil {
		return fmt.Errorf("drop queued fires: %w", err)
	}
	if _, err := tx.ExecContext(ctx, "UPDATE events SET run_id = ? WHERE "+queued, runID, timerID); err != nil {
		return fmt.Errorf("drop queued fires: %w", err)
	}
	return nil
}
