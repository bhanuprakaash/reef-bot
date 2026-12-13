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

// _jobFollowUp is the Action kind of a follow_up to a job.
const _jobFollowUp = "jobFollowUp"

// Policy is a bot's switches: the run's, at propose, or the bot's now, at a click.
type Policy struct {
	Connections []string
	Coding      string
	Web         bool
}

// Action is what a bot or a card wants to do. Kind is a card kind, or _jobFollowUp.
type Action struct {
	Kind string
	Job  string    // job kind, for a job or a follow-up to one
	At   time.Time // when a follow-up fires; zero at propose, as parsing the call refuses a past time
	Set  bool      // a persona is already set
}

// Options is what a check knows besides the bot's switches and the action.
type Options struct{ Outside store.Reads }

// Verdict is what a check found: the owner must answer a card first, or the action is refused now,
// in a short clause for the owner.
type Verdict struct {
	Card bool
	Why  string
}

// Check says whether a needs a card, or is refused. A refused action needs no card.
func (p Policy) Check(a Action, now time.Time, o Options) Verdict {
	if why := p.refuse(a, now); why != "" {
		return Verdict{Why: why}
	}
	outside := len(o.Outside) > 0
	switch a.Kind {
	case api.CardSend, api.CardMemory, api.CardRoutine:
		return Verdict{Card: true}
	case api.CardPersona:
		return Verdict{Card: a.Set || outside}
	case api.CardFollowup, api.CardSkill:
		return Verdict{Card: outside}
	case api.CardJob:
		return Verdict{Card: outside && a.Job != jobs.KindExplore}
	case _jobFollowUp:
		return Verdict{Card: outside && a.Job == jobs.KindResearch}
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
		switch {
		case a.Job == jobs.KindResearch:
			if !p.Web {
				return "Web is off for this bot"
			}
		case p.Coding == api.CodingOff:
			return "Coding is off for this bot"
		case a.Job == jobs.KindCode && p.Coding != api.CodingCode:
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
