package jobs

// view.go is what the app sees of jobs: the rows Work lists and the detail a job's dialog shows.

import (
	"context"
	"encoding/json"
	"os"

	"reefbot/api"
	"reefbot/store"
)

// Row is j as Work lists it.
func Row(j store.Job) api.Job {
	out := api.Job{
		ID: j.ID, Goal: goal(j), Kind: j.Kind, Repo: repoName(j), State: j.State,
		Created: j.Created.UnixMilli(), Started: j.Started.UnixMilli(), Ahead: j.Ahead,
	}
	if !j.Ended.IsZero() {
		out.Ended = j.Ended.UnixMilli()
	}
	if j.State == store.JobRunning {
		out.Step = j.LastActivity
	}
	return out
}

// Detail is the bot's job as its dialog shows it. ErrNoJob when the bot has none by this id.
func (r *Runner) Detail(ctx context.Context, bot int64, id string) (api.JobDetail, error) {
	j, ok, err := r.settled(ctx, bot, id)
	switch {
	case err != nil:
		return api.JobDetail{}, err
	case !ok:
		return api.JobDetail{}, ErrNoJob
	}
	model := j.Model
	if j.State == store.JobQueued {
		set, err := r.st.CodingSettings(ctx)
		if err != nil {
			return api.JobDetail{}, err
		}
		model = set.JobModel
	}
	return api.JobDetail{
		Job: Row(j), Branch: j.Branch, Report: j.Report, Error: j.Error, Verdict: j.Verdict, Checks: checks(j.Checks),
		Push: j.Push, PR: j.PR, USD: j.USD, Runs: j.RunNo, Model: model, NotSaved: r.notSavedRuns(j),
	}, nil
}

// settled is the bot's job, a stopped one once its session is over: the session's end moves the files it
// left and adds them to its report, and both the dialog and a bot that called stop read the job at once.
func (r *Runner) settled(ctx context.Context, bot int64, id string) (j store.Job, ok bool, err error) {
	j, ok, err = r.st.Job(ctx, bot, id)
	if err != nil || !ok || j.State != store.JobStopped {
		return j, ok, err
	}
	r.mu.Lock()
	s := r.active[id]
	r.mu.Unlock()
	if s == nil {
		return j, ok, nil
	}
	select {
	case <-s.done:
	case <-ctx.Done():
		return j, false, context.Cause(ctx)
	}
	return r.st.Job(ctx, bot, id)
}

// NotSavedFolder is the folder of what that run of the bot's job left that is no artifact. ErrNoJob
// when the bot has no job by this id, or the run has no such folder.
func (r *Runner) NotSavedFolder(ctx context.Context, bot int64, id string, run int) (string, error) {
	j, ok, err := r.st.Job(ctx, bot, id)
	switch {
	case err != nil:
		return "", err
	case !ok:
		return "", ErrNoJob
	}
	dir := r.runFolder(j, run)
	if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
		return "", ErrNoJob
	}
	return dir, nil
}

// Page is up to _paged of the bot's jobs as the side panel lists them, newest first, older than the job
// before; the newest when before is "".
func (r *Runner) Page(ctx context.Context, bot int64, before string) (api.JobPage, error) {
	js, err := r.st.JobsBefore(ctx, bot, before, _paged+1)
	if err != nil {
		return api.JobPage{}, err
	}
	page := api.JobPage{Jobs: []api.Job{}, More: len(js) > _paged}
	for _, j := range js[:min(len(js), _paged)] {
		page.Jobs = append(page.Jobs, Row(j))
	}
	return page, nil
}

// checks reads the stored checks, as the verifier left them; none when it hasn't.
func checks(stored string) []api.JobCheck {
	out := []api.JobCheck{}
	_ = json.Unmarshal([]byte(stored), &out)
	return out
}
