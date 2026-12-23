package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ErrAsked is returned when a run asks a second question: a run asks one.
var ErrAsked = errors.New("the run already asked")

// Question is a setup question a run asked with the ask tool, shown after the run's reply.
type Question struct {
	ID       int64
	After    string // the ID of the run's reply
	Question string
	Options  []string
	Answer   string // the run's reply: an answer to something else the owner asked
	N        int    // which question this is
	Total    int    // how many the bot plans
	At       time.Time
}

// AddQuestion stores the question the run asked. ErrAsked when the run already asked one.
func (s *Store) AddQuestion(ctx context.Context, runID int64, q Question) error {
	options, err := json.Marshal(q.Options)
	if err != nil {
		return fmt.Errorf("encode options: %w", err)
	}
	res, err := s.db.ExecContext(ctx, `INSERT INTO questions (run_id, question, options, answer, n, total, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?) ON CONFLICT (run_id) DO NOTHING`,
		runID, q.Question, string(options), q.Answer, q.N, q.Total, nowMs())
	if err != nil {
		return fmt.Errorf("add question: %w", err)
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return ErrAsked
	}
	return nil
}

// Answer is what the run answered beside its question, and whether the run asked one.
func (s *Store) Answer(ctx context.Context, runID int64) (answer string, asked bool, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT answer FROM questions WHERE run_id = ?`, runID).Scan(&answer)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("read answer: %w", err)
	}
	return answer, true, nil
}

// OpenQuestion is the setup question the bot's last reply asked, with its place alone (ID, N, Total);
// zero when that reply asked none. A routine's message in between is no reply, so it hides none.
func (s *Store) OpenQuestion(ctx context.Context, botID int64) (Question, error) {
	return openQuestion(ctx, s.db, botID)
}

func openQuestion(ctx context.Context, db rower, botID int64) (Question, error) {
	return questionPlace(ctx, db, `run_id = (SELECT run_id FROM outbox WHERE bot_id = ? AND brief IS NULL ORDER BY id DESC LIMIT 1)`,
		botID)
}

// AskedQuestion is the bot's setup question with this id, with its place alone; zero when there is
// none.
func (s *Store) AskedQuestion(ctx context.Context, botID, id int64) (Question, error) {
	return questionPlace(ctx, s.db, `id = ? AND run_id IN (SELECT id FROM runs WHERE bot_id = ?)`, id, botID)
}

// Skips is whether an owner's message is the Skip button's: it passes over a setup question.
func Skips(text string) bool { return strings.EqualFold(strings.TrimSpace(text), "skip") }

type rower interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func questionPlace(ctx context.Context, db rower, where string, args ...any) (Question, error) {
	var q Question
	err := db.QueryRowContext(ctx, "SELECT id, n, total FROM questions WHERE "+where, args...).
		Scan(&q.ID, &q.N, &q.Total)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return Question{}, fmt.Errorf("read question: %w", err)
	}
	return q, nil
}

// questions reads the bot's questions whose run left a reply that is one of the messages in ids (a
// JSON array, see idList).
func questions(ctx context.Context, tx *sql.Tx, botID int64, ids string) ([]Question, error) {
	rows, err := tx.QueryContext(ctx, `SELECT q.id, 'r' || q.run_id, q.question, q.options, q.n, q.total,
		q.created_at FROM questions q JOIN outbox o ON o.run_id = q.run_id
		WHERE o.bot_id = ? AND 'r' || q.run_id IN (SELECT value FROM json_each(?)) ORDER BY q.id`, botID, ids)
	if err != nil {
		return nil, fmt.Errorf("list questions: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Question
	for rows.Next() {
		var q Question
		var options string
		var at int64
		if err := rows.Scan(&q.ID, &q.After, &q.Question, &options, &q.N, &q.Total, &at); err != nil {
			return nil, fmt.Errorf("scan question: %w", err)
		}
		if err := json.Unmarshal([]byte(options), &q.Options); err != nil {
			return nil, fmt.Errorf("decode options: %w", err)
		}
		q.At = time.UnixMilli(at)
		out = append(out, q)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list questions: %w", err)
	}
	return out, nil
}
