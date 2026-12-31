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

// Job states, as the API names them. A job is queued until a slot is free, running while its session
// works, then ends as one of the others; needs_input, done, failed, stuck, limited and stopped can
// be followed up.
const (
	JobQueued      = api.JobQueued
	JobRunning     = api.JobRunning
	JobNeedsInput  = api.JobNeedsInput
	JobDone        = api.JobDone
	JobFailed      = api.JobFailed
	JobStuck       = api.JobStuck
	JobLimited     = api.JobLimited
	JobInterrupted = api.JobInterrupted
	JobStopped     = api.JobStopped
)

var (
	// ErrNoRepo is returned for a repo id that doesn't exist.
	ErrNoRepo = errors.New("no such repo")
	// ErrBusy is returned by QueueFollowUp when the job is queued or running.
	ErrBusy = errors.New("job is busy")
)

// Phases of a running code job after its session. "" is the session itself.
const (
	PhaseVerifying = "verifying"
	PhasePushing   = "pushing"
)

// Code jobs are one pool and explore and research jobs the other. In each, a queued follow-up (it
// has a session) goes before a new job, then the oldest first.
const _jobColumns = `id, bot_id, kind, brief, repo, state, COALESCE(session_id, ''), branch, base,
	run_no, usd + verifier_usd, COALESCE(last_activity, ''), COALESCE(report, ''), COALESCE(error, ''),
	COALESCE(verdict, ''), COALESCE(checks, ''), COALESCE(verifier, ''), remote, COALESCE(push, ''),
	COALESCE(pr, ''), follow_ups, created_at, COALESCE(started_at, created_at), last_event_at,
	COALESCE(ended_at, 0),
	COALESCE(phase, ''), COALESCE(verified_sha, ''), COALESCE(model, ''),
	CASE WHEN state = 'queued' THEN (SELECT count(*) FROM jobs q WHERE q.state = 'queued'
		AND (q.kind = 'code') = (jobs.kind = 'code')
		AND (COALESCE(q.session_id, '') = '', q.created_at, q.rowid) <
			(COALESCE(jobs.session_id, '') = '', jobs.created_at, jobs.rowid)) ELSE 0 END`

// Job is a job: code, explore or research.
type Job struct {
	ID           string
	Bot          int64
	Kind         string // "code", "explore" or "research"
	Brief        string // the bot's brief, JSON
	Repo         string // the repo's path; "" for a research job
	State        string
	Session      string // the model session, "" until the model's first reply
	Branch       string
	Base         string // the commit it started from
	RunNo        int    // 1, and one more for each follow-up
	USD          float64
	LastActivity string
	Report       string
	Error        string
	Verdict      string
	Checks       string // JSON
	Verifier     string
	Remote       string    // the push URL taken at start; "" for an explore job or a repo with no origin
	Push         string    // how the push went: the PR's URL, or why there is none
	PR           string    // the PR's URL once one is open, kept across runs
	FollowUps    []string  // the owner's words of each follow-up, oldest first
	Answered     [][]int64 // the owner message ids each follow-up answers, in FollowUps' order; none before they were kept
	Created      time.Time
	Started      time.Time // when its current run left the queue, or was stopped in it (then Ended too); Created until its first does
	LastEvent    time.Time
	Ended        time.Time // zero while the job works or waits
	Phase        string    // PhaseVerifying or PhasePushing while a running code job is past its session; "" otherwise
	VerifiedSHA  string    // the commit the verifier passed; read only in PhasePushing
	Model        string    // what its latest run works on; "" before the first one
	Ahead        int       // the queued jobs of any bot in its pool that start before this one; 0 unless it is queued
}

// NewJob is a job a start makes. Key is what a retried run makes again.
type NewJob struct {
	ID, Key, Kind, Brief, Repo, RepoName, Branch, Base, Remote string
	Bot                                                        int64
}

