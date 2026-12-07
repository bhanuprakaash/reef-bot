package cards

// timers.go is the cards for a routine (every call of set_routine) and for a follow-up set after
// an outside read. A routine card's Input is its api.RoutineChange, a follow-up card's its
// api.FollowupChange, and Text the instruction.

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"reefbot/api"
	"reefbot/protocol"
	"reefbot/store"
)

// RoutineOf is the change a routine card stands for.
func RoutineOf(c store.Card) *api.RoutineChange {
	var ch api.RoutineChange
	_ = json.Unmarshal(c.Input, &ch)
	ch.Skills = append([]string{}, ch.Skills...) // a card from before skills has none: a list, not null
	if ch.Old != nil {
		ch.Old.Skills = append([]string{}, ch.Old.Skills...)
	}
	return &ch
}

// FollowupOf is the follow-up a follow-up card stands for.
func FollowupOf(c store.Card) *api.FollowupChange {
	var f api.FollowupChange
	_ = json.Unmarshal(c.Input, &f)
	f.Skills = append([]string{}, f.Skills...)
	return &f
}

// ProposeRoutine turns the bot's call of set_routine into a card and answers it: nothing is
// written until the owner sets it. A newer card for the same routine replaces the older pending one.
func ProposeRoutine(ctx context.Context, st *store.Store, run int64, owner string,
	ch api.RoutineChange, prompt string) (protocol.CanUseToolResult, error) {
	input, _ := json.Marshal(ch)
	held := "Not set yet: " + owner + " sees a card for it. Don't retry, don't say it is set, and " +
		"don't mention the card, approving or waiting: a word like \"Got it.\" is enough."
	if ch.Remove {
		held = "Not removed yet: " + owner + " sees a card for it. Don't retry, don't say it is " +
			"removed, and don't mention the card, approving or waiting: a word like \"Got it.\" is enough."
	}
	return propose(ctx, st, run, owner, store.NewCard{
		Kind: api.CardRoutine, Channel: strings.ToLower(ch.Name), Text: prompt, Input: input,
		Key: sameKey(api.CardRoutine, ch.Name, ch.Schedule, prompt, fmt.Sprint(ch.Paused),
			fmt.Sprint(ch.Remove), ch.RenameTo, strings.Join(ch.Skills, ",")),
		Replaces: true,
	}, refusals{
		declined: owner + " already declined this routine change; don't propose it again.",
		waiting:  "This routine change is already waiting for " + owner + "'s answer.",
		held:     held,
	})
}

// ProposeFollowup turns the bot's follow-up, set after an outside read, into a card and answers
// the call: nothing is scheduled until the owner sets it.
func ProposeFollowup(ctx context.Context, st *store.Store, run int64, owner string,
	f api.FollowupChange, prompt string) (protocol.CanUseToolResult, error) {
	input, _ := json.Marshal(f)
	return propose(ctx, st, run, owner, store.NewCard{
		Kind: api.CardFollowup, Text: prompt, Input: input,
		Key: sameKey(api.CardFollowup, f.Name),
	}, refusals{
		declined: owner + " already declined this follow-up; don't propose it again.",
		waiting:  "This follow-up is already waiting for " + owner + "'s answer.",
		held: "Not set yet: this run has read Slack or email, so " + owner + " sees a card for it. " +
			"Don't retry, don't say it is set, and don't mention the card, approving or waiting: a word like \"Got it.\" is enough.",
	})
}

// SetRoutine is the click on a routine card, which is answered: it writes the routine and ends the
// card in one transaction, unless the routine changed since the card was proposed, when the card
// ends stale and nothing is written. set is the routine as the click writes it.
func SetRoutine(ctx context.Context, st *store.Store, c store.Card, set store.RoutineSet) (Outcome, error) {
	owner, err := st.OwnerName(ctx)
	if err != nil {
		return Outcome{}, err
	}
	ended, err := st.SetRoutineCard(ctx, c.Bot, c.ID, set, Told(owner))
	return Outcome{State: ended.State, Result: ended.Result}, err
}

