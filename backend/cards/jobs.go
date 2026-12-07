package cards

// jobs.go is the card for a code or research job the bot started after an outside read. A job card's
// Input is the job's start (see JobStart) and Text is the job's goal.

import (
	"context"
	"encoding/json"
	"fmt"

	"reefbot/api"
	"reefbot/jobs"
	"reefbot/protocol"
	"reefbot/store"
)

// JobStart is what a job card starts when the owner clicks Start: the bot's brief as it gave it,
// the owner's messages the run held, which key the job, and the repo the brief named, resolved.
type JobStart struct {
	Brief  json.RawMessage `json:"brief"`
	Events []int64         `json:"events"`
	Repo   string          `json:"repo"` // the repo's folder name
	Path   string          `json:"path"`
}

// JobOf is the job start a job card stands for.
func JobOf(c store.Card) JobStart {
	var in JobStart
	_ = json.Unmarshal(c.Input, &in)
	return in
}

// ProposeJob turns the bot's start of a code or research job, made after an outside read, into a card and
// answers the call: no job starts until the owner clicks Start. goal is the brief's goal.
func ProposeJob(ctx context.Context, st *store.Store, run int64, owner, goal string,
	start JobStart) (protocol.CanUseToolResult, error) {
	input, _ := json.Marshal(start)
	return propose(ctx, st, run, owner, store.NewCard{
		Kind: api.CardJob, Channel: start.Repo, Text: goal, Input: input,
		Key: sameKey(api.CardJob, start.Path, goal),
	}, refusals{
		declined: owner + " already declined this job; don't propose it again.",
		waiting:  "This job is already waiting for " + owner + "'s answer.",
		held: "Not started yet: this run has read Slack or email, so " + owner + " sees a card for " +
			"it. Don't retry, don't say it started, and don't describe the card.",
	})
}

// jobKind is the kind of the job a job card starts.
func jobKind(c store.Card) string {
	var b struct {
		Kind string `json:"kind"`
	}
	_ = json.Unmarshal(JobOf(c).Brief, &b)
	return b.Kind
}

// describedJob is how a job card stands, for a card that is no longer pending.
func describedJob(owner string, c store.Card) string {
	what := fmt.Sprintf(`the %s job "%s"`, jobKind(c), clip(c.Text, 60))
	switch c.State {
	case api.CardDone:
		return fmt.Sprintf("%s approved %s: %s", owner, what, c.Result)
	case api.CardFailed:
		return fmt.Sprintf("%s didn't go through: %s", what, c.Result)
	case api.CardDiscarded:
		return fmt.Sprintf("%s discarded %s", owner, what)
	case api.CardReplaced:
		return fmt.Sprintf("the card for %s was replaced by a newer one", what)
	case api.CardUnsure:
		return fmt.Sprintf("%s may have gone through before a restart; check jobs", what)
	}
	return fmt.Sprintf("%s clicked Start on %s; it is starting now", owner, what)
}

// whatJob is what a pending job card would do, up to its text.
func whatJob(c store.Card) string {
	if jobKind(c) == jobs.KindResearch {
		return "start a research job, its goal:"
	}
	return fmt.Sprintf("start a code job in %s, its goal:", JobOf(c).Path)
}
