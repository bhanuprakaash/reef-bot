// Package store keeps a home's data in one SQLite file. It holds the home's lock while open.
//
// One method per thing the chat does, each one transaction. An event's status is derived from its
// run (see migrations/001_chat.sql), so ending a run is one UPDATE and can't disagree with its events.
package store

import (
	"cmp"
	"context"
	"database/sql"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"modernc.org/sqlite"

	"reefbot/api"
)

//go:embed migrations/*.sql
var _migrations embed.FS

// _dsnParams as in atoll: WAL, foreign keys, wait on a busy lock, immediate transactions.
const _dsnParams = "_pragma=journal_mode(WAL)&_pragma=foreign_keys(ON)" +
	"&_pragma=busy_timeout(5000)&_txlock=immediate"

// _readDSNParams are the read pool's: deferred transactions take no write lock, and query_only fails
// any write. WAL is stored in the file, and foreign keys matter only to writes.
const _readDSNParams = "_pragma=busy_timeout(5000)&_pragma=query_only(1)&_txlock=deferred"

// Files under the home.
const (
	_lockFile   = "reef.lock"
	_dbFile     = "reef.db"
	_backupDir  = "backups"
	_upgradeDir = "upgrade"
	_keepBackup = 3
	_backupGlob = "reef-*-v*.db"
	// _maxAttempts: an event whose run was cut off this many times, with no wait for the internet
	// between, fails instead of running again.
	_maxAttempts = 3
)

var (
	// ErrLocked is returned by Open when another reefd holds the home.
	ErrLocked = errors.New("another reefd is using this home")
	// ErrRunEnded is returned when committing or failing a run that already ended.
	ErrRunEnded = errors.New("run already ended")
	// ErrNoBot is returned for a bot id that doesn't exist.
	ErrNoBot = errors.New("no such bot")
	// ErrOwnerSet is returned by FirstRun once the owner's name is set.
	ErrOwnerSet = errors.New("the owner's name is already set")
	// ErrBotName is returned when another bot already has the name, in any case.
	ErrBotName = errors.New("another bot already has that name")
	// ErrPinned is returned for a new pin when api.MostPinned bots or more are pinned.
	ErrPinned = errors.New("no more bots can be pinned")
)

// Store is an open home.
type Store struct {
	db   *sql.DB
	read *sql.DB // for the chat's and sidebar's reads: WAL lets them run beside a write
	lock *os.File
	zone string // this Mac's time zone, the default for a bot
}

// Bot is a bot as the sidebar lists it.
type Bot struct {
	ID           int64
	Name         string
	Persona      string
	Model        string
	Effort       string
	Look         string
	Colour       string
	Timezone     string    // an IANA name
	PinnedAt     time.Time // zero when not pinned
	Preview      string    // the text of the latest chat line, "" when none
	Running      bool      // it has an open chat run; a timer run works unseen
	LastActivity time.Time // the latest chat line's time, else the bot's creation
	Connections  []string  // the connections it may use; never nil
	Coding       string    // what it may do with jobs: "off", "explore" or "code"
	Web          bool      // it may search the web
	// LastBrief is when its latest outbox row with a brief was made (a brief, or a routine that
	// couldn't run); zero when none.
	LastBrief time.Time
	// NeedsYou is whether it waits for the owner: a pending card, or a setup question or a job's
	// question the owner has sent no message since.
	NeedsYou bool
}

// NewBot is what CreateBot stores.
type NewBot struct {
	Name    string
	Persona string
	Model   string
	Effort  string
	Look    string
	Colour  string
}

// BotPatch is a partial update: nil fields are left as they are. Pinned true pins the bot now
// unless it is pinned already; false unpins it.
type BotPatch struct {
	Name     *string
	Persona  *string
	Model    *string
	Effort   *string
	Look     *string
	Colour   *string
	Timezone *string
	Pinned   *bool
	// Connections replaces the bot's connections.
	Connections *[]string
	Coding      *string
	Web         *bool
}

// Event is an event a run took. Text is the owner's message, or for a card event the line that
// tells the bot how the card ended; a timer event has none.
type Event struct {
	ID     int64
	Source string // "chat", "card", "job", "start" or "timer"
	Text   string
	// At is when it was stored: an owner message's, when they sent it.
	At time.Time
	// Question is the id of the setup question an owner message answers, 0 for none.
	Question int64
	// Held is an owner message that skips a setup question while another one waits for its answer.
	// It starts no run: the next one is told of it.
	Held bool
}

// Claim is a run that just started: over every ready owner message of its bot, or over one timer
// event.
type Claim struct {
	RunID int64
	Bot   int64
	// Started is when the run started.
	Started time.Time
	Events  []Event // oldest first, never empty
	// Timer is the fire a timer run works, nil for a run over messages.
	Timer *Fire
	// Waits is the most server-error waits any of the events has had.
	Waits int
	// Next is when an event that is waiting becomes ready, set only when none is ready now.
	Next time.Time
	// The bot's settings and the owner's name when the run started.
	Persona  string
	Model    string
	Effort   string
	Timezone string
	Owner    string
	// Connections are the connections the bot may use.
	Connections []string
	// Coding is what the bot may do with jobs.
	Coding string
	// Web is whether the bot may search the web.
	Web bool
}

// Meta is what a committed run cost.
type Meta struct {
	CostUSD  float64
	Duration time.Duration
	Turns    int
}

// Usage is what a run's model calls used in all, and the run's place in its session.
type Usage struct {
	Input, CacheRead, CacheCreation, Output, Turn int
}

// Session is what a committed run records for the next run: the model session it ran in and what
// that session knew.
type Session struct {
	ID       string
	Tokens   int    // input tokens of its last model call, cache reads and writes included
	Base     int    // the same of the session's first model call, which its growth is measured from
	Mark     int64  // the bot's highest outbox id its last run's prompt was built from
	Date     string // YYYY-MM-DD in Timezone
	Timezone string
	Seen     map[string]string // memory file name -> hash, and the rest of <known> under one name, as the session last saw them
	System   string            // the hash of the system prompt its runs sent
	Outside  Reads             // what the session has read from outside
}

// The sources of an outside read. A connection's source is its name.
const (
	ReadSlack    = "slack"
	ReadGitHub   = "github"
	ReadResearch = "research" // a research job's report or log, read with jobs
	ReadExplore  = "explore"  // an explore job's report or log, read with jobs
	ReadArtifact = "artifact" // a file a job made, in the bot's artifacts
	ReadWeb      = "web"      // a WebSearch
	ReadChat     = "chat"     // earlier messages of the chat that are Exchange.Outside, or the open items
)

// ReadKinds are the sources in the order Reads keeps them.
var ReadKinds = []string{ReadSlack, ReadGitHub, ReadResearch, ReadExplore, ReadArtifact, ReadWeb, ReadChat}

// Reads is what a session read from outside: each source once, in ReadKinds. Empty when it read
// nothing from outside.
type Reads []string

// With is r with source added.
func (r Reads) With(source string) Reads {
	if slices.Contains(r, source) {
		return r
	}
	out := append(slices.Clone(r), source)
	slices.SortFunc(out, func(a, b string) int {
		return slices.Index(ReadKinds, a) - slices.Index(ReadKinds, b)
	})
	return out
}

// Last is a bot's last ended run, as the next run reads it. Session.ID is empty when there is none
// or it did not commit, which leaves no session to resume.
type Last struct {
	Session Session
	EndedAt time.Time
	// SpentUSD is what the session has cost so far, the sum of its runs' recorded costs. claude
	// reports a resumed session's total, so a resumed run's own cost is its total less this.
	SpentUSD float64
	// Turn is the run's place in its session, from 1.
	Turn int
}

// Exchange is what the owner said in one run and the bot's reply. A timer run's has no Say, but its
// Label (see Label) and, as its reply, the Closed lines of the items it closed above the text it
// told the owner. Outside is true when the run read from outside, or closed an item, whose summary
// an earlier run wrote from what it read; ReadChat alone doesn't count, so what one read taints ends
// with the exchanges of the run that made it.
type Exchange struct {
	Say     string
	Reply   string
	Label   string
	Outside bool
}

// _outside is Exchange.Outside of an outbox row.
const _outside = `(brief->>'closed' IS NOT NULL OR EXISTS (SELECT 1 FROM runs r, json_each(r.reads) j
	WHERE r.id = outbox.run_id AND j.value != '` + ReadChat + `'))`

// _asTold is an outbox row's text as the model is told it.
const _asTold = `concat_ws(char(10) || char(10),
	(SELECT group_concat('Closed: ' || value, char(10) ORDER BY key) FROM json_each(outbox.brief, '$.closed')),
	NULLIF(reply, ''))`

// Wait puts a run's events back to pending until Until. The run's try is given back, and Offline
// gives back every earlier one too: the limit on tries is for a run that takes reefd down, which
// one that ended in a wait did not, and quits in a long outage would add up to it. ServerError adds
// one to the events' server-error waits. With neither it nor Offline set, a routine's last outcome
// becomes waiting, which the owner reads as Claude's limit; Offline clears one left by a limit before
// it. Offline is recorded on a timer event until its next wait or BackOnline. Limited is when Claude
// refused the run's Model, zero for any other wait; a timer event of a bot that has moved to another
// model since doesn't wait.
type Wait struct {
	Until       time.Time
	Reason      string // the run's error
	ServerError bool
	Offline     bool
	Limited     time.Time
	Model       string
}

// Message is one line of the chat: an owner's event or a bot's outbox row.
type Message struct {
	ID      string // owner: the source id; bot: "r<run id>"
	FromBot bool
	Text    string
	Status  string // owner only: pending, running, done or failed
	Error   string
	At      time.Time
	// RetryAt is when a pending message that is waiting to run again is tried; zero otherwise.
	RetryAt time.Time
	// Brief is set on a timer run's row; Label is the timer's name.
	Brief *Brief
	Label string
	// Jobs are the jobs a run took that ended, as its reply's badge shows them.
	Jobs []JobBadge
	// Question is the id of the setup question an owner message answers, 0 for none.
	Question int64
}

// JobBadge is a job a run took and the state it ended in.
type JobBadge struct {
	ID    string `json:"id"`
	State string `json:"state"`
	Kind  string `json:"kind"`
	Goal  string `json:"goal"` // "" on a reply stored before badges had it
}

