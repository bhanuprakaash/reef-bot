package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"time"
)

// FirstWindow is how far back a routine's first run reads a source: the time its bookmark starts
// at.
const FirstWindow = 24 * time.Hour

// LookBack is the furthest back a routine's run reads a source or a channel, whatever its bookmark
// says: after a long pause or an outage a run skips what is older. It covers a weekly routine's whole
// week: 7 days, and the half interval its slot may fire late.
const LookBack = 11 * 24 * time.Hour

const (
	// _ledgerAge is how long after it was last reported an open item stays in a run's ledger, and
	// _ledgerItems how many open items a run's ledger holds. The rest stay in the table, unread.
	_ledgerAge   = 30 * 24 * time.Hour
	_ledgerItems = 50
)

var (
	// _slackStamp and _slackTS are the two forms of a Slack item's id: the minute it was asked, and
	// the connector's Message TS, seconds then microseconds.
	_slackStamp = regexp.MustCompile(`^slack:([^:]+):(\d{4}-\d\d-\d\dT\d\d:\d\d)`)
	_slackTS    = regexp.MustCompile(`^slack:([^:]+):(\d+)\.\d+$`)
)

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
	// Moved are the bookmarks that move to the run's start, by source: "slack", or "slack:<channel>",
	// which has no row until its first move.
	Moved []string
	// Items are what the run's briefs reported and the items it closed, in the order of its calls.
	Items []Item
	// Reads is what the run read from outside.
	Reads Reads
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

// slackMinute is the channel and the UTC minute a Slack item's id says it was asked, and whether
// the id is in stamp form.
func slackMinute(id string) (channel string, minute time.Time, stamp, ok bool) {
	if m := _slackStamp.FindStringSubmatch(id); m != nil {
		t, err := time.Parse("2006-01-02T15:04", m[2])
		return m[1], t, true, err == nil
	}
	if m := _slackTS.FindStringSubmatch(id); m != nil {
		sec, err := strconv.ParseInt(m[2], 10, 64)
		return m[1], time.Unix(sec, 0).UTC().Truncate(time.Minute), false, err == nil
	}
	return "", time.Time{}, false, false
}

// SlackAsked is when a Slack item's id says it was asked; false for any other id.
func SlackAsked(id string) (time.Time, bool) {
	_, minute, _, ok := slackMinute(id)
	return minute, ok
}

// SameSlackItem says whether two ids are one Slack item: one in stamp form and one in ts form of
// the same channel and UTC minute, or two in one form that are equal. Two ts ids of one minute are
// two messages. A Gmail id, or one in neither form, is never the same as another.
func SameSlackItem(a, b string) bool {
	ca, ma, stampA, oka := slackMinute(a)
	cb, mb, stampB, okb := slackMinute(b)
	if !oka || !okb || ca != cb {
		return false
	}
	if stampA == stampB {
		return a == b
	}
	return ma.Equal(mb)
}

// OpenItems returns the bot's open ledger items last reported in the past 30 days, the 50 most
// recently reported first.
func (s *Store) OpenItems(ctx context.Context, botID int64) ([]Reported, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, summary, status, first_reported, last_reported
		FROM ledger WHERE bot_id = ? AND status = 'open' AND last_reported >= ?
		ORDER BY last_reported DESC, id LIMIT ?`,
		botID, nowMs()-_ledgerAge.Milliseconds(), _ledgerItems)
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
		_, err := tx.ExecContext(ctx, `INSERT INTO bookmarks (timer_id, source, since, updated_at)
			SELECT ?, ?, ?, ? WHERE EXISTS (SELECT 1 FROM timers WHERE id = ?)
			ON CONFLICT (timer_id, source) DO UPDATE SET since = excluded.since,
			updated_at = excluded.updated_at`, timer, source, started, now, timer)
		if err != nil {
			return fmt.Errorf("move bookmark: %w", err)
		}
	}
	told, err := closedSince(ctx, tx, botID, started)
	if err != nil {
		return err
	}
	for _, i := range w.Items {
		// The run read its ledger before the owner closed this in the chat, so its word is the older.
		if slices.ContainsFunc(told, func(id string) bool { return id == i.ID || SameSlackItem(id, i.ID) }) {
			continue
		}
		id, err := sameOpenItem(ctx, tx, botID, i.ID)
		if err != nil {
			return err
		}
		i.ID = id
		_, err = tx.ExecContext(ctx, `INSERT INTO ledger (bot_id, id, summary, status, first_reported,
			last_reported) VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT (bot_id, id) DO UPDATE SET
			summary = excluded.summary, status = excluded.status,
			last_reported = excluded.last_reported`, botID, i.ID, i.Summary, i.Status, now, now)
		if err != nil {
			return fmt.Errorf("report item: %w", err)
		}
	}
	return nil
}

// CloseItem resolves the bot's open item at once, for the chat run, and leaves its summary, which says
// why, as a notice. It is false, with nothing written, when the item is no longer open. last_reported
// becomes the time of the close, for closedSince.
func (s *Store) CloseItem(ctx context.Context, runID, botID int64, i Item) (closed bool, err error) {
	err = inTx(ctx, s.db, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE ledger SET status = 'resolved', summary = ?, last_reported = ?
			WHERE bot_id = ? AND id = ? AND status = 'open'`, i.Summary, nowMs(), botID, i.ID)
		if err != nil {
			return fmt.Errorf("close item: %w", err)
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			return err
		}
		closed = true
		return addNotice(ctx, tx, runID, "resolve_item", i.Summary)
	})
	return closed && err == nil, err
}