// JobEnd is how a run of a job ended. Verdict, Checks (JSON) and Verifier are what the verifier
// found, empty when it did not run; USD is what the verifier cost. Push and PR are what the push left, or
// why there was none, empty when the run never got to it: they keep the job's earlier ones.
type JobEnd struct {
	State    string
	Report   string
	Error    string
	Verdict  string
	Checks   string
	Verifier string
	Push     string
	PR       string
	USD      float64
	// Artifacts are the names of the artifacts the job's end added to its bot's or updated, each a notice.
	Artifacts []string
	// Uncommitted are the names of artifacts the job's end wrote whose commit failed, each a notice.
	Uncommitted []string
}

// Repo is a repo a job may work in.
type Repo struct {
	ID   int64
	Name string // the folder's name
	Path string
}

// JobByKey returns the job a start with this key made, ok false when there is none.
func (s *Store) JobByKey(ctx context.Context, key string) (j Job, ok bool, err error) {
	jobs, err := s.jobs(ctx, "WHERE start_key = ?", key)
	if err != nil || len(jobs) == 0 {
		return Job{}, false, err
	}
	return jobs[0], true, nil
}

// Job returns the bot's job. ok is false when the bot has none by this id.
func (s *Store) Job(ctx context.Context, bot int64, id string) (j Job, ok bool, err error) {
	jobs, err := s.jobs(ctx, "WHERE bot_id = ? AND id = ?", bot, id)
	if err != nil || len(jobs) == 0 {
		return Job{}, false, err
	}
	return jobs[0], true, nil
}

// BotJobs returns the bot's jobs, oldest first.
func (s *Store) BotJobs(ctx context.Context, bot int64) ([]Job, error) {
	return s.jobs(ctx, "WHERE bot_id = ? ORDER BY created_at, rowid", bot)
}

// JobsBefore returns up to n of the bot's jobs, newest first, that are older than the job before, or
// the newest when before is "". Nothing when before is not the bot's job.
func (s *Store) JobsBefore(ctx context.Context, bot int64, before string, n int) ([]Job, error) {
	if before == "" {
		return s.jobs(ctx, "WHERE bot_id = ? ORDER BY created_at DESC, rowid DESC LIMIT ?", bot, n)
	}
	return s.jobs(ctx, `WHERE bot_id = ? AND (created_at, rowid) < (SELECT created_at, rowid FROM jobs
		WHERE bot_id = ? AND id = ?) ORDER BY created_at DESC, rowid DESC LIMIT ?`, bot, bot, before, n)
}

// StoppedJobs returns every bot's stopped jobs.
func (s *Store) StoppedJobs(ctx context.Context) ([]Job, error) {
	return s.jobs(ctx, "WHERE state = 'stopped'")
}

// QueuedBots returns each bot with a queued job once, in no set order, so the queue can redraw
// every place that moved.
func (s *Store) QueuedBots(ctx context.Context) ([]int64, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT DISTINCT bot_id FROM jobs WHERE state = 'queued'")
	if err != nil {
		return nil, fmt.Errorf("list bots with queued jobs: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var bots []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan bot: %w", err)
		}
		bots = append(bots, id)
	}
	return bots, rows.Err()
}