// Brief is what a timer run's outbox row records besides its text: the timer, the slot it was due,
// when it fired, when its run started, the sources it failed to read, read only part of or skipped
// the older part of, the summaries of the open items it closed, and why it couldn't run. Started is
// zero in a brief written before it was recorded.
type Brief struct {
	Timer   int64     `json:"timer"`
	Kind    string    `json:"kind"`
	Due     time.Time `json:"due"`
	Fired   time.Time `json:"fired"`
	Started time.Time `json:"started"`
	Failed  []string  `json:"failed"`
	Half    []string  `json:"half"`
	Skipped []string  `json:"skipped,omitempty"`
	Closed  []string  `json:"closed,omitempty"`
	Error   string    `json:"error,omitempty"`
	// Restarted is Fire.Restarted of the run's fire.
	Restarted bool `json:"restarted,omitempty"`
}

// Said is what a timer run left for the owner: its text, the sources it failed to read, read only
// part of or skipped the older part of, the items it closed, and the error of a run that couldn't
// run.
type Said struct {
	Reply   string
	Failed  []string
	Half    []string
	Skipped []string
	Closed  []string
	Error   string
	// Quiet says the rest is no reason to write to the owner; a closed item still is.
	Quiet bool
}

// Notice is a memory or progress save, or an item the chat closed, shown after the owner message its
// run answered.
type Notice struct {
	ID    int64
	After string // the ID of that message
	File  string // as the chat names it: "people.md", "progress/p1.md"
	Tool  string // the tool that saved it: "remember", "save_progress", "set_skill", …
	At    time.Time
}

// Chat is a bot's recent messages, oldest first, the notices, setup questions and cards after them,
// and its open run (0 when none).
type Chat struct {
	Messages []Message
	// More says a message older than the first of Messages exists.
	More      bool
	Notices   []Notice
	Questions []Question
	Cards     []Card
	// Timers are the bot's routines by name, then its follow-ups whose run hasn't ended, soonest first.
	Timers []Timer
	// Jobs are the bot's queued and running jobs and its 25 newest, newest first; JobCount is how
	// many jobs it has.
	Jobs     []Job
	JobCount int
	// Timezone is the bot's, which a brief's times are told in.
	Timezone string
	// OpenRun is the open chat run, 0 when none; a timer run works unseen.
	OpenRun int64
}

// Open locks home, refuses a database newer than it knows, backs up and migrates it, and recovers
// runs and jobs left open by a reefd that died or quit: holding the lock proves their process is
// gone.
func Open(ctx context.Context, home string) (*Store, error) {
	// The database is opened by URI, where a relative path would read as a host.
	home, err := filepath.Abs(home)
	if err != nil {
		return nil, fmt.Errorf("home: %w", err)
	}
	if err := os.MkdirAll(home, 0o700); err != nil {
		return nil, fmt.Errorf("create home: %w", err)
	}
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
	// SQLite creates a missing file as 0644 and gives its -wal and -shm files the same mode.
	path := filepath.Join(home, _dbFile)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		_ = lock.Close()
		return nil, fmt.Errorf("create db file: %w", err)
	}
	_ = f.Close()
	uri := url.URL{Scheme: "file", Path: path, RawQuery: _dsnParams}
	conn, err := sqlite.NewConnector(uri.String())
	if err != nil {
		_ = lock.Close()
		return nil, fmt.Errorf("open db: %w", err)
	}
	s := &Store{db: sql.OpenDB(conn), lock: lock, zone: localZone()}
	err = upgrade(ctx, s.db, home, _migrations)
	if err == nil {
		err = backfillZones(ctx, s.db, s.zone)
	}
	if err == nil {
		err = seedAvatar(ctx, s.db)
	}
	if err == nil {
		err = recoverRuns(ctx, s.db)
	}
	if err == nil {
		err = interruptJobs(ctx, s.db)
	}
	if err != nil {
		_ = s.Close()
		return nil, fmt.Errorf("open %s: %w", home, err)
	}
	readURI := url.URL{Scheme: "file", Path: path, RawQuery: _readDSNParams}
	readConn, err := sqlite.NewConnector(readURI.String())
	if err != nil {
		_ = s.Close()
		return nil, fmt.Errorf("open read db: %w", err)
	}
	s.read = sql.OpenDB(readConn)
	return s, nil
}

// Close frees the home for another reefd to open. Call it once, after the last query.
func (s *Store) Close() error {
	var readErr error
	if s.read != nil {
		readErr = s.read.Close()
	}
	return errors.Join(s.db.Close(), readErr, s.lock.Close())
}

func upgrade(ctx context.Context, db *sql.DB, home string, files fs.FS) error {
	err := migrate(ctx, db, files, func(v int) error { return backup(ctx, db, home, v) })
	if err != nil {
		return err
	}
	return settleBackups(home)
}

// migrate applies each embedded NNN_name.sql above user_version, in order, each in its own
// transaction that also sets user_version. before runs once, ahead of the first one, so a backup
// holds the database as it was before the update; a fresh database has nothing to back up.
func migrate(ctx context.Context, db *sql.DB, files fs.FS, before func(version int) error) error {
	entries, err := fs.ReadDir(files, "migrations")
	if err != nil {
		return fmt.Errorf("list migrations: %w", err)
	}
	var current int
	if err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&current); err != nil {
		return fmt.Errorf("read user_version: %w", err)
	}
	backedUp := current == 0
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if current > len(names) {
		return fmt.Errorf("the database is version %d but this reefd knows up to %d; install a newer Reef",
			current, len(names))
	}
	sort.Strings(names)
	for i, name := range names {
		n, err := strconv.Atoi(strings.SplitN(name, "_", 2)[0])
		if err != nil {
			return fmt.Errorf("migration %s: bad number: %w", name, err)
		}
		if n != i+1 {
			return fmt.Errorf("migration %s: want number %d", name, i+1)
		}
		if n <= current {
			continue
		}
		body, err := fs.ReadFile(files, "migrations/"+name)
		if err != nil {
			return fmt.Errorf("read %s: %w", name, err)
		}
		if !backedUp {
			if err := before(current); err != nil {
				return fmt.Errorf("before %s: %w", name, err)
			}
			backedUp = true
		}
		if err := apply(ctx, db, n, string(body)); err != nil {
			return fmt.Errorf("apply %s: %w", name, err)
		}
		current = n
	}
	return nil
}

func backup(ctx context.Context, db *sql.DB, home string, v int) error {
	dir := filepath.Join(home, _backupDir, _upgradeDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create backup dir: %w", err)
	}
	saved, err := backups(dir)
	if err != nil {
		return err
	}
	if len(saved) > 0 {
		return nil
	}
	path := filepath.Join(dir, fmt.Sprintf("reef-%d-v%d.db", time.Now().UnixMilli(), v))
	// A copy cut short by a crash or a cancel stays behind, so its name is fixed for the next start to
	// remove: VACUUM INTO refuses an existing file.
	tmp := filepath.Join(dir, "reef.db.tmp")
	if err := os.Remove(tmp); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove partial backup: %w", err)
	}
	// VACUUM INTO is a consistent copy under WAL; copying the file can miss pages still in the WAL.
	if _, err := db.ExecContext(ctx, "VACUUM INTO ?", tmp); err != nil {
		return fmt.Errorf("copy database: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("save backup: %w", err)
	}
	return nil
}

func settleBackups(home string) error {
	dir := filepath.Join(home, _backupDir)
	upgrading := filepath.Join(dir, _upgradeDir)
	saved, err := backups(upgrading)
	if err != nil {
		return err
	}
	if len(saved) == 0 {
		return nil
	}
	for _, name := range saved {
		if err := os.Rename(filepath.Join(upgrading, name), filepath.Join(dir, name)); err != nil {
			return fmt.Errorf("move backup: %w", err)
		}
	}
	// The 13-digit time leads each name, and ReadDir sorts by name, so name order is time order.
	all, err := backups(dir)
	if err != nil {
		return err
	}
	for _, name := range all[:max(0, len(all)-_keepBackup)] {
		if err := os.Remove(filepath.Join(dir, name)); err != nil {
			return fmt.Errorf("remove old backup: %w", err)
		}
	}
	return nil
}

func backups(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("list backups: %w", err)
	}
	var names []string
	for _, e := range entries {
		// The name alone, not the path: dir holds the home, which may contain pattern characters.
		if ok, _ := filepath.Match(_backupGlob, e.Name()); ok {
			names = append(names, e.Name())
		}
	}
	return names, nil
}

// backfillZones gives every bot that has no time zone yet (those from before the column) zone.
func backfillZones(ctx context.Context, db *sql.DB, zone string) error {
	_, err := db.ExecContext(ctx, "UPDATE bots SET timezone = ? WHERE timezone = ''", zone)
	if err != nil {
		return fmt.Errorf("backfill time zones: %w", err)
	}
	return nil
}

// recoverRuns ends every open run as 'interrupted'. Its events with attempts < _maxAttempts go back
// to pending (run_id NULL); the rest stay on it and so read as failed, and a routine's or follow-up's
// fire left so tells the owner, unless its timer was deleted or paused since (see routinePosts).
// A fire that may not run again (see goesBack) stays on its run too. Card events, held job ends and
// held starts always go back. Every fire then ready to run, put back or never taken, is marked
// restarted; one that a limit still holds is not, as the limit is what it waits for. Running it twice
// changes nothing the second time.
func recoverRuns(ctx context.Context, db *sql.DB) error {
	return inTx(ctx, db, func(tx *sql.Tx) error {
		spent, err := openFires(ctx, tx, _maxAttempts)
		if err != nil {
			return err
		}
		stopped, err := stoppedFires(ctx, tx)
		if err != nil {
			return err
		}
		for _, runID := range spent {
			if err = addBrief(ctx, tx, runID, "", Said{Error: "Couldn't run: interrupted"}, Meta{}); err != nil {
				return err
			}
			if err = setOutcome(ctx, tx, runID, _failed); err != nil {
				return err
			}
		}
		// A card's end, a held job end and a held start are told with the next message, however many
		// runs were cut off.
		_, err = tx.ExecContext(ctx, `UPDATE events SET run_id = NULL
			WHERE (attempts < ? OR source = 'card' OR (source IN ('job', 'start') AND payload->>'held'))
			AND run_id IN (SELECT id FROM runs WHERE ended_at IS NULL)
			AND run_id NOT IN (SELECT value FROM json_each(?))`, _maxAttempts, stopped)
		if err != nil {
			return fmt.Errorf("requeue events: %w", err)
		}
		_, err = tx.ExecContext(ctx, `UPDATE events SET payload = json_set(payload, '$.restarted', json('true'))
			WHERE source = 'timer' AND run_id IS NULL AND COALESCE(not_before, 0) <= ?`, nowMs())
		if err != nil {
			return fmt.Errorf("mark restarted fires: %w", err)
		}
		_, err = tx.ExecContext(ctx,
			"UPDATE runs SET ended_at = ?, error = 'interrupted' WHERE ended_at IS NULL", nowMs())
		if err != nil {
			return fmt.Errorf("end open runs: %w", err)
		}
		return nil
	})
}

