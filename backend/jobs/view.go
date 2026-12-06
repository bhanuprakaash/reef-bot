package jobs

// view.go is what the app sees of jobs: the rows Work lists and the detail a job's dialog shows.

import (
	"context"
	"encoding/json"
	"path/filepath"

	"reefbot/api"
	"reefbot/store"
)

// Row is j as Work lists it.
func Row(j store.Job) api.Job {
	out := api.Job{
		ID: j.ID, Goal: goal(j), Kind: j.Kind, Repo: filepath.Base(j.Repo), State: j.State,
		Created: j.Created.UnixMilli(), Ahead: j.Ahead,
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
	j, ok, err := r.st.Job(ctx, bot, id)
	switch {
	case err != nil:
		return api.JobDetail{}, err
	case !ok:
		return api.JobDetail{}, ErrNoJob
	}
	return api.JobDetail{
		Job: Row(j), Branch: j.Branch, Report: j.Report, Verdict: j.Verdict, Checks: checks(j.Checks),
		Push: j.Push, PR: j.PR, USD: j.USD, Runs: j.RunNo,
	}, nil
}

// checks reads the stored checks, as the verifier left them; none when it hasn't.
func checks(stored string) []api.JobCheck {
	out := []api.JobCheck{}
	_ = json.Unmarshal([]byte(stored), &out)
	return out
}
