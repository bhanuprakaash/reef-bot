package store

// settings.go is what Settings reads and writes beyond the bots: the owner's name and the
// personas that use it, what runs and jobs cost, and how each bot's latest tidy went.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math/rand/v2"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"reefbot/api"
)

// Cost is what one run or job cost: a job counts under the bot that started it, on the day it
// started.
type Cost struct {
	Bot int64
	At  time.Time
	USD float64
	Job bool
}

// RenameOwner sets the owner's name. With old set, it also replaces old, as a whole word, with the
// name in every bot's persona, in the same transaction. Memory is not the store's and stays as it
// is.
func (s *Store) RenameOwner(ctx context.Context, name, old string) error {
	return inTx(ctx, s.db, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES ('owner_name', ?)
			ON CONFLICT (key) DO UPDATE SET value = excluded.value`, name)
		if err != nil {
			return fmt.Errorf("set owner name: %w", err)
		}
		if old == "" || old == name {
			return nil
		}
		rows, err := tx.QueryContext(ctx, "SELECT id, persona FROM bots")
		if err != nil {
			return fmt.Errorf("read personas: %w", err)
		}
		changed := map[int64]string{}
		for rows.Next() {
			var id int64
			var persona string
			if err := rows.Scan(&id, &persona); err != nil {
				_ = rows.Close()
				return fmt.Errorf("read personas: %w", err)
			}
			if p := replaceWord(persona, old, name); p != persona {
				changed[id] = p
			}
		}
		err = rows.Err()
		_ = rows.Close()
		if err != nil {
			return fmt.Errorf("read personas: %w", err)
		}
		for id, persona := range changed {
			_, err := tx.ExecContext(ctx, "UPDATE bots SET persona = ? WHERE id = ?", persona, id)
			if err != nil {
				return fmt.Errorf("rename in persona: %w", err)
			}
		}
		return nil
	})
}

// AddRunUSD adds what part of the run cost, as claude reported it.
func (s *Store) AddRunUSD(ctx context.Context, runID int64, usd float64) error {
	_, err := s.db.ExecContext(ctx, "UPDATE runs SET usd = usd + ? WHERE id = ?", usd, runID)
	if err != nil {
		return fmt.Errorf("add run cost: %w", err)
	}
	return nil
}

// AddSendRun stores a Send click's run, already ended, with what it cost.
func (s *Store) AddSendRun(ctx context.Context, botID int64, usd float64) error {
	now := nowMs()
	_, err := s.db.ExecContext(ctx, `INSERT INTO runs (bot_id, started_at, ended_at, kind, usd)
		VALUES (?, ?, ?, 'send', ?)`, botID, now, now, usd)
	if err != nil {
		return fmt.Errorf("store send run: %w", err)
	}
	return nil
}

// Tidies is each bot's latest nightly tidy that ended or waits out a rate limit, by bot; a bot
// with none is left out. A deferred tidy's event has no run until it is claimed again, so the wait
// is read from the event, and a queued or running tidy counts for nothing yet.
func (s *Store) Tidies(ctx context.Context) ([]api.BotTidy, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT name, state, at, COALESCE(error, '') FROM (
			SELECT b.name, b.id,
				CASE WHEN e.run_id IS NULL THEN ? WHEN r.error IS NULL THEN ? ELSE ? END AS state,
				CASE WHEN e.run_id IS NULL THEN e.not_before ELSE r.ended_at END AS at, r.error,
				row_number() OVER (PARTITION BY e.bot_id ORDER BY e.id DESC) AS n
			FROM events e JOIN bots b ON b.id = e.bot_id LEFT JOIN runs r ON r.id = e.run_id
			WHERE e.source = 'timer' AND e.payload->>'kind' = ?
				AND (r.ended_at IS NOT NULL OR (e.run_id IS NULL AND e.not_before IS NOT NULL)))
		WHERE n = 1 ORDER BY id`,
		api.TidyRetrying, api.TidyOK, api.TidyFailed, TimerSystem)
	if err != nil {
		return nil, fmt.Errorf("read tidies: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []api.BotTidy{}
	for rows.Next() {
		var t api.BotTidy
		if err := rows.Scan(&t.Bot, &t.State, &t.At, &t.Error); err != nil {
			return nil, fmt.Errorf("read tidies: %w", err)
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// Costs lists the runs and jobs with a cost that started at since or later.
func (s *Store) Costs(ctx context.Context, since time.Time) ([]Cost, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT bot_id, started_at, usd, 0 FROM runs WHERE usd > 0 AND started_at >= ?
		UNION ALL
		SELECT bot_id, created_at, usd + verifier_usd, 1 FROM jobs
		WHERE usd + verifier_usd > 0 AND created_at >= ?`,
		since.UnixMilli(), since.UnixMilli())
	if err != nil {
		return nil, fmt.Errorf("read costs: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Cost
	for rows.Next() {
		var c Cost
		var at int64
		if err := rows.Scan(&c.Bot, &at, &c.USD, &c.Job); err != nil {
			return nil, fmt.Errorf("read costs: %w", err)
		}
		c.At = time.UnixMilli(at)
		out = append(out, c)
	}
	return out, rows.Err()
}

// Busy counts the runs of every kind that are open, and the jobs that are running.
func (s *Store) Busy(ctx context.Context) (runs, jobs int, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT
		(SELECT count(*) FROM runs WHERE ended_at IS NULL),
		(SELECT count(*) FROM jobs WHERE state = 'running')`).Scan(&runs, &jobs)
	if err != nil {
		return 0, 0, fmt.Errorf("count busy: %w", err)
	}
	return runs, jobs, nil
}

// replaceWord replaces old with `with` in s wherever old is a whole word: no letter or digit right
// before or after it. "Sam" changes in "Sam's" and "Sam," but not in "Samantha".
func replaceWord(s, old, with string) string {
	var b strings.Builder
	done := 0 // s[:done] is written
	for from := 0; ; {
		i := strings.Index(s[from:], old)
		if i < 0 {
			break
		}
		i += from
		end := i + len(old)
		before, _ := utf8.DecodeLastRuneInString(s[:i])
		after, _ := utf8.DecodeRuneInString(s[end:])
		if !wordRune(before) && !wordRune(after) {
			b.WriteString(s[done:i])
			b.WriteString(with)
			done = end
		}
		from = end
	}
	b.WriteString(s[done:])
	return b.String()
}

func wordRune(r rune) bool {
	return r != utf8.RuneError && (unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_')
}

// seedAvatar gives a home with no avatar one of api.Avatars at random.
func seedAvatar(ctx context.Context, db *sql.DB) error {
	_, err := db.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES ('owner_avatar', ?)
		ON CONFLICT (key) DO NOTHING`, api.Avatars[rand.IntN(len(api.Avatars))])
	if err != nil {
		return fmt.Errorf("seed owner avatar: %w", err)
	}
	return nil
}

// DefaultArtifactBudget is the most a bot's artifacts may hold, in bytes, while the setting
// artifact_budget is unset.
const DefaultArtifactBudget = 250 << 20

// ArtifactBudget returns the most a bot's artifacts may hold, in bytes.
func (s *Store) ArtifactBudget(ctx context.Context) (int64, error) {
	var v string
	err := s.db.QueryRowContext(ctx, "SELECT value FROM settings WHERE key = 'artifact_budget'").Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return DefaultArtifactBudget, nil
	}
	if err != nil {
		return 0, fmt.Errorf("read artifact budget: %w", err)
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("read artifact budget: %w", err)
	}
	return n, nil
}

// SetArtifactBudget sets the most a bot's artifacts may hold, in bytes.
func (s *Store) SetArtifactBudget(ctx context.Context, bytes int64) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES ('artifact_budget', ?)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value`, strconv.FormatInt(bytes, 10))
	if err != nil {
		return fmt.Errorf("set artifact budget: %w", err)
	}
	return nil
}
