package jobs

// view.go is what the app sees of jobs: the rows Work lists and the detail a job's dialog shows.

import (
	"context"
	"encoding/json"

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
	j, ok, err := r.st.Job(ctx, bot, id)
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
		Push: j.Push, PR: j.PR, USD: j.USD, Runs: j.RunNo, Model: model,
	}, nil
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
