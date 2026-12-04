package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// FirstWindow is how far back a routine's first run reads a source: the time its bookmark starts
// at.
const FirstWindow = 24 * time.Hour

// Item is a thing a brief reported, as the model gave it.
type Item struct {
	ID      string `json:"id"`
	Summary string `json:"summary"`
	Status  string `json:"status"` // "open" or "resolved"
}

// Reported is an item in a bot's ledger, with when a brief first and last reported it.
type Reported struct {
	Item
	First time.Time
	Last  time.Time
}

// Wrote is what a committed timer run writes besides its brief, in the same transaction.
type Wrote struct {
	// Sources are a routine's sources: each without a bookmark gets one at the run's start minus
	// FirstWindow, the time its run was told to read from.
	Sources []string
	// Moved are the sources whose bookmark moves to the run's start.
	Moved []string
	// Items are what the run's briefs reported, and Resolved the ids it closed.
	Items    []Item
	Resolved []string
}

// Bookmarks returns the routine's bookmarks: the time it last read each source up to.
func (s *Store) Bookmarks(ctx context.Context, timerID int64) (map[string]time.Time, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT source, since FROM bookmarks WHERE timer_id = ?", timerID)
	if err != nil {
		return nil, fmt.Errorf("list bookmarks: %w", err)
	}
	defer func() { _ = rows.Close() }()
	marks := map[string]time.Time{}
	for rows.Next() {
		var source string
		var since int64
		if err := rows.Scan(&source, &since); err != nil {
			return nil, fmt.Errorf("scan bookmark: %w", err)
		}
		marks[source] = time.UnixMilli(since)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list bookmarks: %w", err)
	}
	return marks, nil
}

// OpenItems returns the bot's open ledger items, the first reported first.
func (s *Store) OpenItems(ctx context.Context, botID int64) ([]Reported, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, summary, status, first_reported, last_reported
		FROM ledger WHERE bot_id = ? AND status = 'open' ORDER BY first_reported, id`, botID)
	if err != nil {
		return nil, fmt.Errorf("list open items: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var items []Reported
	for rows.Next() {
		var r Reported
		var first, last int64
		if err := rows.Scan(&r.ID, &r.Summary, &r.Status, &first, &last); err != nil {
			return nil, fmt.Errorf("scan item: %w", err)
		}
		r.First, r.Last = time.UnixMilli(first), time.UnixMilli(last)
		items = append(items, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list open items: %w", err)
	}
	return items, nil
}

// write applies w for the timer run: its bookmarks and its bot's ledger.
func (w Wrote) write(ctx context.Context, tx *sql.Tx, runID int64) error {
	var timer, botID, started int64
	err := tx.QueryRowContext(ctx, `SELECT json_extract(e.payload, '$.timer'), r.bot_id, r.started_at
		FROM runs r JOIN events e ON e.run_id = r.id AND e.source = 'timer' WHERE r.id = ?`, runID).
		Scan(&timer, &botID, &started)
	if err != nil {
		return fmt.Errorf("read timer run: %w", err)
	}
	now := nowMs()
	for _, source := range w.Sources {
		_, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO bookmarks (timer_id, source, since,
			updated_at) SELECT ?, ?, ?, ? WHERE EXISTS (SELECT 1 FROM timers WHERE id = ?)`,
			timer, source, started-FirstWindow.Milliseconds(), now, timer)
		if err != nil {
			return fmt.Errorf("start bookmark: %w", err)
		}
	}
	for _, source := range w.Moved {
		_, err := tx.ExecContext(ctx, "UPDATE bookmarks SET since = ?, updated_at = ? "+
			"WHERE timer_id = ? AND source = ?", started, now, timer, source)
		if err != nil {
			return fmt.Errorf("move bookmark: %w", err)
		}
	}
	for _, i := range w.Items {
		_, err := tx.ExecContext(ctx, `INSERT INTO ledger (bot_id, id, summary, status, first_reported,
			last_reported) VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT (bot_id, id) DO UPDATE SET
			summary = excluded.summary, status = excluded.status,
			last_reported = excluded.last_reported`, botID, i.ID, i.Summary, i.Status, now, now)
		if err != nil {
			return fmt.Errorf("report item: %w", err)
		}
	}
	for _, id := range w.Resolved {
		_, err := tx.ExecContext(ctx,
			"UPDATE ledger SET status = 'resolved' WHERE bot_id = ? AND id = ?", botID, id)
		if err != nil {
			return fmt.Errorf("resolve item: %w", err)
		}
	}
	return nil
}
