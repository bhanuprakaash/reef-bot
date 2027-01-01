package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"syscall"

	"modernc.org/sqlite"
)

// LockHome takes the lock Open takes on home, for work on its files while no Store is open.
func LockHome(home string) (*os.File, error) {
	lock, err := os.OpenFile(filepath.Join(home, _lockFile), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("create lock file: %w", err)
	}
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = lock.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, fmt.Errorf("%w: %s", ErrLocked, home)
		}
		return nil, fmt.Errorf("lock home: %w", err)
	}
	return lock, nil
}

// StopUnfinished readies the database at path, a copy, to be a home's again: Open would take up what
// it had left to do, spending money and acting a second time. Its jobs, runs and waiting messages
// are stopped, and the next chat run starts a new session. A card's or job's end waits for the
// owner's next message. A job keeps its session, later turns and all: without one it takes no
// follow-up. Timers stay as they were, as after a Mac that was off since the copy: a reminder that
// came due since then runs once more rather than being lost, and a routine catches up by its usual
// rule. Nothing is sent or pushed by it.
func StopUnfinished(ctx context.Context, path string) (err error) {
	path, err = filepath.Abs(path)
	if err != nil {
		return fmt.Errorf("copied database: %w", err)
	}
	// mode=rw: a copy with no database must not become an empty one.
	uri := url.URL{Scheme: "file", Path: path, RawQuery: _dsnParams + "&mode=rw"}
	conn, err := sqlite.NewConnector(uri.String())
	if err != nil {
		return fmt.Errorf("open copied database: %w", err)
	}
	db := sql.OpenDB(conn)
	defer func() { err = errors.Join(err, db.Close()) }()
	// An older reefd's copy gets today's tables first, and a newer one's is refused.
	if err := migrate(ctx, db, _migrations, func(int) error { return nil }); err != nil {
		return err
	}
	return inTx(ctx, db, func(tx *sql.Tx) error {
		now := nowMs()
		for _, q := range []string{
			`UPDATE jobs SET state = 'stopped',
				report = CASE WHEN phase IS NULL THEN 'Stopped when a backup was restored.' ELSE report END,
				error = CASE WHEN phase IS NULL THEN error ELSE 'a backup was restored before its work was done' END,
				phase = NULL, ended_at = ?1, updated_at = ?1,
				started_at = CASE WHEN state = 'queued' THEN ?1 ELSE started_at END
				WHERE state IN ('queued', 'running', 'interrupted')`,
			`UPDATE events SET run_id = NULL WHERE source IN ('card', 'job', 'start')
				AND run_id IN (SELECT id FROM runs WHERE ended_at IS NULL)`,
			`UPDATE events SET payload = json_set(payload, '$.held', json('true'))
				WHERE source IN ('job', 'start') AND run_id IS NULL`,
			// No session is resumed: claude's own record of it holds what was said after the copy.
			`UPDATE runs SET session_id = NULL, error = iif(ended_at IS NULL, 'stopped', error),
				ended_at = COALESCE(ended_at, ?1)`,
			// A message no run has taken reads as stopped once it is on a stopped run.
			`INSERT INTO runs (bot_id, started_at, ended_at, error)
				SELECT DISTINCT bot_id, ?1, ?1, 'stopped' FROM events WHERE source = 'chat' AND run_id IS NULL`,
			`UPDATE events SET run_id = (SELECT max(id) FROM runs WHERE runs.bot_id = events.bot_id)
				WHERE source = 'chat' AND run_id IS NULL`,
		} {
			if _, err := tx.ExecContext(ctx, q, now); err != nil {
				return fmt.Errorf("stop unfinished work: %w", err)
			}
		}
		return nil
	})
}