// openFires are the open runs whose timer event has been tried at least minAttempts times.
func openFires(ctx context.Context, tx *sql.Tx, minAttempts int) ([]int64, error) {
	rows, err := tx.QueryContext(ctx, `SELECT run_id FROM events WHERE source = 'timer' AND attempts >= ?
		AND run_id IN (SELECT id FROM runs WHERE ended_at IS NULL)`, minAttempts)
	if err != nil {
		return nil, fmt.Errorf("find timer runs: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var runs []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan timer run: %w", err)
		}
		runs = append(runs, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("find timer runs: %w", err)
	}
	return runs, nil
}

// stoppedFires are the open timer runs whose fire may not run again (see goesBack), as a JSON array.
func stoppedFires(ctx context.Context, tx *sql.Tx) (string, error) {
	open, err := openFires(ctx, tx, 0)
	if err != nil {
		return "", err
	}
	stopped := []int64{}
	for _, id := range open {
		if back, err := goesBack(ctx, tx, id); err != nil {
			return "", err
		} else if !back {
			stopped = append(stopped, id)
		}
	}

	b, _ := json.Marshal(stopped)
	return string(b), nil
}

// Bots returns every bot: pinned ones first in pin order, then the rest by latest activity,
// newest first. This is the one place the sidebar's order is decided.
func (s *Store) Bots(ctx context.Context) ([]Bot, error) {
	var bots []Bot
	err := inTx(ctx, s.read, func(tx *sql.Tx) (err error) {
		bots, err = listBots(ctx, tx, 0)
		return err
	})
	return bots, err
}

// CreateBot stores a new bot and returns it. A greeting, unless "", is the bot's first message: a
// committed run with no events, no session and an empty prompt.
func (s *Store) CreateBot(ctx context.Context, n NewBot, greeting string) (Bot, error) {
	var b Bot
	err := inTx(ctx, s.db, func(tx *sql.Tx) (err error) {
		if err := checkBotName(ctx, tx, 0, n.Name); err != nil {
			return err
		}
		b, err = s.insertBot(ctx, tx, n, greeting)
		return err
	})
	return b, err
}

// checkBotName is ErrBotName when a bot other than id has the name. A bot that shares its name since
// before this rule keeps it: saving the name it has is no change.
func checkBotName(ctx context.Context, tx *sql.Tx, id int64, name string) error {
	rows, err := tx.QueryContext(ctx, "SELECT id, name FROM bots")
	if err != nil {
		return fmt.Errorf("find bot name: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var taken, own bool
	for rows.Next() {
		var other int64
		var used string
		if err := rows.Scan(&other, &used); err != nil {
			return fmt.Errorf("find bot name: %w", err)
		}
		// Compared here: SQLite folds the case of ASCII letters alone.
		if strings.EqualFold(strings.TrimSpace(used), strings.TrimSpace(name)) {
			own = own || other == id
			taken = taken || other != id
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("find bot name: %w", err)
	}
	if taken && !own {
		return ErrBotName
	}
	return nil
}

func (s *Store) insertBot(ctx context.Context, tx *sql.Tx, n NewBot, greeting string) (Bot, error) {
	now := nowMs()
	// A home made before 001 had AUTOINCREMENT still reuses the top id, so settings keeps the
	// highest id ever given.
	var id int64
	err := tx.QueryRowContext(ctx, `SELECT max(
		(SELECT coalesce(max(id), 0) FROM bots),
		(SELECT coalesce(max(CAST(value AS INTEGER)), 0) FROM settings WHERE key = 'last_bot_id')) + 1`).
		Scan(&id)
	if err == nil {
		_, err = tx.ExecContext(ctx, `INSERT INTO bots
			(id, name, persona, model, effort, look, colour, timezone, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			id, n.Name, n.Persona, n.Model, n.Effort, n.Look, n.Colour, s.zone, now)
	}
	if err == nil {
		_, err = tx.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES ('last_bot_id', ?)
			ON CONFLICT (key) DO UPDATE SET value = excluded.value`, id)
	}
	if err != nil {
		return Bot{}, fmt.Errorf("create bot: %w", err)
	}
	if greeting != "" {
		_, err = tx.ExecContext(ctx, `INSERT INTO runs (bot_id, started_at, ended_at)
			VALUES (?, ?, ?)`, id, now, now)
		if err == nil {
			_, err = tx.ExecContext(ctx, `INSERT INTO outbox
				(bot_id, run_id, prompt, reply, meta, created_at)
				VALUES (?, last_insert_rowid(), '', ?, '{}', ?)`, id, greeting, now)
		}
		if err != nil {
			return Bot{}, fmt.Errorf("store greeting: %w", err)
		}
	}
	bots, err := listBots(ctx, tx, id)
	if err != nil {
		return Bot{}, err
	}
	return bots[0], nil
}

// FirstRun sets the owner's name and returns the bot with the lowest id, the one a fresh home starts
// with, in one transaction. ErrOwnerSet, with nothing changed, when the name is already set;
// ErrNoBot, with the name not set, when there is no bot.
func (s *Store) FirstRun(ctx context.Context, owner string) (Bot, error) {
	var b Bot
	err := inTx(ctx, s.db, func(tx *sql.Tx) error {
		var set int
		err := tx.QueryRowContext(ctx,
			"SELECT count(*) FROM settings WHERE key = 'owner_name' AND value <> ''").Scan(&set)
		if err != nil {
			return fmt.Errorf("read owner name: %w", err)
		}
		if set > 0 {
			return ErrOwnerSet
		}
		var id int64
		err = tx.QueryRowContext(ctx, "SELECT id FROM bots ORDER BY id LIMIT 1").Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNoBot
		} else if err != nil {
			return fmt.Errorf("find first bot: %w", err)
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES ('owner_name', ?)
			ON CONFLICT (key) DO UPDATE SET value = excluded.value`, owner)
		if err != nil {
			return fmt.Errorf("set owner name: %w", err)
		}
		bots, err := listBots(ctx, tx, id)
		if err != nil {
			return err
		}
		b = bots[0]
		return nil
	})
	return b, err
}

// Persona returns the bot's persona as it is now. ErrNoBot when there is no such bot.
func (s *Store) Persona(ctx context.Context, id int64) (string, error) {
	var persona string
	err := s.db.QueryRowContext(ctx, "SELECT persona FROM bots WHERE id = ?", id).Scan(&persona)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return "", ErrNoBot
	case err != nil:
		return "", fmt.Errorf("read persona: %w", err)
	}
	return persona, nil
}

// UpdateBot applies the patch and returns the bot. ErrNoBot when there is none. A new time zone
// moves each unpaused routine to its next slot after now, as reslot says for the new zone; a
// follow-up is at an absolute time and stays.
func (s *Store) UpdateBot(ctx context.Context, id int64, p BotPatch, now time.Time,
	reslot func(t Timer, zone string, now time.Time) (time.Time, error)) (Bot, error) {
	var connections *string
	if p.Connections != nil {
		names, err := encodeNames(*p.Connections)
		if err != nil {
			return Bot{}, fmt.Errorf("encode connections: %w", err)
		}
		connections = &names
	}
	var b Bot
	err := inTx(ctx, s.db, func(tx *sql.Tx) error {
		var was, model string
		err := tx.QueryRowContext(ctx, "SELECT timezone, model FROM bots WHERE id = ?", id).Scan(&was, &model)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNoBot
		} else if err != nil {
			return fmt.Errorf("read time zone: %w", err)
		}
		if p.Name != nil {
			if err := checkBotName(ctx, tx, id, *p.Name); err != nil {
				return err
			}
		}
		if p.Pinned != nil && *p.Pinned {
			var count int
			var pinned bool
			err := tx.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(MAX(id = ?), 0) FROM bots
				WHERE pinned_at IS NOT NULL`, id).Scan(&count, &pinned)
			if err != nil {
				return fmt.Errorf("count pinned bots: %w", err)
			}
			if !pinned && count >= api.MostPinned {
				return ErrPinned
			}
		}
		res, err := tx.ExecContext(ctx, `UPDATE bots SET
			name = COALESCE(?, name), persona = COALESCE(?, persona), model = COALESCE(?, model),
			effort = COALESCE(?, effort), look = COALESCE(?, look), colour = COALESCE(?, colour),
			timezone = COALESCE(?, timezone), connections = COALESCE(?, connections),
			coding = COALESCE(?, coding), web = COALESCE(?, web),
			pinned_at = CASE ? WHEN 1 THEN COALESCE(pinned_at, ?) WHEN 0 THEN NULL ELSE pinned_at END
			WHERE id = ?`,
			p.Name, p.Persona, p.Model, p.Effort, p.Look, p.Colour, p.Timezone, connections, p.Coding,
			p.Web, p.Pinned, nowMs(), id)
		if err != nil {
			return fmt.Errorf("update bot: %w", err)
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			return errors.Join(ErrNoBot, err)
		}
		if p.Timezone != nil && *p.Timezone != was {
			if err := reslotRoutines(ctx, tx, id, *p.Timezone, now, reslot); err != nil {
				return err
			}
		}
		if p.Model != nil && *p.Model != model {
			if _, err := endLimit(ctx, tx, "bot_id = ?", id); err != nil { // the limit was the old model's
				return err
			}
		}
		bots, err := listBots(ctx, tx, id)
		if err != nil {
			return err
		}
		b = bots[0]
		return nil
	})
	return b, err
}

// DeleteBot removes the bot with its timers, cards, outbox, events, notices, setup questions, runs and
// jobs. ErrNoBot when there is none.
func (s *Store) DeleteBot(ctx context.Context, id int64) error {
	return inTx(ctx, s.db, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			"DELETE FROM notices WHERE after_event IN (SELECT id FROM events WHERE bot_id = ?)", id)
		if err != nil {
			return fmt.Errorf("delete bot's notices: %w", err)
		}
		_, err = tx.ExecContext(ctx,
			"DELETE FROM questions WHERE run_id IN (SELECT id FROM runs WHERE bot_id = ?)", id)
		if err != nil {
			return fmt.Errorf("delete bot's questions: %w", err)
		}
		for _, table := range []string{"timers", "cards", "outbox", "events", "runs", "jobs"} {
			if _, err := tx.ExecContext(ctx, "DELETE FROM "+table+" WHERE bot_id = ?", id); err != nil {
				return fmt.Errorf("delete bot's %s: %w", table, err)
			}
		}
		res, err := tx.ExecContext(ctx, "DELETE FROM bots WHERE id = ?", id)
		if err != nil {
			return fmt.Errorf("delete bot: %w", err)
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			return errors.Join(ErrNoBot, err)
		}
		return nil
	})
}

