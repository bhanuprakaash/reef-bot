package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"reefbot/api"
)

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
	for _, b := range was.Bookmarks {
		_, err := tx.ExecContext(ctx, `INSERT INTO bookmarks (timer_id, source, since, updated_at)
			VALUES (?, ?, ?, ?)`, id, b.Source, b.Since, b.UpdatedAt)
		if err != nil {
			return "", fmt.Errorf("put bookmark back: %w", err)
		}
	}
	return "", nil
}

// dropFollowup deletes a follow-up that has not run. A cancel keeps the row; an undo leaves none.
func dropFollowup(ctx context.Context, tx *sql.Tx, t *timerImage) (why string, err error) {
	var ran bool
	// A delete frees the id for a later timer, so an event older than this one is another's.
	err = tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM events WHERE source = 'timer'
		AND run_id IS NOT NULL AND payload->>'timer' = ? AND created_at >= ?)`, t.ID, t.CreatedAt).
		Scan(&ran)
	if err != nil {
		return "", fmt.Errorf("find its run: %w", err)
	}
	queued, err := hasQueued(ctx, tx, t.ID)
	if err != nil {
		return "", err
	}
	switch {
	case ran:
		return "it already ran", nil
	case t.NextRunAt == nil && !queued:
		return "it was cancelled since", nil
	}
	if err := dropQueued(ctx, tx, t.ID); err != nil {
		return "", err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM timers WHERE id = ?", t.ID); err != nil {
		return "", fmt.Errorf("delete follow-up: %w", err)
	}
	return "", nil
}

// slot is the next slot to put back. One that has passed would fire at once, so it moves on.
func (t *timerImage) slot(now time.Time, next func(schedule string) (time.Time, error)) (*int64, error) {
	if t.Paused || t.NextRunAt == nil || *t.NextRunAt > now.UnixMilli() {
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
