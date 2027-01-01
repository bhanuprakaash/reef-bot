package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"reefbot/api"
)

// ErrNoUndo is returned for an Undo of a card with nothing to put back.
var ErrNoUndo = errors.New("the card has nothing to undo")

// PutBack is what an Undo needs from outside the store.
type PutBack struct {
	// File puts a memory or skill card's file back, or says why it can't and writes nothing.
	File func(before, after string) (why string, err error)
	// Next is a schedule's first slot after now, in the bot's zone.
	Next func(schedule string) (time.Time, error)
}

// UndoCard puts back what the bot's applied card changed and marks it undone, in one transaction,
// and tells the bot by told. A card already undone comes back as it is. why is what stands in the
// way, and then nothing is written. ErrNoUndo for a card with nothing to put back, ErrNoCard when the
// bot has no such card.
func (s *Store) UndoCard(ctx context.Context, botID, id int64, by PutBack,
	told Told) (c Card, why string, err error) {
	err = inTx(ctx, s.db, func(tx *sql.Tx) error {
		found, err := cards(ctx, tx, "WHERE c.bot_id = ? AND c.id = ?", botID, id)
		if err != nil {
			return err
		}
		if len(found) == 0 {
			return ErrNoCard
		}
		c = found[0]
		switch {
		case !c.Applied || c.State != api.CardDone:
			return ErrNoUndo
		case c.Undone:
			return nil
		}
		before, after, err := kept(ctx, tx, c.ID)
		if err != nil {
			return err
		}
		switch c.Kind {
		case api.CardPersona:
			why, err = undoPersona(ctx, tx, botID, before, after)
		case api.CardRoutine, api.CardFollowup:
			why, err = undoTimer(ctx, tx, botID, before, after, time.Now(), by.Next)
		default:
			why, err = by.File(before, after)
		}
		if err != nil || why != "" {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE undos SET undone_at = ? WHERE card_id = ?", nowMs(), c.ID); err != nil {
			return fmt.Errorf("mark undone: %w", err)
		}
		c.Undone = true
		return tell(ctx, tx, "u", c, told)
	})
	return c, why, err
}

// Kept is what an applied card changed, as it was before and after.
func (s *Store) Kept(ctx context.Context, card int64) (before, after string, err error) {
	err = inTx(ctx, s.db, func(tx *sql.Tx) (err error) {
		before, after, err = kept(ctx, tx, card)
		return err
	})
	return before, after, err
}

func kept(ctx context.Context, tx *sql.Tx, card int64) (before, after string, err error) {
	err = tx.QueryRowContext(ctx, "SELECT COALESCE(before, ''), COALESCE(after, '') FROM undos WHERE card_id = ?",
		card).Scan(&before, &after)
	if err != nil {
		return "", "", fmt.Errorf("read undo of card %d: %w", card, err)
	}
	return before, after, nil
}

// keepUndo records what a card changed, in the transaction that ends it done. A card the owner
// clicked has no row, and nothing is kept.
func keepUndo(ctx context.Context, tx *sql.Tx, card int64, before, after string) error {
	_, err := tx.ExecContext(ctx, "UPDATE undos SET before = ?, after = ? WHERE card_id = ?", before,
		after, card)
	if err != nil {
		return fmt.Errorf("keep undo of card %d: %w", card, err)
	}
	return nil
}