// OwnerName returns the owner's name, "" until it is set.
func (s *Store) OwnerName(ctx context.Context) (string, error) {
	var name string
	err := s.db.QueryRowContext(ctx, "SELECT value FROM settings WHERE key = 'owner_name'").Scan(&name)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("read owner name: %w", err)
	}
	return name, nil
}

// OwnerAvatar returns the owner's avatar as stored, "" if none.
func (s *Store) OwnerAvatar(ctx context.Context) (string, error) {
	var avatar string
	err := s.db.QueryRowContext(ctx, "SELECT value FROM settings WHERE key = 'owner_avatar'").Scan(&avatar)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("read owner avatar: %w", err)
	}
	return avatar, nil
}

// SidebarWidth returns the width the owner gave the sidebar, in px; 0 for none.
func (s *Store) SidebarWidth(ctx context.Context) (int, error) {
	var px int
	err := s.db.QueryRowContext(ctx, "SELECT CAST(value AS INTEGER) FROM settings WHERE key = 'sidebar_width'").Scan(&px)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, fmt.Errorf("read sidebar width: %w", err)
	}
	return px, nil
}

// SetSidebarWidth stores the sidebar's width; the caller has checked it.
func (s *Store) SetSidebarWidth(ctx context.Context, px int) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES ('sidebar_width', ?)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value`, strconv.Itoa(px))
	if err != nil {
		return fmt.Errorf("set sidebar width: %w", err)
	}
	return nil
}

// SetOwnerAvatar stores the owner's avatar; the caller has checked it.
func (s *Store) SetOwnerAvatar(ctx context.Context, avatar string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES ('owner_avatar', ?)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value`, avatar)
	if err != nil {
		return fmt.Errorf("set owner avatar: %w", err)
	}
	return nil
}

// SlackName returns the name Slack gives for the user or channel id, "" when no read has shown it.
func (s *Store) SlackName(ctx context.Context, id string) (string, error) {
	var name string
	err := s.db.QueryRowContext(ctx, "SELECT name FROM slack_names WHERE id = ?", id).Scan(&name)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("read slack name: %w", err)
	}
	return name, nil
}

// SetSlackNames keeps the names, by id, that a Slack read showed; the latest name of an id stays.
func (s *Store) SetSlackNames(ctx context.Context, names map[string]string) error {
	return inTx(ctx, s.db, func(tx *sql.Tx) error {
		for id, name := range names {
			_, err := tx.ExecContext(ctx, `INSERT INTO slack_names (id, name) VALUES (?, ?)
				ON CONFLICT (id) DO UPDATE SET name = excluded.name WHERE name != excluded.name`, id, name)
			if err != nil {
				return fmt.Errorf("set slack name: %w", err)
			}
		}
		return nil
	})
}

// AddMessage stores an owner's chat message as a pending event. The same id twice stores one.
func (s *Store) AddMessage(ctx context.Context, botID int64, id, text string) error {
	return s.AddAnswer(ctx, botID, id, text, 0)
}

// AddAnswer is AddMessage for a message that answers the setup question with this id, 0 for none.
func (s *Store) AddAnswer(ctx context.Context, botID int64, id, text string, question int64) error {
	_, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO events
		(bot_id, source, source_id, payload, created_at)
		VALUES (?, 'chat', ?, json_object('text', ?, 'question', ?), ?)`, botID, id, text, question, nowMs())
	if err != nil {
		return fmt.Errorf("add message: %w", err)
	}
	return nil
}

// Run kinds, as runs.kind records them.
const (
	KindChat  = "chat"
	KindTimer = "timer"
)

// Claim starts a run of the bot's kind and returns it. A chat run is over every ready owner message
// with the card events, the held skips, and the job ends and starts a failed run gave back, that wait
// for one; a job end or a start no run failed on begins one too. A timer run is over the oldest ready
// timer event, alone. An event is ready when it is pending and not waiting for its not_before. Next is the time an event of this kind that waits becomes ready. It returns a zero
// Claim, with Next set when such an event is waiting, when none is ready.
func (s *Store) Claim(ctx context.Context, botID int64, kind string) (Claim, error) {
	var c Claim
	err := inTx(ctx, s.db, func(tx *sql.Tx) error {
		now := nowMs()
		open, err := openQuestion(ctx, tx, botID)
		if err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT id, source, COALESCE(payload->>'text', ''), not_before,
			COALESCE(payload->>'held', 0), COALESCE(payload->>'question', 0), created_at
			FROM events WHERE bot_id = ? AND run_id IS NULL ORDER BY id`, botID)
		if err != nil {
			return fmt.Errorf("list pending: %w", err)
		}
		defer func() { _ = rows.Close() }()
		var events []Event
		var next int64
		var startsRun bool
		for rows.Next() {
			var e Event
			var notBefore sql.NullInt64
			var held bool
			var at int64
			if err := rows.Scan(&e.ID, &e.Source, &e.Text, &notBefore, &held, &e.Question, &at); err != nil {
				return fmt.Errorf("scan event: %w", err)
			}
			e.At = time.UnixMilli(at)
			if (e.Source == "timer") != (kind == KindTimer) {
				continue
			}
			if notBefore.Int64 > now {
				if next == 0 || notBefore.Int64 < next {
					next = notBefore.Int64
				}
				continue
			}
			e.Held = open.ID != 0 && e.Question != 0 && e.Question != open.ID && Skips(e.Text)
			events = append(events, e)
			startsRun = startsRun || e.Source == "chat" && !e.Held || (e.Source == "job" || e.Source == "start") && !held
		}
		if err := rows.Err(); err != nil {
			return fmt.Errorf("list pending: %w", err)
		}
		_ = rows.Close()
		switch {
		case kind == KindChat && startsRun:
			// The updates go before the messages.
			slices.SortStableFunc(events, func(a, b Event) int {
				return cmp.Compare(a.Source, b.Source) // "card" sorts before "chat", "job" and "start" after
			})
		case kind == KindTimer && len(events) > 0:
			first := events[0]
			events = []Event{first}
			var payload string
			err := tx.QueryRowContext(ctx, "SELECT payload FROM events WHERE id = ?", first.ID).
				Scan(&payload)
			if err == nil {
				c.Timer = new(Fire)
				err = json.Unmarshal([]byte(payload), c.Timer)
			}
			// The timer may have been edited since it fired. A deleted routine's queued fires are dropped
			// with it, so one with no row is a fire an earlier version put back; it runs as it fired.
			var skills string
			if err == nil {
				err = tx.QueryRowContext(ctx, "SELECT prompt, skills, schedule FROM timers WHERE id = ?",
					c.Timer.Timer).Scan(&c.Timer.Prompt, &skills, &c.Timer.Schedule)
				if errors.Is(err, sql.ErrNoRows) {
					err = nil
				} else if err == nil {
					c.Timer.Skills, err = decodeNames(skills)
				}
			}
			if err != nil {
				return fmt.Errorf("read timer event: %w", err)
			}
		default:
			// How cards ended, held skips, and job ends and starts a failed run gave back, wait for an
			// owner message and start no run alone.
			if next != 0 {
				c.Next = time.UnixMilli(next)
			}
			return nil
		}
		c.Events = events
		var connections string
		err = tx.QueryRowContext(ctx, `SELECT persona, model, effort, timezone, connections, coding, web,
			COALESCE((SELECT value FROM settings WHERE key = 'owner_name'), '') FROM bots WHERE id = ?`,
			botID).Scan(&c.Persona, &c.Model, &c.Effort, &c.Timezone, &connections, &c.Coding, &c.Web, &c.Owner)
		if err != nil {
			return fmt.Errorf("read settings: %w", err)
		}
		if c.Connections, err = decodeNames(connections); err != nil {
			return fmt.Errorf("read connections: %w", err)
		}
		res, err := tx.ExecContext(ctx,
			"INSERT INTO runs (bot_id, started_at, kind) VALUES (?, ?, ?)", botID, now, kind)
		if err != nil {
			return fmt.Errorf("start run: %w", err)
		}
		runID, err := res.LastInsertId()
		if err != nil {
			return fmt.Errorf("start run: %w", err)
		}
		for _, e := range events {
			_, err = tx.ExecContext(ctx,
				"UPDATE events SET run_id = ?, attempts = attempts + 1 WHERE id = ?", runID, e.ID)
			if err != nil {
				return fmt.Errorf("take events: %w", err)
			}
		}
		err = tx.QueryRowContext(ctx,
			"SELECT max(waits) FROM events WHERE run_id = ?", runID).Scan(&c.Waits)
		if err != nil {
			return fmt.Errorf("count waits: %w", err)
		}
		c.RunID, c.Bot, c.Started = runID, botID, time.UnixMilli(now)
		return nil
	})
	return c, err
}