// ClosedFor is the lines of the items the chat closed for the messages the run holds, by this run or
// by one before it that was put back.
func (s *Store) ClosedFor(ctx context.Context, runID int64) ([]string, error) {
	var list string
	err := s.read.QueryRowContext(ctx, `SELECT json_group_array(file ORDER BY id) FROM notices
		WHERE tool = 'resolve_item' AND after_event IN (SELECT id FROM events WHERE run_id = ?)`, runID).Scan(&list)
	if err != nil {
		return nil, fmt.Errorf("list the chat's closed items: %w", err)
	}
	var lines []string
	_ = json.Unmarshal([]byte(list), &lines)
	return lines, nil
}

// closedSince is the ids of the bot's items resolved after since: for a timer run, by the chat while
// it ran, as a bot has one timer run at a time.
func closedSince(ctx context.Context, tx *sql.Tx, botID, since int64) ([]string, error) {
	var list string
	err := tx.QueryRowContext(ctx, `SELECT json_group_array(id) FROM ledger
		WHERE bot_id = ? AND status = 'resolved' AND last_reported >= ?`, botID, since).Scan(&list)
	if err != nil {
		return nil, fmt.Errorf("list closed items: %w", err)
	}
	var ids []string
	_ = json.Unmarshal([]byte(list), &ids)
	return ids, nil
}

// openItems is the ids of every open item of the run's bot, oldest first, as a JSON array.
func openItems(ctx context.Context, tx *sql.Tx, runID int64) (string, error) {
	var ids string
	err := tx.QueryRowContext(ctx, `SELECT json_group_array(id ORDER BY rowid) FROM ledger
		WHERE status = 'open' AND bot_id = (SELECT bot_id FROM runs WHERE id = ?)`, runID).Scan(&ids)
	if err != nil {
		return "", fmt.Errorf("list open items: %w", err)
	}
	return ids, nil
}

// closedLines is the summary each of the run's bot's items in open, a JSON array of ids, was resolved
// with since, in its order.
func closedLines(ctx context.Context, tx *sql.Tx, runID int64, open string) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT l.summary FROM json_each(?) o JOIN ledger l ON l.id = o.value
		WHERE l.status = 'resolved' AND l.bot_id = (SELECT bot_id FROM runs WHERE id = ?) ORDER BY o.key`, open, runID)
	if err != nil {
		return nil, fmt.Errorf("list closed items: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var lines []string
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			return nil, fmt.Errorf("scan item: %w", err)
		}
		lines = append(lines, line)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list closed items: %w", err)
	}
	return lines, nil
}

// sameOpenItem is the id the bot's open item that is the same Slack item as id goes by: id itself
// when it is open or no open item is the same.
func sameOpenItem(ctx context.Context, tx *sql.Tx, botID int64, id string) (string, error) {
	channel, _, _, ok := slackMinute(id)
	if !ok {
		return id, nil
	}
	rows, err := tx.QueryContext(ctx, `SELECT id FROM ledger WHERE bot_id = ? AND status = 'open'
		AND instr(id, ?) = 1 ORDER BY id`, botID, "slack:"+channel+":")
	if err != nil {
		return "", fmt.Errorf("list open items: %w", err)
	}
	defer func() { _ = rows.Close() }()
	same := id
	for rows.Next() {
		var open string
		if err := rows.Scan(&open); err != nil {
			return "", fmt.Errorf("scan item: %w", err)
		}
		if open == id {
			return id, nil
		}
		if same == id && SameSlackItem(open, id) {
			same = open
		}
	}
	if err := rows.Err(); err != nil {
		return "", fmt.Errorf("list open items: %w", err)
	}
	return same, nil
}