func undoPersona(ctx context.Context, tx *sql.Tx, botID int64, before, after string) (why string, err error) {
	res, err := tx.ExecContext(ctx, "UPDATE bots SET persona = ? WHERE id = ? AND persona = ?", before,
		botID, after)
	if err != nil {
		return "", fmt.Errorf("put persona back: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil || n > 0 {
		return "", err
	}
	return "it was changed since", nil
}

// ImageTimer is the timer an Undo kept as image; ok is false for "", no timer.
func ImageTimer(image string) (t Timer, ok bool, err error) {
	i, err := parseImage(image)
	if err != nil || i == nil {
		return Timer{}, false, err
	}
	t = Timer{ID: i.ID, Bot: i.BotID, Kind: i.Kind, Name: i.Name, Prompt: i.Prompt, Schedule: i.Schedule,
		Paused: i.Paused}
	if i.NextRunAt != nil {
		t.Next = time.UnixMilli(*i.NextRunAt)
	}
	t.Skills, err = decodeNames(i.Skills)
	return t, true, err
}

// timerImage is a timer's whole row and its bookmarks, as an Undo keeps them.
type timerImage struct {
	ID            int64           `json:"id"`
	BotID         int64           `json:"bot_id"`
	Kind          string          `json:"kind"`
	Name          string          `json:"name"`
	Prompt        string          `json:"prompt"`
	Schedule      string          `json:"schedule"`
	Paused        bool            `json:"paused"`
	NextRunAt     *int64          `json:"next_run_at"`
	Key           string          `json:"key"`
	AfterEvent    *int64          `json:"after_event"`
	CreatedAt     int64           `json:"created_at"`
	UpdatedAt     int64           `json:"updated_at"`
	Skills        string          `json:"skills"`
	LastOutcome   *string         `json:"last_outcome"`
	LastOutcomeAt *int64          `json:"last_outcome_at"`
	Bookmarks     []bookmarkImage `json:"bookmarks"`
}

type bookmarkImage struct {
	TimerID   int64  `json:"timer_id"`
	Source    string `json:"source"`
	Since     int64  `json:"since"`
	UpdatedAt int64  `json:"updated_at"`
}

// readImage is the timer as JSON, "" when there is no such timer.
func readImage(ctx context.Context, tx *sql.Tx, id int64) (string, error) {
	t, err := imageOf(ctx, tx, id)
	if err != nil || t == nil {
		return "", err
	}
	b, err := json.Marshal(t)
	return string(b), err
}

// imageOf is the timer, nil when there is none.
func imageOf(ctx context.Context, tx *sql.Tx, id int64) (*timerImage, error) {
	var t timerImage
	err := tx.QueryRowContext(ctx, `SELECT id, bot_id, kind, name, prompt, schedule, paused,
		next_run_at, key, after_event, created_at, updated_at, skills, last_outcome, last_outcome_at
		FROM timers WHERE id = ?`, id).Scan(&t.ID, &t.BotID, &t.Kind, &t.Name, &t.Prompt, &t.Schedule,
		&t.Paused, &t.NextRunAt, &t.Key, &t.AfterEvent, &t.CreatedAt, &t.UpdatedAt, &t.Skills,
		&t.LastOutcome, &t.LastOutcomeAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read timer %d: %w", id, err)
	}
	rows, err := tx.QueryContext(ctx, `SELECT timer_id, source, since, updated_at FROM bookmarks
		WHERE timer_id = ? ORDER BY source`, id)
	if err != nil {
		return nil, fmt.Errorf("list bookmarks: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var b bookmarkImage
		if err := rows.Scan(&b.TimerID, &b.Source, &b.Since, &b.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan bookmark: %w", err)
		}
		t.Bookmarks = append(t.Bookmarks, b)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list bookmarks: %w", err)
	}
	return &t, nil
}

// undoTimer puts a timer back from after, as a change left it, to before; "" is no timer. why is
// what the owner is told when it can't, and then nothing is written. next is a schedule's first slot
// after now.
func undoTimer(ctx context.Context, tx *sql.Tx, botID int64, before, after string, now time.Time,
	next func(schedule string) (time.Time, error)) (why string, err error) {
	was, errWas := parseImage(before)
	left, errLeft := parseImage(after)
	if err := errors.Join(errWas, errLeft); err != nil {
		return "", fmt.Errorf("read timer image: %w", err)
	}
	if left == nil {
		return insertImage(ctx, tx, botID, was, now, next)
	}
	cur, err := imageOf(ctx, tx, left.ID)
	if err != nil {
		return "", err
	}
	switch {
	// A deleted timer's id goes to a later one, which its creation time tells apart.
	case cur == nil || cur.BotID != botID || cur.CreatedAt != left.CreatedAt:
		return "it was deleted since", nil
	case cur.Name != left.Name || cur.Prompt != left.Prompt || cur.Schedule != left.Schedule ||
		cur.Paused != left.Paused || cur.Skills != left.Skills:
		return "it was changed since", nil
	case cur.Kind == api.TimerFollowup:
		return dropFollowup(ctx, tx, cur)
	case was == nil:
		return "", deleteTimer(ctx, tx, botID, cur.ID)
	}
	if why, err := nameFree(ctx, tx, botID, cur.ID, was.Name); why != "" || err != nil {
		return why, err
	}
	slot, err := was.slot(now, next)
	if err != nil {
		return "", err
	}
	_, err = tx.ExecContext(ctx, `UPDATE timers SET name = ?, prompt = ?, schedule = ?, paused = ?,
		skills = ?, next_run_at = ?, updated_at = ? WHERE id = ?`,
		was.Name, was.Prompt, was.Schedule, was.Paused, was.Skills, slot, was.UpdatedAt, cur.ID)
	if err != nil {
		return "", fmt.Errorf("put routine back: %w", err)
	}
	if !was.Paused {
		return "", nil
	}
	return "", dropQueued(ctx, tx, cur.ID)
}

// insertImage puts a removed routine back, under a new id when another timer has its old one.
func insertImage(ctx context.Context, tx *sql.Tx, botID int64, was *timerImage, now time.Time,
	next func(schedule string) (time.Time, error)) (why string, err error) {
	if why, err := nameFree(ctx, tx, botID, 0, was.Name); why != "" || err != nil {
		return why, err
	}
	slot, err := was.slot(now, next)
	if err != nil {
		return "", err
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO timers (id, bot_id, kind, name, prompt, schedule,
		paused, next_run_at, key, after_event, created_at, updated_at, skills, last_outcome,
		last_outcome_at) VALUES ((SELECT ? WHERE NOT EXISTS (SELECT 1 FROM timers WHERE id = ?)),
		?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		was.ID, was.ID, was.BotID, was.Kind, was.Name, was.Prompt, was.Schedule, was.Paused, slot,
		was.Key, was.AfterEvent, was.CreatedAt, was.UpdatedAt, was.Skills, was.LastOutcome,
		was.LastOutcomeAt)
	if err != nil {
		return "", fmt.Errorf("put routine back: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return "", fmt.Errorf("put routine back: %w", err)
	}
	// A run still going may write again, unless the mark is from another routine that had the id.
	if id == was.ID {
		_, err := tx.ExecContext(ctx, `UPDATE events SET payload = json_remove(payload, '$.deleted')
			WHERE source = 'timer' AND payload->>'timer' = ? AND payload->>'deleted' = ?
			AND run_id IN (SELECT id FROM runs WHERE bot_id = ? AND ended_at IS NULL)`,
			id, was.CreatedAt, botID)
		if err != nil {
			return "", fmt.Errorf("unmark its run: %w", err)
		}
	}
	for _, b := range was.Bookmarks {
		_, err := tx.ExecContext(ctx, `INSERT INTO bookmarks (timer_id, source, since, updated_at)
			VALUES (?, ?, ?, ?)`, id, b.Source, b.Since, b.UpdatedAt)
		if err != nil {
			return "", fmt.Errorf("put bookmark back: %w", err)
		}
	}
	return "", nil
}

// dropFollowup deletes a follow-up whose run hasn't ended. A cancel keeps the row; an undo leaves none.
func dropFollowup(ctx context.Context, tx *sql.Tx, t *timerImage) (why string, err error) {
	var ran bool
	// A delete frees the id for a later timer, so an event older than this one is another's.
	err = tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM events e JOIN runs r ON r.id = e.run_id
		WHERE e.source = 'timer' AND r.ended_at IS NOT NULL AND r.error IS NOT ?
		AND e.payload->>'deleted' IS NULL AND e.payload->>'timer' = ? AND e.created_at >= ?)`,
		_dropped, t.ID, t.CreatedAt).Scan(&ran)
	if err != nil {
		return "", fmt.Errorf("find its run: %w", err)
	}
	left, err := fireLeft(ctx, tx, t.ID)
	if err != nil {
		return "", err
	}
	switch {
	case ran:
		return "it already ran", nil
	case t.NextRunAt == nil && !left:
		return "it was cancelled since", nil
	}
	if err := dropQueued(ctx, tx, t.ID); err != nil {
		return "", err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM timers WHERE id = ?", t.ID); err != nil {
		return "", fmt.Errorf("delete follow-up: %w", err)
	}
	return "", markDeleted(ctx, tx, t.BotID, t.ID, t.CreatedAt)
}

// slot is the next slot to put back. One that has passed would fire at once, and a wall time's may be
// from a zone the bot has left, so both are worked out again; every Nm has no zone.
func (t *timerImage) slot(now time.Time, next func(schedule string) (time.Time, error)) (*int64, error) {
	if t.Paused || t.NextRunAt == nil ||
		(*t.NextRunAt > now.UnixMilli() && strings.HasPrefix(t.Schedule, "every ")) {
		return t.NextRunAt, nil
	}
	at, err := next(t.Schedule)
	if err != nil {
		return nil, fmt.Errorf("next slot: %w", err)
	}
	return nullMs(at), nil
}

// parseImage is nil for "", no timer.
func parseImage(s string) (t *timerImage, err error) {
	if s != "" {
		err = json.Unmarshal([]byte(s), &t)
	}
	return t, err
}

// nameFree is why a routine other than id has the name, "" when none does.
func nameFree(ctx context.Context, tx *sql.Tx, botID, id int64, name string) (why string, err error) {
	err = checkName(ctx, tx, botID, id, name)
	if errors.Is(err, ErrRoutineName) {
		return "another routine has its name now", nil
	}
	return "", err
}
