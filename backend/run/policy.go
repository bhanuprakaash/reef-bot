package run

import (
	"context"
	"slices"
	"time"

	"reefbot/api"
	"reefbot/connections"
	"reefbot/jobs"
	"reefbot/store"
)

const (
	// _jobFollowUp is the Action kind of a follow_up to a job.
	_jobFollowUp = "jobFollowUp"
	// _peopleChange is the Action kind of a change to people.md; one to me.md is api.CardMemory.
	_peopleChange = "peopleChange"
)

// Policy is a bot's switches: the run's, at propose, or the bot's now, at a click.
type Policy struct {
	Connections []string
	Coding      string
	Web         bool
}

// Action is what a bot or a card wants to do. Kind is a card kind, _jobFollowUp or _peopleChange.
type Action struct {
	Kind string
	Job  string    // job kind, for a job or a follow-up to one
	At   time.Time // when a follow-up fires; zero at propose, as parsing the call refuses a past time
	// First is a persona when the bot has none.
	First bool
}

// Options is what a check knows besides the bot's switches and the action.
type Options struct {
	Outside store.Reads
	Owner   bool // the run holds a message of the owner's
}

// Verdict is what a check found: the owner must answer a card first, the action applies now with an
// Undo, or it is refused now, in a short clause for the owner.
type Verdict struct {
	Card bool
	Undo bool
	Why  string
}

// Check says whether a needs a card, applies with an Undo, or is refused. A refused action needs
// no card.
func (p Policy) Check(a Action, now time.Time, o Options) Verdict {
	if why := p.refuse(a, now); why != "" {
		return Verdict{Why: why}
	}
	outside := len(o.Outside) > 0
	switch a.Kind {
	case api.CardSend:
		return Verdict{Card: true}
	case api.CardMemory, api.CardRoutine, api.CardPersona, api.CardFollowup, api.CardSkill:
		if o.Owner && !outside && !a.First {
			return Verdict{Undo: true}
		}
		return Verdict{Card: true}
	case _peopleChange:
		return Verdict{Card: outside}
	case api.CardJob, _jobFollowUp:
		return Verdict{Card: outside && a.Job != jobs.KindExplore}
	}
	return Verdict{}
}

func (p Policy) refuse(a Action, now time.Time) string {
	switch a.Kind {
	case api.CardSend:
		if !slices.Contains(p.Connections, connections.Slack) {
			return "Slack is off for this bot"
		}
	case api.CardFollowup:
		if !a.At.IsZero() && !a.At.After(now) {
			return "its time has passed"
		}
	case api.CardJob, _jobFollowUp:
		switch (jobs.Access{Coding: p.Coding, Web: p.Web}).Barred(a.Job) {
		case jobs.BarWeb:
			return "Web is off for this bot"
		case jobs.BarCoding:
			return "Coding is off for this bot"
		case jobs.BarExploreOnly:
			return "Coding is set to explore only for this bot"
		}
	}
	return ""
}

func claimPolicy(c store.Claim) Policy {
	return Policy{Connections: c.Connections, Coding: c.Coding, Web: c.Web}
}

func botPolicy(b store.Bot) Policy {
	return Policy{Connections: b.Connections, Coding: b.Coding, Web: b.Web}
}

// refusal is why the bot's switches now forbid a, "" when they allow it. A bot that is gone allows
// nothing.
func refusal(ctx context.Context, st *store.Store, bot int64, a Action) (string, error) {
	bots, err := st.Bots(ctx)
	if err != nil {
		return "", err
	}
	i := slices.IndexFunc(bots, func(b store.Bot) bool { return b.ID == bot })
	if i < 0 {
		return "this bot was deleted", nil
	}
	return botPolicy(bots[i]).Check(a, time.Now(), Options{}).Why, nil
}

// Allowed is what a job runner asks before it starts a job of kind for the bot: why it may not, "" when
// it may.
func Allowed(st *store.Store) func(ctx context.Context, bot int64, kind string) (string, error) {
	return func(ctx context.Context, bot int64, kind string) (string, error) {
		return refusal(ctx, st, bot, Action{Kind: api.CardJob, Job: kind})
	}
}