// SetFollowup is the click on a follow-up card, which is answered: it stores the follow-up and ends
// the card in one transaction.
func SetFollowup(ctx context.Context, st *store.Store, c store.Card) (Outcome, error) {
	owner, err := st.OwnerName(ctx)
	if err != nil {
		return Outcome{}, err
	}
	f := FollowupOf(c)
	ended, err := st.SetFollowupCard(ctx, c.Bot, c.ID,
		store.NewFollowup{Name: f.Name, Prompt: c.Text, At: time.UnixMilli(f.At), Skills: f.Skills},
		Told(owner))
	return Outcome{State: ended.State, Result: ended.Result}, err
}

// describedTimer is how a routine or follow-up card stands, for a card that is no longer pending.
func describedTimer(owner string, c store.Card) string {
	if c.Kind == api.CardFollowup {
		return describedFollowup(owner, c)
	}
	ch := RoutineOf(c)
	switch c.State {
	case api.CardDone:
		verb := "set"
		if ch.Remove {
			verb = "removed"
		} else if c.Final != c.Text {
			verb = "edited and set"
		}
		said := fmt.Sprintf(`%s %s the routine "%s"`, owner, verb, ch.Name)
		if ch.RenameTo != "" {
			said += fmt.Sprintf(`, now named "%s"`, ch.RenameTo)
		}
		return said
	case api.CardFailed:
		return fmt.Sprintf(`the change to the routine "%s" was not set: %s`, ch.Name, c.Result)
	case api.CardDiscarded:
		return fmt.Sprintf(`%s discarded your change to the routine "%s"`, owner, ch.Name)
	case api.CardStale:
		return fmt.Sprintf(`your change to the routine "%s" was stale (%s), nothing set`, ch.Name,
			c.Result)
	case api.CardReplaced:
		return fmt.Sprintf(`the card for the routine "%s" was replaced by a newer one`, ch.Name)
	case api.CardUnsure:
		return fmt.Sprintf(`your change to the routine "%s" may have been set before a restart; `+
			"check <timers>", ch.Name)
	}
	return fmt.Sprintf(`%s clicked Set it on your change to the routine "%s"; it is being set now`,
		owner, ch.Name)
}

func describedFollowup(owner string, c store.Card) string {
	name := FollowupOf(c).Name
	switch c.State {
	case api.CardDone:
		return fmt.Sprintf(`%s set your follow-up "%s"`, owner, name)
	case api.CardFailed:
		return fmt.Sprintf(`your follow-up "%s" was not set: %s`, name, c.Result)
	case api.CardDiscarded:
		return fmt.Sprintf(`%s discarded your follow-up "%s"`, owner, name)
	case api.CardStale:
		return fmt.Sprintf(`your follow-up "%s" was stale (%s), nothing set`, name, c.Result)
	case api.CardReplaced:
		return fmt.Sprintf(`the card for the follow-up "%s" was replaced by a newer one`, name)
	case api.CardUnsure:
		return fmt.Sprintf(`your follow-up "%s" may have been set before a restart; check <timers>`, name)
	}
	return fmt.Sprintf(`%s clicked Set on your follow-up "%s"; it is being set now`, owner, name)
}

// whatTimer is what a pending routine or follow-up card would do, up to its text.
func whatTimer(c store.Card) string {
	if c.Kind == api.CardFollowup {
		f := FollowupOf(c)
		return fmt.Sprintf(`set the follow-up "%s" for %s:`, f.Name,
			time.UnixMilli(f.At).UTC().Format("2006-01-02 15:04 MST"))
	}
	ch := RoutineOf(c)
	switch {
	case ch.Remove:
		return fmt.Sprintf(`remove the routine "%s":`, ch.Name)
	case ch.Old == nil:
		return fmt.Sprintf(`add the routine "%s", %s:`, ch.Name, ch.Schedule)
	}
	return fmt.Sprintf(`change the routine "%s" to %s:`, ch.Name, ch.Schedule)
}
