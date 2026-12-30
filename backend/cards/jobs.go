package cards

// jobs.go is the card for a code or research job the bot started or followed up after an outside
// read. A job card's Input is the job's start (see JobStart) and Text is the job's goal,
// or the follow-up's words.

import (
	"cmp"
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
	Job    string          `json:"job,omitempty"` // the job a follow-up card continues; no brief then
	// Kind is that job's kind. A card stored without it is a research job's.
	Kind string `json:"kind,omitempty"`
	Goal string `json:"goal,omitempty"` // that job's goal; none on a card stored before cards had it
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
	start JobStart, read store.Reads) (protocol.CanUseToolResult, error) {
	input, _ := json.Marshal(start)
	res, _, err := propose(ctx, st, run, owner, store.NewCard{
		Kind: api.CardJob, Channel: start.Repo, Text: goal, Input: input,
		Key: sameKey(api.CardJob, start.Path, goal),
	}, refusals{
		declined: owner + " already declined this job; don't propose it again.",
		waiting:  "This job is already waiting for " + owner + "'s answer.",
		read:     read,
	})
	return res, err
}

// ProposeJobFollowUp turns the bot's follow_up of job j, made after an outside read, into a
// card: a research job's words leave the Mac as search queries, and a code job's work is pushed to its
// PR.
func ProposeJobFollowUp(ctx context.Context, st *store.Store, run int64, owner string, j store.Job, words string,
	events []int64, read store.Reads) (protocol.CanUseToolResult, error) {
	input, _ := json.Marshal(JobStart{Job: j.ID, Kind: j.Kind, Goal: jobs.Goal(j), Events: events})
	res, _, err := propose(ctx, st, run, owner, store.NewCard{
		Kind: api.CardJob, Text: words, Input: input, Key: sameKey(api.CardJob, j.ID, words),
	}, refusals{
		declined: owner + " already declined this follow-up; don't propose it again.",
		waiting:  "This follow-up is already waiting for " + owner + "'s answer.",
		read:     read,
	})
	return res, err
}

// BriefOf is the brief of the job start a job card stands for; zero for a follow-up card.
func BriefOf(c store.Card) jobs.Brief {
	var b jobs.Brief
	_ = json.Unmarshal(JobOf(c).Brief, &b)
	return b
}

// JobKind is the kind of the job a job card starts or continues.
func JobKind(c store.Card) string {
	if in := JobOf(c); in.Job != "" {
		return cmp.Or(in.Kind, jobs.KindResearch)
	}
	return BriefOf(c).Kind
}

// describedJob is how a job card stands, for a card that is no longer pending.
func describedJob(owner string, c store.Card) string {
	what := fmt.Sprintf(`the %s job "%s"`, JobKind(c), clip(c.Text, 60))
	if id := JobOf(c).Job; id != "" {
		what = fmt.Sprintf(`the follow-up "%s" to %s job %s`, clip(c.Text, 60), JobKind(c), id)
	}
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
	if id := JobOf(c).Job; id != "" {
		return "send " + JobKind(c) + " job " + id + " this follow-up:"
	}
	if JobKind(c) == jobs.KindResearch {
		return "start a research job, its goal:"
	}
	return fmt.Sprintf("start a code job in %s, its goal:", JobOf(c).Path)
}