// Commit ends the run with its reply and its session: the outbox row and the run's end in one
// transaction.
func (s *Store) Commit(ctx context.Context, runID int64, prompt, reply string, m Meta,
	sess Session) error {
	seen, err := json.Marshal(sess.Seen)
	if err != nil {
		return fmt.Errorf("encode files seen: %w", err)
	}
	reads, _ := json.Marshal(append(Reads{}, sess.Outside...))
	return inTx(ctx, s.db, func(tx *sql.Tx) error {
		if err := endRun(ctx, tx, runID, nil); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE runs SET session_id = ?, call_tokens = ?, base_tokens = ?,
			brief_mark = ?, local_date = ?, timezone = ?, files_seen = ?, system_hash = ?, outside = ?,
			reads = ? WHERE id = ?`,
			sess.ID, sess.Tokens, sess.Base, sess.Mark, sess.Date, sess.Timezone, string(seen), sess.System,
			len(sess.Outside) > 0, string(reads), runID)
		if err != nil {
			return fmt.Errorf("record session: %w", err)
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO outbox
			(bot_id, run_id, prompt, reply, meta, created_at, jobs)
			SELECT bot_id, id, ?, ?, json_object('usd', ?, 'ms', ?, 'turns', ?), ?,
			       (SELECT json_group_array(json_object('id', payload->>'job', 'state', payload->>'state',
			         'kind', (SELECT kind FROM jobs WHERE jobs.id = events.payload->>'job'),
			         'goal', (SELECT brief->>'goal' FROM jobs WHERE jobs.id = events.payload->>'job')))
			        FROM events WHERE run_id = runs.id AND source = 'job' HAVING count(*) > 0)
			FROM runs WHERE id = ?`,
			prompt, reply, m.CostUSD, m.Duration.Milliseconds(), m.Turns, nowMs(), runID)
		if err != nil {
			return fmt.Errorf("store reply: %w", err)
		}
		return nil
	})
}

// CommitTimer ends a timer run: its outbox row, what it wrote (its bookmarks and its ledger) and the
// run's end in one transaction. A nil or quiet said is a run with nothing to tell the owner, which
// leaves no row unless w closed an open item: then the row says what it closed. A routine's run that was
// deleted or paused while it worked ends and writes nothing else, and a failed one leaves no row: see
// routinePosts.
func (s *Store) CommitTimer(ctx context.Context, runID int64, prompt string, said *Said, w Wrote,
	m Meta) error {
	return inTx(ctx, s.db, func(tx *sql.Tx) error {
		if err := endRun(ctx, tx, runID, nil); err != nil {
			return err
		}
		posts, err := routinePosts(ctx, tx, runID)
		if err != nil || !posts {
			return err
		}
		open, err := openItems(ctx, tx, runID)
		if err != nil {
			return err
		}
		if err := w.write(ctx, tx, runID); err != nil {
			return err
		}
		reads, _ := json.Marshal(append(Reads{}, w.Reads...))
		if _, err := tx.ExecContext(ctx, "UPDATE runs SET reads = ? WHERE id = ?", string(reads), runID); err != nil {
			return fmt.Errorf("record reads: %w", err)
		}
		closed, err := closedLines(ctx, tx, runID, open)
		if err != nil {
			return err
		}
		if len(closed) == 0 && (said == nil || said.Quiet) {
			return setOutcome(ctx, tx, runID, _quiet)
		}
		if said == nil {
			said = &Said{}
		}
		said.Closed = closed
		if err := setOutcome(ctx, tx, runID, _told); err != nil {
			return err
		}
		return addBrief(ctx, tx, runID, prompt, *said, m)
	})
}

// FailTimer fails a timer run as Fail does and leaves its row in the same transaction, which tells
// the owner why it couldn't run, unless said is Quiet; a timer deleted or paused while it ran gets
// no row and no outcome (see routinePosts).
func (s *Store) FailTimer(ctx context.Context, runID int64, reason string, said Said) error {
	return inTx(ctx, s.db, func(tx *sql.Tx) error {
		if err := endRun(ctx, tx, runID, &reason); err != nil {
			return err
		}
		if err := setOutcome(ctx, tx, runID, _failed); err != nil || said.Quiet {
			return err
		}
		return addBrief(ctx, tx, runID, "", said, Meta{})
	})
}

// setOutcome records how the run's timer fire ended; a run with no timer event, or a timer's that
// can't post (see routinePosts), changes nothing.
func setOutcome(ctx context.Context, tx *sql.Tx, runID int64, outcome string) error {
	posts, err := routinePosts(ctx, tx, runID)
	if err != nil || !posts {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE timers SET last_outcome = ?, last_outcome_at = ?
		WHERE id = (SELECT payload->>'timer' FROM events WHERE run_id = ? AND source = 'timer')`,
		outcome, nowMs(), runID)
	if err != nil {
		return fmt.Errorf("record outcome: %w", err)
	}
	return nil
}

// goesBack is whether the events of a timer run that was cut off may run again. Not when it may not
// post (see routinePosts), nor when a later fire of its routine is queued, as after a sleep past the next
// slot: it would post a second, older brief beside that one. A Run now goes back all the same.
func goesBack(ctx context.Context, tx *sql.Tx, runID int64) (bool, error) {
	if posts, err := routinePosts(ctx, tx, runID); err != nil || !posts {
		return false, err
	}
	var overtaken bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM events e JOIN events q
		ON q.source = 'timer' AND q.run_id IS NULL AND q.id > e.id AND q.payload->>'timer' = e.payload->>'timer'
		WHERE e.run_id = ? AND e.source = 'timer' AND e.payload->>'kind' = 'routine'
		AND e.source_id NOT LIKE '%:now:%')`, runID).Scan(&overtaken)
	if err != nil {
		return false, fmt.Errorf("find a later fire: %w", err)
	}
	return !overtaken, nil
}

// routinePosts says whether the timer run may write: its timer must not be marked deleted (see
// deleteTimer), and a routine must not be paused, unless the owner started the run with Run now; only
// its event's source id, "<timer>:now:<ms>", says so. A run with no timer event may.
func routinePosts(ctx context.Context, tx *sql.Tx, runID int64) (bool, error) {
	var kind, sourceID string
	var timer int64
	var deleted bool
	err := tx.QueryRowContext(ctx, `SELECT source_id, payload->>'kind', payload->>'timer',
		payload->>'deleted' IS NOT NULL FROM events WHERE run_id = ? AND source = 'timer'`, runID).
		Scan(&sourceID, &kind, &timer, &deleted)
	if errors.Is(err, sql.ErrNoRows) {
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("read timer event: %w", err)
	}
	if deleted || kind != "routine" {
		return !deleted, nil
	}
	runNow := strings.HasPrefix(sourceID, strconv.FormatInt(timer, 10)+":now:")
	var posts bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM timers WHERE id = ? AND
		kind = 'routine' AND (paused = 0 OR ?))`, timer, runNow).Scan(&posts)
	if err != nil {
		return false, fmt.Errorf("read routine: %w", err)
	}
	return posts, nil
}

// addBrief stores the run's outbox row; the timer, the slot and the fire time come from its event,
// and the start from the run.
// A system timer's run leaves none, however it ended; nor does one of a timer that can't post.
func addBrief(ctx context.Context, tx *sql.Tx, runID int64, prompt string, said Said, m Meta) error {
	posts, err := routinePosts(ctx, tx, runID)
	if err != nil || !posts {
		return err
	}
	var payload string
	err = tx.QueryRowContext(ctx,
		"SELECT payload FROM events WHERE run_id = ? AND source = 'timer'", runID).Scan(&payload)
	var fire Fire
	if err == nil {
		err = json.Unmarshal([]byte(payload), &fire)
	}
	if err != nil {
		return fmt.Errorf("read timer event: %w", err)
	}
	if fire.Kind == TimerSystem {
		return nil
	}
	b := fire.Brief(said)
	var started int64
	err = tx.QueryRowContext(ctx, "SELECT started_at FROM runs WHERE id = ?", runID).Scan(&started)
	if err != nil {
		return fmt.Errorf("read run start: %w", err)
	}
	b.Started = time.UnixMilli(started)
	brief, err := json.Marshal(b)
	if err != nil {
		return fmt.Errorf("encode brief: %w", err)
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO outbox
		(bot_id, run_id, prompt, reply, meta, label, brief, created_at, seq)
		SELECT bot_id, id, ?, ?, json_object('usd', ?, 'ms', ?, 'turns', ?), ?, ?, ?,
		       (SELECT max(id) FROM events WHERE bot_id = runs.bot_id) + 0.5
		FROM runs WHERE id = ?`,
		prompt, said.Reply, m.CostUSD, m.Duration.Milliseconds(), m.Turns, fire.Name, string(brief),
		nowMs(), runID)
	if err != nil {
		return fmt.Errorf("store brief: %w", err)
	}
	return nil
}

