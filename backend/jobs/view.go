package jobs

// view.go is what the app sees of jobs: the rows Work lists and the detail a job's dialog shows.

import (
	"context"
	"encoding/json"
	"path/filepath"
	"regexp"
	"strings"

	"reefbot/api"
	"reefbot/store"
)

// _link finds the pull request's link in the outcome of a push.
var _link = regexp.MustCompile(`https?://\S+`)

// Row is j as Work lists it.
func Row(j store.Job) api.Job {
	out := api.Job{
		ID: j.ID, Goal: goal(j), Kind: j.Kind, Repo: filepath.Base(j.Repo), State: j.State,
		Created: j.Created.UnixMilli(),
	}
	if !j.Ended.IsZero() {
		out.Ended = j.Ended.UnixMilli()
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
		Push: j.Push, PR: _link.FindString(j.Push), USD: j.USD, Runs: j.RunNo,
	}, nil
}

// checks reads the stored checks, a JSON object of each command and its exit code (null when it
// never ran), in the order stored. What can't be read is left out.
func checks(stored string) []api.JobCheck {
	out := []api.JobCheck{}
	dec := json.NewDecoder(strings.NewReader(stored))
	if _, err := dec.Token(); err != nil {
		return out
	}
	for dec.More() {
		key, err := dec.Token()
		command, ok := key.(string)
		if err != nil || !ok {
			return out
		}
		var exit *int
		if err := dec.Decode(&exit); err != nil {
			return out
		}
		out = append(out, api.JobCheck{Command: command, Exit: exit})
	}
	return out
}