// JobIDs returns the id of every job in any state, so a leftover checkout can be told from a
// job's own.
func (s *Store) JobIDs(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id FROM jobs")
	if err != nil {
		return nil, fmt.Errorf("list job ids: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan job id: %w", err)
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// RepoByJob maps a job's id to its repo, in any state; a job with no repo is not in the map.
func (s *Store) RepoByJob(ctx context.Context) (map[string]string, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id, repo FROM jobs WHERE repo != ''")
	if err != nil {
		return nil, fmt.Errorf("list job repos: %w", err)
	}
	defer func() { _ = rows.Close() }()
	repos := map[string]string{}
	for rows.Next() {
		var id, repo string
		if err := rows.Scan(&id, &repo); err != nil {
			return nil, fmt.Errorf("scan job repo: %w", err)
		}
		repos[id] = repo
	}
	return repos, rows.Err()
}

// EndedJobs returns the bot's jobs that last ended before t.
func (s *Store) EndedJobs(ctx context.Context, bot int64, t time.Time) ([]Job, error) {
	return s.jobs(ctx, "WHERE bot_id = ? AND ended_at IS NOT NULL AND ended_at < ?", bot, t.UnixMilli())
}

// AddJob stores a queued job, and saves its repo under RepoName unless it is saved already, in one
// transaction: a job made in a repo is never stored without it. A research job has none.
func (s *Store) AddJob(ctx context.Context, n NewJob) error {
	now := nowMs()
	return inTx(ctx, s.db, func(tx *sql.Tx) error {
		if n.Repo != "" { // a research job has no repo
			_, err := tx.ExecContext(ctx, `INSERT INTO repos (name, path, created_at) VALUES (?, ?, ?)
				ON CONFLICT (path) DO NOTHING`, n.RepoName, n.Repo, now)
			if err != nil {
				return fmt.Errorf("add repo: %w", err)
			}
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO jobs (id, bot_id, start_key, kind, brief, repo, state,
			branch, base, remote, created_at, updated_at, last_event_at)
			VALUES (?, ?, ?, ?, ?, ?, 'queued', ?, ?, ?, ?, ?, ?)`,
			n.ID, n.Bot, n.Key, n.Kind, n.Brief, n.Repo, n.Branch, n.Base, n.Remote, now, now, now)
		if err != nil {
			return fmt.Errorf("add job: %w", err)
		}
		return nil
	})
}

// StartQueued starts queued jobs, a waiting follow-up first and then the oldest, while fewer than
// code code jobs and fewer than other explore and research jobs run, and returns them.
func (s *Store) StartQueued(ctx context.Context, code, other int) ([]Job, error) {
	var started []Job
	err := inTx(ctx, s.db, func(tx *sql.Tx) error {
		for _, pool := range []struct {
			code bool
			most int
		}{{true, code}, {false, other}} {
			var running int
			err := tx.QueryRowContext(ctx, "SELECT count(*) FROM jobs WHERE state = 'running' AND (kind = 'code') = ?",
				pool.code).Scan(&running)
			if err != nil {
				return fmt.Errorf("count running jobs: %w", err)
			}
			if running >= pool.most {
				continue
			}
			js, err := jobs(ctx, tx, `WHERE state = 'queued' AND (kind = 'code') = ?
				ORDER BY COALESCE(session_id, '') = '', created_at, rowid LIMIT ?`, pool.code, pool.most-running)
			if err != nil {
				return err
			}
			for _, j := range js {
				if err := markRunning(ctx, tx, j.ID); err != nil {
					return err
				}
			}
			started = append(started, js...)
		}
		return nil
	})
	return started, err
}

// followUp is an entry of a job's follow_ups. A row from before the ids were kept holds the words alone.
type followUp struct {
	Words string  `json:"words"`
	Owner []int64 `json:"owner"`
}

func (f *followUp) UnmarshalJSON(b []byte) error {
	if len(b) > 0 && b[0] == '"' {
		return json.Unmarshal(b, &f.Words)
	}
	type plain followUp
	return json.Unmarshal(b, (*plain)(f))
}

// QueueFollowUp queues the job's next run with the owner's words, and keeps the ids of the owner
// messages it answers: ErrBusy when it is queued or running. Why the last run had no push is
// dropped, as it isn't this run's. Its ended_at is cleared, so the tidy leaves its folder while it waits.
func (s *Store) QueueFollowUp(ctx context.Context, bot int64, id, words string, owner []int64) (Job, error) {
	var j Job
	err := inTx(ctx, s.db, func(tx *sql.Tx) error {
		found, err := jobs(ctx, tx, "WHERE bot_id = ? AND id = ?", bot, id)
		if err != nil || len(found) == 0 {
			return errors.Join(sql.ErrNoRows, err)
		}
		j = found[0]
		if j.State == JobQueued || j.State == JobRunning {
			return ErrBusy
		}
		entry, err := json.Marshal(followUp{Words: words, Owner: owner})
		if err != nil {
			return fmt.Errorf("encode follow-up: %w", err)
		}
		now := nowMs()
		_, err = tx.ExecContext(ctx, `UPDATE jobs SET state = 'queued', run_no = run_no + 1,
			follow_ups = json_insert(follow_ups, '$[#]', json(?)), error = NULL, push = pr, ended_at = NULL,
			last_activity = NULL, last_event_at = ?, updated_at = ? WHERE id = ?`, string(entry), now, now, id)
		if err != nil {
			return fmt.Errorf("queue follow-up: %w", err)
		}
		j.RunNo++
		j.State = JobQueued
		j.FollowUps = append(j.FollowUps, words)
		j.Answered = append(j.Answered, owner)
		return nil
	})
	return j, err
}

// RunJob puts an interrupted job back to running. Its last activity stays, as it says whether the run
// made a tool call before it was cut off.
func (s *Store) RunJob(ctx context.Context, id string) error {
	return inTx(ctx, s.db, func(tx *sql.Tx) error { return markRunning(ctx, tx, id) })
}

func markRunning(ctx context.Context, tx *sql.Tx, id string) error {
	now := nowMs()
	_, err := tx.ExecContext(ctx, `UPDATE jobs SET state = 'running', error = NULL, ended_at = NULL,
		started_at = CASE WHEN state = 'queued' THEN ? ELSE started_at END,
		last_event_at = ?, updated_at = ? WHERE id = ?`, now, now, now, id)
	if err != nil {
		return fmt.Errorf("start job: %w", err)
	}
	return nil
}

// interruptJobs marks every job a stopped reefd left running as interrupted. Open runs it, so any
// job running after Open is new.
func interruptJobs(ctx context.Context, db *sql.DB) error {
	_, err := db.ExecContext(ctx, "UPDATE jobs SET state = 'interrupted', updated_at = ? WHERE state = 'running'", nowMs())
	if err != nil {
		return fmt.Errorf("interrupt jobs: %w", err)
	}
	return nil
}

// InterruptedJobs returns every interrupted job.
func (s *Store) InterruptedJobs(ctx context.Context) ([]Job, error) {
	var found []Job
	err := inTx(ctx, s.db, func(tx *sql.Tx) (err error) {
		found, err = jobs(ctx, tx, "WHERE state = 'interrupted' ORDER BY created_at, rowid")
		return err
	})
	return found, err
}

// SetJobSession records the model session the job works in.
func (s *Store) SetJobSession(ctx context.Context, id, session string) error {
	return s.setJob(ctx, "session_id = ?", id, session)
}

// SetJobModel records the model the job's run works on.
func (s *Store) SetJobModel(ctx context.Context, id, model string) error {
	return s.setJob(ctx, "model = ?", id, model)
}

// SetJobActivity records the job's latest tool call.
func (s *Store) SetJobActivity(ctx context.Context, id, activity string) error {
	return s.setJob(ctx, "last_activity = ?", id, activity)
}

// SetJobUSD records what the job's own session has cost in all: claude reports a resumed session's
// total. The verifiers' cost is EndJob's, kept apart so a follow-up's total can't erase it.
func (s *Store) SetJobUSD(ctx context.Context, id string, usd float64) error {
	return s.setJob(ctx, "usd = ?", id, usd)
}

// SetJobPR records the URL of the open PR of the job, "" for none.
func (s *Store) SetJobPR(ctx context.Context, id, pr string) error {
	return s.setJob(ctx, "pr = ?", id, pr)
}

// AddJobReport adds more to the end of the job's report.
func (s *Store) AddJobReport(ctx context.Context, id, more string) error {
	return s.setJob(ctx, "report = report || ?", id, more)
}

// JobBeat records that the job's session sent a message.
func (s *Store) JobBeat(ctx context.Context, id string) error {
	return s.setJob(ctx, "last_event_at = ?", id, nowMs())
}

func (s *Store) setJob(ctx context.Context, set, id string, arg any) error {
	_, err := s.db.ExecContext(ctx, "UPDATE jobs SET "+set+", updated_at = ? WHERE id = ?", arg, nowMs(), id)
	if err != nil {
		return fmt.Errorf("update job: %w", err)
	}
	return nil
}

// SetJobPhase moves a running code job to phase and keeps what its run has so far, in one write:
// the end's report, verdict, checks and verifier text, what the verifier cost, and sha as the commit
// it passed when that is not empty. last_activity becomes the phase, for the step Work shows. A job
// that is not running, because it was stopped, is left as it is. A restart then resumes at the phase.
func (s *Store) SetJobPhase(ctx context.Context, id, phase string, end JobEnd, sha string) error {
	now := nowMs()
	_, err := s.db.ExecContext(ctx, `UPDATE jobs SET phase = ?, last_activity = ?, report = ?,
		verdict = NULLIF(?, ''), checks = NULLIF(?, ''), verifier = NULLIF(?, ''), verifier_usd = verifier_usd + ?,
		verified_sha = COALESCE(NULLIF(?, ''), verified_sha), updated_at = ? WHERE id = ? AND state = 'running'`,
		phase, phase, end.Report, end.Verdict, end.Checks, end.Verifier, end.USD, sha, now, id)
	if err != nil {
		return fmt.Errorf("set job phase: %w", err)
	}
	return nil
}

// StopJob stops a queued or running job and returns the job's state before; "" when it was neither,
// which it leaves alone. In its session it gets report, our code's words; past it, it keeps its
// report, verdict and checks, and its error is why and what was cut. Nothing later overwrites stopped.
func (s *Store) StopJob(ctx context.Context, bot int64, id, report, why string) (was string, err error) {
	err = inTx(ctx, s.db, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, `SELECT state FROM jobs WHERE bot_id = ? AND id = ?
			AND state IN ('queued', 'running')`, bot, id).Scan(&was)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		} else if err != nil {
			return fmt.Errorf("read job: %w", err)
		}
		now := nowMs()
		// Every value on the right is the row's as it was, phase included.
		_, err = tx.ExecContext(ctx, `UPDATE jobs SET state = 'stopped', phase = NULL,
			report = CASE WHEN phase IS NULL THEN ? ELSE report END,
			error = CASE phase WHEN ? THEN ? WHEN ? THEN ? ELSE error END, ended_at = ?,
			started_at = CASE WHEN state = 'queued' THEN ? ELSE started_at END, updated_at = ? WHERE id = ?`,
			report, PhaseVerifying, why+" while its work was being checked",
			PhasePushing, why+" while its work was being pushed", now, now, now, id)
		if err != nil {
			return fmt.Errorf("stop job: %w", err)
		}
		return nil
	})
	return was, err
}

// EndJob ends a running job's run as end says, and stores the event that wakes the bot with wake as
// its text, in the same transaction. A job that is not running, because it was stopped, is left as
// it is and wakes nothing: applied is false, and the files end names still get their notices, after
// the bot's newest event.
func (s *Store) EndJob(ctx context.Context, id string, end JobEnd, wake string) (applied bool, err error) {
	err = inTx(ctx, s.db, func(tx *sql.Tx) error {
		now := nowMs()
		res, err := tx.ExecContext(ctx, `UPDATE jobs SET state = ?, phase = NULL, report = ?, error = NULLIF(?, ''),
			verdict = NULLIF(?, ''), checks = NULLIF(?, ''), verifier = NULLIF(?, ''), push = COALESCE(NULLIF(?, ''), push),
			pr = COALESCE(NULLIF(?, ''), pr), verifier_usd = verifier_usd + ?, ended_at = ?, updated_at = ?
			WHERE id = ? AND state = 'running'`,
			end.State, end.Report, end.Error, end.Verdict, end.Checks, end.Verifier, end.Push, end.PR, end.USD,
			now, now, id)
		if err != nil {
			return fmt.Errorf("end job: %w", err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n == 0 {
			// The sources are those a notice can follow in the chat.
			return noticeFiles(ctx, tx, id, end, `e.bot_id = j.bot_id AND e.source IN ('chat', 'timer', 'job', 'start')
				WHERE j.id = ? AND j.state = 'stopped' ORDER BY e.id DESC LIMIT 1`)
		}
		applied = true
		_, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO events (bot_id, source, source_id, payload, created_at)
			SELECT bot_id, 'job', id || ':' || run_no,
			       json_object('job', id, 'state', state, 'text', ?), ? FROM jobs WHERE id = ?`, wake, now, id)
		if err != nil {
			return fmt.Errorf("tell the bot of job: %w", err)
		}
		return noticeFiles(ctx, tx, id, end, `e.source = 'job' AND e.source_id = j.id || ':' || j.run_no
			WHERE j.id = ?`)
	})
	return applied, err
}

// noticeFiles adds a notice for each artifact the job's end names, after the event that after picks:
// the rest of a join of events e and jobs j, its one ? the job's id.
func noticeFiles(ctx context.Context, tx *sql.Tx, id string, end JobEnd, after string) error {
	now := nowMs()
	for _, files := range []struct {
		tool  string
		names []string
	}{{"job", end.Artifacts}, {"not_committed", end.Uncommitted}} {
		for _, name := range files.names {
			_, err := tx.ExecContext(ctx, `INSERT INTO notices (after_event, tool, file, created_at)
				SELECT e.id, ?, ?, ? FROM events e JOIN jobs j ON `+after, files.tool, "artifacts/"+name, now, id)
			if err != nil {
				return fmt.Errorf("notice job's artifact: %w", err)
			}
		}
	}
	return nil
}

func (s *Store) jobs(ctx context.Context, where string, args ...any) (out []Job, err error) {
	err = inTx(ctx, s.db, func(tx *sql.Tx) (err error) {
		out, err = jobs(ctx, tx, where, args...)
		return err
	})
	return out, err
}

func jobs(ctx context.Context, tx *sql.Tx, where string, args ...any) ([]Job, error) {
	rows, err := tx.QueryContext(ctx, "SELECT "+_jobColumns+" FROM jobs "+where, args...)
	if err != nil {
		return nil, fmt.Errorf("list jobs: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Job
	for rows.Next() {
		var j Job
		var created, started, beat, ended int64
		var follow string
		err := rows.Scan(&j.ID, &j.Bot, &j.Kind, &j.Brief, &j.Repo, &j.State, &j.Session, &j.Branch, &j.Base,
			&j.RunNo, &j.USD, &j.LastActivity, &j.Report, &j.Error, &j.Verdict, &j.Checks, &j.Verifier,
			&j.Remote, &j.Push, &j.PR, &follow, &created, &started, &beat, &ended, &j.Phase, &j.VerifiedSHA, &j.Model, &j.Ahead)
		if err != nil {
			return nil, fmt.Errorf("scan job: %w", err)
		}
		var follows []followUp
		if err := json.Unmarshal([]byte(follow), &follows); err != nil {
			return nil, fmt.Errorf("read job %s's follow-ups: %w", j.ID, err)
		}
		for _, f := range follows {
			j.FollowUps = append(j.FollowUps, f.Words)
			j.Answered = append(j.Answered, f.Owner)
		}
		j.Created, j.Started, j.LastEvent = time.UnixMilli(created), time.UnixMilli(started), time.UnixMilli(beat)
		if ended != 0 {
			j.Ended = time.UnixMilli(ended)
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

// Repos returns the repos jobs may work in, oldest first.
func (s *Store) Repos(ctx context.Context) ([]Repo, error) {
	return s.repos(ctx, "ORDER BY id")
}

// ReposNamed returns the repos whose folder is called name.
func (s *Store) ReposNamed(ctx context.Context, name string) ([]Repo, error) {
	return s.repos(ctx, "WHERE name = ? ORDER BY id", name)
}

// DeleteRepo forgets a repo; its jobs keep their paths. ErrNoRepo when there is none by this id.
func (s *Store) DeleteRepo(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, "DELETE FROM repos WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("delete repo: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return errors.Join(ErrNoRepo, err)
	}
	return nil
}

func (s *Store) repos(ctx context.Context, tail string, args ...any) ([]Repo, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id, name, path FROM repos "+tail, args...)
	if err != nil {
		return nil, fmt.Errorf("list repos: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []Repo{}
	for rows.Next() {
		var r Repo
		if err := rows.Scan(&r.ID, &r.Name, &r.Path); err != nil {
			return nil, fmt.Errorf("scan repo: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// Defaults of the coding settings, for the settings rows while they are unset: the job's and the
// verifier's model, and each kind of session's cost limit in dollars.
const (
	DefaultJobModel      = "sonnet"
	DefaultVerifierModel = "opus"
	DefaultCodeUSD       = 5
	DefaultExploreUSD    = 2
	DefaultResearchUSD   = 1
	DefaultVerifierUSD   = 2
)

// CodingSettings returns the coding models and the cost limits.
func (s *Store) CodingSettings(ctx context.Context) (api.CodingSettings, error) {
	c := api.CodingSettings{JobModel: DefaultJobModel, VerifierModel: DefaultVerifierModel,
		CodeUSD: DefaultCodeUSD, ExploreUSD: DefaultExploreUSD, ResearchUSD: DefaultResearchUSD,
		VerifierUSD: DefaultVerifierUSD}
	rows, err := s.db.QueryContext(ctx, `SELECT key, value FROM settings WHERE key IN
		('job_model', 'verifier_model', 'code_usd', 'explore_usd', 'research_usd', 'verifier_usd')`)
	if err != nil {
		return c, fmt.Errorf("read coding settings: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return c, fmt.Errorf("scan coding settings: %w", err)
		}
		usd, _ := strconv.ParseFloat(v, 64)
		switch k {
		case "job_model":
			c.JobModel = v
		case "verifier_model":
			c.VerifierModel = v
		case "code_usd":
			c.CodeUSD = usd
		case "explore_usd":
			c.ExploreUSD = usd
		case "research_usd":
			c.ResearchUSD = usd
		case "verifier_usd":
			c.VerifierUSD = usd
		}
	}
	return c, rows.Err()
}

// SetCodingSettings sets the models and each cost limit that is above zero: zero keeps the stored one.
func (s *Store) SetCodingSettings(ctx context.Context, c api.CodingSettings) error {
	set := map[string]string{"job_model": c.JobModel, "verifier_model": c.VerifierModel}
	for k, usd := range map[string]float64{"code_usd": c.CodeUSD, "explore_usd": c.ExploreUSD,
		"research_usd": c.ResearchUSD, "verifier_usd": c.VerifierUSD} {
		if usd > 0 {
			set[k] = strconv.FormatFloat(usd, 'f', -1, 64)
		}
	}
	return inTx(ctx, s.db, func(tx *sql.Tx) error {
		for k, v := range set {
			_, err := tx.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES (?, ?)
				ON CONFLICT (key) DO UPDATE SET value = excluded.value`, k, v)
			if err != nil {
				return fmt.Errorf("set %s: %w", k, err)
			}
		}
		return nil
	})
}