// Repeats is whether the run's timer already told the owner that a run failed with reason, and since
// then no run of any bot reached Claude and the owner pressed no Run now of it, this run included:
// they get an answer, even when the next slot took the place of theirs (see FireDue).
func (s *Store) Repeats(ctx context.Context, runID int64, reason string) (bool, error) {
	var repeats bool
	// Ids of deleted timers are used again, so an older timer's events don't count. A run that costs
	// nothing says nothing of the internet: a tidy with nothing to do ends well without it.
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM events fire
		JOIN timers t ON t.id = fire.payload->>'timer'
		JOIN events e ON e.source = 'timer' AND e.payload->>'timer' = t.id AND e.created_at >= t.created_at
		JOIN runs told ON told.id = e.run_id JOIN outbox o ON o.run_id = told.id
		WHERE fire.run_id = ? AND fire.source = 'timer' AND told.error = ?
		AND NOT EXISTS (SELECT 1 FROM runs WHERE usd > 0 AND ended_at > told.ended_at)
		AND NOT EXISTS (SELECT 1 FROM events ask WHERE ask.source = 'timer' AND ask.run_id > told.id
			AND ask.payload->>'timer' = t.id AND ask.source_id LIKE '%:now:%'))`,
		runID, reason).Scan(&repeats)
	if err != nil {
		return false, fmt.Errorf("find earlier failure: %w", err)
	}
	return repeats, nil
}

// LastRun returns the bot's last ended chat run, a zero Last when it has none: a timer run never
// ends or replaces the chat's session.
func (s *Store) LastRun(ctx context.Context, botID int64) (Last, error) {
	var l Last
	var ended int64
	var seen, reads string
	err := s.db.QueryRowContext(ctx, `SELECT COALESCE(session_id, ''), ended_at,
		COALESCE(call_tokens, 0), COALESCE(base_tokens, 0), COALESCE(brief_mark, 0),
		COALESCE(turn_no, 1), COALESCE(local_date, ''), COALESCE(timezone, ''),
		COALESCE(files_seen, '{}'), COALESCE(system_hash, ''), COALESCE(reads, '[]'),
		COALESCE((SELECT sum(o.meta->>'usd') FROM outbox o JOIN runs s ON s.id = o.run_id
			WHERE s.session_id = runs.session_id), 0)
		FROM runs WHERE bot_id = ? AND kind = 'chat' AND ended_at IS NOT NULL
		ORDER BY id DESC LIMIT 1`, botID).
		Scan(&l.Session.ID, &ended, &l.Session.Tokens, &l.Session.Base, &l.Session.Mark, &l.Turn,
			&l.Session.Date, &l.Session.Timezone, &seen, &l.Session.System, &reads, &l.SpentUSD)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return Last{}, nil
	case err != nil:
		return Last{}, fmt.Errorf("read last run: %w", err)
	}
	l.EndedAt = time.UnixMilli(ended)
	if err := json.Unmarshal([]byte(seen), &l.Session.Seen); err != nil {
		return Last{}, fmt.Errorf("decode files seen: %w", err)
	}
	if err := json.Unmarshal([]byte(reads), &l.Session.Outside); err != nil {
		return Last{}, fmt.Errorf("decode outside reads: %w", err)
	}
	return l, nil
}

// ChatReads returns what the bot's committed chat runs have read from outside. LastRun has only the
// last run's, and none of a run that failed or waits.
func (s *Store) ChatReads(ctx context.Context, botID int64) (Reads, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT r.value FROM runs, json_each(runs.reads) r
		WHERE runs.bot_id = ? AND runs.kind = 'chat'`, botID)
	if err != nil {
		return nil, fmt.Errorf("list chat reads: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out Reads
	for rows.Next() {
		var source string
		if err := rows.Scan(&source); err != nil {
			return nil, fmt.Errorf("scan chat read: %w", err)
		}
		out = out.With(source)
	}
	return out, rows.Err()
}

// BriefMark returns the bot's highest outbox id, 0 when it has none. The mark is per bot because
// outbox ids are reused after another bot's rows are deleted.
func (s *Store) BriefMark(ctx context.Context, botID int64) (int64, error) {
	var mark int64
	if err := s.db.QueryRowContext(ctx, "SELECT COALESCE(max(id), 0) FROM outbox WHERE bot_id = ?", botID).Scan(&mark); err != nil {
		return 0, fmt.Errorf("read brief mark: %w", err)
	}
	return mark, nil
}

// BriefsSince returns the bot's briefs with an outbox id above after and up to upto, oldest first,
// as Exchanges returns them: a brief with no text and no closed item is none.
func (s *Store) BriefsSince(ctx context.Context, botID, after, upto int64) ([]Exchange, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+_asTold+`, label, brief->>'kind', `+_outside+` FROM outbox
		WHERE bot_id = ? AND brief IS NOT NULL AND `+_asTold+` != '' AND id > ? AND id <= ? ORDER BY id`,
		botID, after, upto)
	if err != nil {
		return nil, fmt.Errorf("list briefs: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Exchange
	for rows.Next() {
		var e Exchange
		var name, kind string
		if err := rows.Scan(&e.Reply, &name, &kind, &e.Outside); err != nil {
			return nil, fmt.Errorf("scan brief: %w", err)
		}
		e.Label = Label(kind, name)
		out = append(out, e)
	}
	return out, rows.Err()
}

// AddRunUsage records what the run's model calls used, failed runs too.
func (s *Store) AddRunUsage(ctx context.Context, runID int64, u Usage) error {
	_, err := s.db.ExecContext(ctx, `UPDATE runs SET input_tokens = ?, cache_read_tokens = ?,
		cache_creation_tokens = ?, output_tokens = ?, turn_no = ? WHERE id = ?`,
		u.Input, u.CacheRead, u.CacheCreation, u.Output, u.Turn, runID)
	if err != nil {
		return fmt.Errorf("record run usage: %w", err)
	}
	return nil
}

// Exchanges returns the bot's last n exchanges, oldest first: replies to the owner and briefs. The
// greeting answers no message, so it is none; nor is a brief with no text and no closed item.
func (s *Store) Exchanges(ctx context.Context, botID int64, n int) ([]Exchange, error) {
	found, err := s.newest(ctx, botID, n)
	if err != nil {
		return nil, err
	}
	out := make([]Exchange, len(found))
	for i, f := range found {
		out[len(found)-1-i] = f.Exchange
	}
	return out, nil
}

// Found is an exchange a search of the chat gives, and when it was posted. Tainted is wider than
// Outside: a run that read only ReadChat counts too, since a search reaches the whole chat and the
// run's reply may repeat an outside text's words long after the exchange they came from is out of
// sight, and so does one from before runs.reads.
type Found struct {
	Exchange
	At      time.Time
	Tainted bool
}

// SearchChat returns up to n of the bot's exchanges that hold any of words, in any case: those with
// more of them first, then the newest. A brief is searched by its reply, as its prompt was never in
// the chat. A word of up to 3 letters must stand alone or with an s, as "hr" is in "three". The words
// are matched here, not in SQL, whose lower() knows only ASCII.
func (s *Store) SearchChat(ctx context.Context, botID int64, words []string, n int) ([]Found, error) {
	all, err := s.newest(ctx, botID, -1)
	if err != nil {
		return nil, err
	}
	unique := map[string]bool{}
	for _, w := range words {
		unique[strings.ToLower(w)] = true
	}
	hits := map[int][]Found{}
	for _, f := range all {
		text := f.Reply
		if f.Label == "" {
			text = f.Say + "\n" + f.Reply
		}
		text = strings.ToLower(text)
		alone := map[string]bool{}
		for _, w := range strings.FieldsFunc(text, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsPunct(r) }) {
			alone[w] = true
		}
		count := 0
		for w := range unique {
			if alone[w] || alone[w+"s"] || utf8.RuneCountInString(w) > 3 && strings.Contains(text, w) {
				count++
			}
		}
		if count > 0 {
			hits[count] = append(hits[count], f)
		}
	}
	var out []Found
	for count := len(unique); count > 0; count-- {
		out = append(out, hits[count]...)
	}
	return out[:min(n, len(out))], nil
}

// newest returns the bot's exchanges, newest first: n of them, all for a negative n.
func (s *Store) newest(ctx context.Context, botID int64, n int) ([]Found, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT prompt, `+_asTold+` || COALESCE((SELECT
			CASE reply WHEN '' THEN '' ELSE char(10) || char(10) END || 'I asked: ' || q.question ||
			' (' || (SELECT group_concat(value, ' / ') FROM json_each(q.options)) || ')'
			FROM questions q WHERE q.run_id = outbox.run_id), ''), label, COALESCE(brief->>'kind', ''),
			`+_outside+`, created_at, brief->>'closed' IS NOT NULL OR
			COALESCE((SELECT reads FROM runs WHERE id = outbox.run_id), '') != '[]'
		FROM outbox WHERE bot_id = ? AND CASE WHEN brief IS NULL THEN prompt != '' ELSE `+_asTold+` != '' END
		ORDER BY id DESC LIMIT ?`, botID, n)
	if err != nil {
		return nil, fmt.Errorf("list exchanges: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Found
	for rows.Next() {
		var e Found
		var name, kind string
		var at int64
		if err := rows.Scan(&e.Say, &e.Reply, &name, &kind, &e.Outside, &at, &e.Tainted); err != nil {
			return nil, fmt.Errorf("scan exchange: %w", err)
		}
		if kind != "" {
			e.Label = Label(kind, name)
		}
		e.At = time.UnixMilli(at)
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list exchanges: %w", err)
	}
	return out, nil
}

// OwnerSaid returns the owner's chat messages of the bot's last n exchanges, oldest first: what they
// wrote, without the card, job and timer lines a run's prompt carries beside it.
func (s *Store) OwnerSaid(ctx context.Context, botID int64, n int) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT payload->>'text' FROM events
		WHERE bot_id = ? AND source = 'chat' AND run_id IN (SELECT run_id FROM outbox
			WHERE bot_id = ? AND brief IS NULL AND prompt != '' ORDER BY id DESC LIMIT ?)
		ORDER BY id`, botID, botID, n)
	if err != nil {
		return nil, fmt.Errorf("list owner messages: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var text string
		if err := rows.Scan(&text); err != nil {
			return nil, fmt.Errorf("scan owner message: %w", err)
		}
		out = append(out, text)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list owner messages: %w", err)
	}
	return out, nil
}

// Fail ends the run with reason; the owner's messages it took read as failed and are never retried.
// The card, job and start events it took go back to pending: the bot has not heard them. A job's end
// or a start is held for the owner's next message: a run at once would fail the same way while Claude
// stays blocked.
func (s *Store) Fail(ctx context.Context, runID int64, reason string) error {
	return inTx(ctx, s.db, func(tx *sql.Tx) error {
		if err := endRun(ctx, tx, runID, &reason); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE events SET run_id = NULL,
			payload = CASE source WHEN 'card' THEN payload ELSE json_set(payload, '$.held', json('true')) END
			WHERE run_id = ? AND source IN ('card', 'job', 'start')`, runID)
		if err != nil {
			return fmt.Errorf("requeue card, job and start events: %w", err)
		}
		return nil
	})
}

// Defer ends the run without a reply and puts its events back to pending, to be claimed again at
// w.Until, or sooner (see Wait and EndLimit), unless they may not run again (see goesBack). ErrRunEnded when it already ended.
func (s *Store) Defer(ctx context.Context, runID int64, w Wait) error {
	return inTx(ctx, s.db, func(tx *sql.Tx) error {
		if err := endRun(ctx, tx, runID, &w.Reason); err != nil {
			return err
		}
		back, err := goesBack(ctx, tx, runID)
		if err != nil || !back {
			return err
		}
		switch {
		case w.Offline:
			_, err = tx.ExecContext(ctx, `UPDATE timers SET last_outcome = NULL, last_outcome_at = NULL
				WHERE last_outcome = ? AND id =
				(SELECT payload->>'timer' FROM events WHERE run_id = ? AND source = 'timer')`, _waiting, runID)
			if err != nil {
				return fmt.Errorf("clear outcome: %w", err)
			}
		case !w.ServerError:
			if err := setOutcome(ctx, tx, runID, _waiting); err != nil {
				return err
			}
		}
		var limited *int64 // when Claude's limit put it back; EndLimit ends that wait alone
		if !w.Limited.IsZero() {
			limited = new(w.Limited.UnixMilli())
		}
		_, err = tx.ExecContext(ctx, `UPDATE events SET run_id = NULL,
			not_before = CASE WHEN source = 'timer' AND ? IS NOT NULL
				AND ? <> (SELECT model FROM bots WHERE id = events.bot_id) THEN NULL ELSE ? END,
			attempts = CASE WHEN ? THEN 0 ELSE attempts - 1 END, waits = waits + ?,
			payload = CASE source WHEN 'timer'
				THEN json_set(payload, '$.offline', json(?), '$.limited', ?) ELSE payload END
			WHERE run_id = ?`,
			limited, w.Model, w.Until.UnixMilli(), w.Offline, w.ServerError, strconv.FormatBool(w.Offline), limited, runID)
		if err != nil {
			return fmt.Errorf("requeue events: %w", err)
		}
		return nil
	})
}

// EndLimit lets the timer runs that a limit put back to wait before answered run at once, for every bot
// on the model: Claude has answered it since. It reports whether any waited.
func (s *Store) EndLimit(ctx context.Context, model string, answered time.Time) (bool, error) {
	return endLimit(ctx, s.db, `payload->>'limited' < ? AND bot_id IN (SELECT id FROM bots WHERE model = ?)`,
		answered.UnixMilli(), model)
}

// execer is a *sql.DB or a *sql.Tx.
type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func endLimit(ctx context.Context, db execer, where string, args ...any) (bool, error) {
	res, err := db.ExecContext(ctx, `UPDATE events
		SET not_before = NULL, payload = json_remove(payload, '$.limited')
		WHERE source = 'timer' AND run_id IS NULL AND payload->>'limited' IS NOT NULL AND `+where, args...)
	if err != nil {
		return false, fmt.Errorf("end wait for a limit: %w", err)
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// Model is the model the bot runs on.
func (s *Store) Model(ctx context.Context, botID int64) (string, error) {
	var model string
	if err := s.db.QueryRowContext(ctx, "SELECT model FROM bots WHERE id = ?", botID).Scan(&model); err != nil {
		return "", fmt.Errorf("read model: %w", err)
	}
	return model, nil
}

// AddNotice records that the run's tool saved file, or the line of a tool that saves none. The run must
// still hold its events: the notice belongs after the newest of its messages, or after the brief of a
// timer run.
func (s *Store) AddNotice(ctx context.Context, runID int64, tool, file string) error {
	return inTx(ctx, s.db, func(tx *sql.Tx) error { return addNotice(ctx, tx, runID, tool, file) })
}

func addNotice(ctx context.Context, tx *sql.Tx, runID int64, tool, file string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO notices
		(run_id, after_event, tool, file, created_at)
		VALUES (?, (SELECT max(id) FROM events WHERE run_id = ? AND source IN ('chat', 'timer', 'job', 'start')), ?, ?, ?)`,
		runID, runID, tool, file, nowMs())
	if err != nil {
		return fmt.Errorf("add notice: %w", err)
	}
	return nil
}

// Chat returns the bot's last limit messages, the notices and setup questions that follow them, the
// cards that follow them, are waiting, or ended since the first of them was made, and its open run.
// A notice that follows no message (see _afterID) comes with them when made since the first of them.
func (s *Store) Chat(ctx context.Context, botID int64, limit int) (Chat, error) {
	var c Chat
	err := inTx(ctx, s.read, func(tx *sql.Tx) error {
		var err error
		if c.Messages, c.More, err = messages(ctx, tx, botID, _newest, limit); err != nil {
			return err
		}
		// With no message only the cards still waiting show: a tidy's me.md card can be a bot's first.
		since := int64(math.MaxInt64)
		if len(c.Messages) > 0 {
			since = c.Messages[0].At.UnixMilli()
			if c.Notices, err = notices(ctx, tx, botID, idList(c.Messages), since); err != nil {
				return err
			}
			if c.Questions, err = questions(ctx, tx, botID, idList(c.Messages)); err != nil {
				return err
			}
		}
		// A card that ended since the window began may still be pending in the client, and a click on
		// it shows its outcome only from here.
		c.Cards, err = cards(ctx, tx, `WHERE c.bot_id = ? AND (c.state IN ('pending', 'answered')
			OR c.updated_at >= ? OR `+_afterID+` IN (SELECT value FROM json_each(?)))`,
			botID, since, idList(c.Messages))
		if err != nil {
			return err
		}
		err = tx.QueryRowContext(ctx,
			"SELECT id FROM runs WHERE bot_id = ? AND ended_at IS NULL AND kind = 'chat'", botID).Scan(&c.OpenRun)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("find open run: %w", err)
		}
		if c.Timers, err = botTimers(ctx, tx, botID); err != nil {
			return err
		}
		c.Jobs, err = jobs(ctx, tx, `WHERE bot_id = ? AND (state IN ('queued', 'running') OR id IN (SELECT id
			FROM jobs WHERE bot_id = ? ORDER BY created_at DESC, rowid DESC LIMIT 25))
			ORDER BY created_at DESC, rowid DESC`, botID, botID)
		if err != nil {
			return err
		}
		if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM jobs WHERE bot_id = ?", botID).Scan(&c.JobCount); err != nil {
			return fmt.Errorf("count jobs: %w", err)
		}
		c.Timezone, err = timezone(ctx, tx, botID)
		return err
	})
	return c, err
}

// Before returns up to limit of the bot's messages before the one with this id, oldest first, with
// the notices, setup questions and ended cards that follow them: pending and answered cards are in
// Chat already. Nothing, with no error, when no message of the bot has the id or it is the first.
func (s *Store) Before(ctx context.Context, botID int64, id string, limit int) (Chat, error) {
	var c Chat
	err := inTx(ctx, s.read, func(tx *sql.Tx) error {
		cur, err := find(ctx, tx, botID, id)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if c.Messages, c.More, err = messages(ctx, tx, botID, cur, limit); err != nil || len(c.Messages) == 0 {
			return err
		}
		ids := idList(c.Messages)
		if c.Notices, err = notices(ctx, tx, botID, ids, math.MaxInt64); err != nil {
			return err
		}
		if c.Questions, err = questions(ctx, tx, botID, ids); err != nil {
			return err
		}
		c.Cards, err = cards(ctx, tx, `WHERE c.bot_id = ? AND c.state NOT IN ('pending', 'answered')
			AND `+_afterID+` IN (SELECT value FROM json_each(?))`, botID, ids)
		if err != nil {
			return err
		}
		c.Timezone, err = timezone(ctx, tx, botID)
		return err
	})
	return c, err
}

// cursor is where a message sorts in the chat, and when it was made (unix ms).
type cursor struct {
	seq         float64 // a brief's can be fractional
	fromBot, id int64
	at          int64
}

// _newest sorts after every message.
var _newest = cursor{seq: math.MaxFloat64, fromBot: 2, id: math.MaxInt64, at: math.MaxInt64}

// _lines are the chat's messages. They sort by event id. A reply takes the id of the last event of
// its run, so it sorts right after what it answered and before any message sent while the run
// worked. A brief sorts where it was written, just after its bot's newest event then. Its ? are
// the time now and the bot's id twice.
const _lines = `SELECT e.source_id AS source_id, 0 AS from_bot, e.payload->>'text' AS text,
		       CASE WHEN e.run_id IS NULL THEN 'pending' WHEN r.ended_at IS NULL THEN 'running'
		            WHEN r.error IS NULL THEN 'done' ELSE 'failed' END AS status,
		       r.error AS error, e.created_at AS at,
		       CASE WHEN e.run_id IS NULL AND e.not_before > ? THEN e.not_before END AS retry_at,
		       '' AS label, NULL AS brief, NULL AS jobs, e.id AS seq, 0 AS id,
		       COALESCE(e.payload->>'question', 0) AS question
		FROM events e LEFT JOIN runs r ON r.id = e.run_id
		WHERE e.bot_id = ? AND e.source = 'chat'
		UNION ALL
		SELECT 'r' || o.run_id, 1, o.reply, '', NULL, o.created_at, NULL, o.label, o.brief, o.jobs,
		       COALESCE(o.seq, (SELECT max(id) FROM events
		                        WHERE run_id = o.run_id AND bot_id = o.bot_id
		                        AND source IN ('chat', 'timer', 'job', 'start')), 0), o.id, 0
		FROM outbox o WHERE o.bot_id = ?`

const _findQuery = `WITH lines AS (` + _lines + `)
		SELECT seq, from_bot, id, at FROM lines WHERE source_id = ?`

const _messagesQuery = `WITH lines AS (` + _lines + `)
		SELECT source_id, from_bot, text, status, error, at, retry_at, label, brief, jobs, question FROM (
			SELECT * FROM lines WHERE (seq, from_bot, id) < (?, ?, ?)
			ORDER BY seq DESC, from_bot DESC, id DESC LIMIT ?
		) ORDER BY seq, from_bot, id`

// find returns where the bot's message with this id sorts. sql.ErrNoRows when it has none.
func find(ctx context.Context, tx *sql.Tx, botID int64, id string) (cursor, error) {
	var cur cursor
	err := tx.QueryRowContext(ctx, _findQuery, nowMs(), botID, botID, id).
		Scan(&cur.seq, &cur.fromBot, &cur.id, &cur.at)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return cur, fmt.Errorf("find message: %w", err)
	}
	return cur, err
}

// messages reads the last limit of the bot's messages that sort before before, oldest first, and
// whether one more exists before them. It reads one extra to know.
func messages(ctx context.Context, tx *sql.Tx, botID int64, before cursor, limit int) ([]Message, bool, error) {
	rows, err := tx.QueryContext(ctx, _messagesQuery,
		nowMs(), botID, botID, before.seq, before.fromBot, before.id, limit+1)
	if err != nil {
		return nil, false, fmt.Errorf("list messages: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Message
	for rows.Next() {
		var m Message
		var runErr sql.NullString
		var at int64
		var retryAt sql.NullInt64
		var brief, badges sql.NullString
		err := rows.Scan(&m.ID, &m.FromBot, &m.Text, &m.Status, &runErr, &at, &retryAt, &m.Label,
			&brief, &badges, &m.Question)
		if err != nil {
			return nil, false, fmt.Errorf("scan message: %w", err)
		}
		if badges.Valid {
			if err := json.Unmarshal([]byte(badges.String), &m.Jobs); err != nil {
				return nil, false, fmt.Errorf("decode jobs: %w", err)
			}
		}
		if brief.Valid {
			m.Brief = new(Brief)
			if err := json.Unmarshal([]byte(brief.String), m.Brief); err != nil {
				return nil, false, fmt.Errorf("decode brief: %w", err)
			}
		}
		m.Error = runErr.String
		m.At = time.UnixMilli(at)
		if retryAt.Valid {
			m.RetryAt = time.UnixMilli(retryAt.Int64)
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, false, fmt.Errorf("list messages: %w", err)
	}
	if len(out) > limit {
		return out[1:], true, nil
	}
	return out, false, nil
}

func timezone(ctx context.Context, tx *sql.Tx, botID int64) (string, error) {
	var zone string
	err := tx.QueryRowContext(ctx, "SELECT timezone FROM bots WHERE id = ?", botID).Scan(&zone)
	if err != nil {
		return "", fmt.Errorf("read time zone: %w", err)
	}
	return zone, nil
}

// idList is the ids of messages as the JSON array the chat's queries filter by.
func idList(ms []Message) string {
	ids := []string{}
	for _, m := range ms {
		ids = append(ids, m.ID)
	}
	b, _ := json.Marshal(ids)
	return string(b)
}

// notices reads the bot's notices that follow one of the messages in ids (a JSON array, see
// idList), each after the owner message its run answered, which the notice stored when it was made:
// a run put back to wait or cut off no longer holds its events. It also reads those made from since
// (unix ms) that follow no message.
func notices(ctx context.Context, tx *sql.Tx, botID int64, ids string, since int64) ([]Notice, error) {
	rows, err := tx.QueryContext(ctx, `SELECT n.id, `+_afterID+`, n.file, n.tool, n.created_at
		FROM notices n JOIN events e ON e.id = n.after_event
		WHERE e.bot_id = ? AND (`+_afterID+` IN (SELECT value FROM json_each(?))
			OR (`+_afterID+` = '' AND n.created_at >= ?))
		ORDER BY n.id`, botID, ids, since)
	if err != nil {
		return nil, fmt.Errorf("list notices: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Notice
	for rows.Next() {
		var n Notice
		var at int64
		if err := rows.Scan(&n.ID, &n.After, &n.File, &n.Tool, &at); err != nil {
			return nil, fmt.Errorf("scan notice: %w", err)
		}
		n.At = time.UnixMilli(at)
		out = append(out, n)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list notices: %w", err)
	}
	return out, nil
}

// _skips is an owner message that Skips and names the setup question it passes over.
const _skips = `(lower(trim(payload->>'text')) = 'skip' AND COALESCE(payload->>'question', 0) <> 0)`

// _botsQuery's ? are the bot's id twice, 0 for every bot. A run that asked a setup question ended with
// the question on screen, so that is its line, not its empty reply. asks are the setup questions and the jobs
// waiting for an answer, each with the event it came after: the owner's next message ends the wait,
// unless it only skips another question. Such a skip is no line of its own while no run has it, as the
// question still waits below it.
const _botsQuery = `WITH lines AS (
			SELECT bot_id, payload->>'text' AS text, created_at AS at, 0 AS from_bot, id AS seq, 0 AS id
			FROM events WHERE source = 'chat' AND NOT (run_id IS NULL AND ` + _skips + `)
			UNION ALL SELECT bot_id, COALESCE((SELECT question FROM questions WHERE run_id = outbox.run_id),
			         CASE reply WHEN '' THEN COALESCE(brief->>'error', 'Closed: ' || (brief->>'$.closed[0]'), '')
			         ELSE reply END),
			       created_at, 1,
			       COALESCE(seq, (SELECT max(id) FROM events WHERE run_id = outbox.run_id
			                      AND bot_id = outbox.bot_id AND source IN ('chat', 'timer', 'job', 'start')), 0), id FROM outbox
		), latest AS (
			SELECT bot_id, text, at,
			       row_number() OVER (PARTITION BY bot_id ORDER BY seq DESC, from_bot DESC, id DESC) AS n
			FROM lines
		), asks AS (
			SELECT o.bot_id, q.id AS question,
			       (SELECT max(id) FROM events WHERE bot_id = o.bot_id AND run_id = q.run_id) AS seq
			FROM questions q JOIN outbox o ON o.run_id = q.run_id
			UNION ALL SELECT j.bot_id, 0, (SELECT id FROM events WHERE bot_id = j.bot_id AND source = 'job'
			                            AND source_id = j.id || ':' || j.run_no)
			FROM jobs j WHERE j.state = 'needs_input'
		)
		SELECT b.id, b.name, b.persona, b.model, b.effort, b.look, b.colour, b.timezone, b.pinned_at,
		       COALESCE(l.text, ''),
		       EXISTS (SELECT 1 FROM runs r WHERE r.bot_id = b.id AND r.ended_at IS NULL AND r.kind = 'chat'),
		       COALESCE(l.at, b.created_at), b.connections,
		       (SELECT max(created_at) FROM outbox WHERE bot_id = b.id AND brief IS NOT NULL), b.coding, b.web,
		       EXISTS (SELECT 1 FROM cards c WHERE c.bot_id = b.id AND c.state = 'pending')
		       OR EXISTS (SELECT 1 FROM asks a WHERE a.bot_id = b.id AND NOT EXISTS (
		                  SELECT 1 FROM events e WHERE e.bot_id = a.bot_id AND e.source = 'chat' AND e.id > a.seq
		                  AND NOT (` + _skips + ` AND e.payload->>'question' <> a.question)))
		FROM bots b LEFT JOIN latest l ON l.bot_id = b.id AND l.n = 1
		WHERE ? = 0 OR b.id = ?
		ORDER BY b.pinned_at IS NULL, b.pinned_at, COALESCE(l.at, b.created_at) DESC, b.id DESC`

// listBots reads the bot with this id, or every bot when id is 0, in sidebar order.
func listBots(ctx context.Context, tx *sql.Tx, id int64) ([]Bot, error) {
	rows, err := tx.QueryContext(ctx, _botsQuery, id, id)
	if err != nil {
		return nil, fmt.Errorf("list bots: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var bots []Bot
	for rows.Next() {
		var b Bot
		var pinned, lastBrief sql.NullInt64
		var activity int64
		var connections string
		err := rows.Scan(&b.ID, &b.Name, &b.Persona, &b.Model, &b.Effort, &b.Look, &b.Colour,
			&b.Timezone, &pinned, &b.Preview, &b.Running, &activity, &connections, &lastBrief, &b.Coding, &b.Web,
			&b.NeedsYou)
		if err != nil {
			return nil, fmt.Errorf("scan bot: %w", err)
		}
		if b.Connections, err = decodeNames(connections); err != nil {
			return nil, fmt.Errorf("read connections: %w", err)
		}
		if pinned.Valid {
			b.PinnedAt = time.UnixMilli(pinned.Int64)
		}
		if lastBrief.Valid {
			b.LastBrief = time.UnixMilli(lastBrief.Int64)
		}
		b.LastActivity = time.UnixMilli(activity)
		bots = append(bots, b)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list bots: %w", err)
	}
	return bots, nil
}

// encodeNames is names as the JSON array a column holds; nil is [].
func encodeNames(names []string) (string, error) {
	b, err := json.Marshal(append([]string{}, names...))
	return string(b), err
}

// decodeNames reads a JSON array of names; it never returns nil.
func decodeNames(column string) ([]string, error) {
	names := []string{}
	err := json.Unmarshal([]byte(column), &names)
	return names, err
}

// apply runs one migration unless user_version already covers it. The version is read inside the
// transaction, so two processes opening a fresh file apply it once.
func apply(ctx context.Context, db *sql.DB, version int, body string) error {
	return inTx(ctx, db, func(tx *sql.Tx) error {
		var current int
		if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&current); err != nil {
			return fmt.Errorf("read user_version: %w", err)
		}
		if current >= version {
			return nil
		}
		if _, err := tx.ExecContext(ctx, body); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "PRAGMA user_version = "+strconv.Itoa(version))
		return err
	})
}

// endRun ends an open run, failed with reason when it is not nil.
func endRun(ctx context.Context, tx *sql.Tx, runID int64, reason *string) error {
	res, err := tx.ExecContext(ctx,
		"UPDATE runs SET ended_at = ?, error = ? WHERE id = ? AND ended_at IS NULL",
		nowMs(), reason, runID)
	if err != nil {
		return fmt.Errorf("end run: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("end run: %w", err)
	}
	if n == 0 {
		return fmt.Errorf("run %d: %w", runID, ErrRunEnded)
	}
	return nil
}

func inTx(ctx context.Context, db *sql.DB, fn func(*sql.Tx) error) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// localZone is this Mac's IANA zone name. time.Local prints "Local" unless TZ is set, so the name
// comes from the /etc/localtime symlink; "UTC" when that fails.
func localZone() string {
	if name := time.Local.String(); name != "Local" {
		return name
	}
	target, err := os.Readlink("/etc/localtime")
	if _, name, ok := strings.Cut(target, "zoneinfo/"); err == nil && ok {
		return name
	}
	return "UTC"
}

func nowMs() int64 { return time.Now().UnixMilli() }
