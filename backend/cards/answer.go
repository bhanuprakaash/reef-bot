package cards

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"reefbot/api"
	"reefbot/store"
)

// ErrBlank is returned for an edit with no text.
var ErrBlank = errors.New("the edited text is blank")

// Effects are what a click does besides changing the card: the caller supplies them, so this
// package knows neither memory nor the run.
type Effects struct {
	// Act does the card's action once the click is stored, and says how it ended. final is the text
	// the click used: the card's, or the owner's edit.
	Act func(ctx context.Context, c store.Card, final string) Outcome
	// DraftHash is the hash of a saved draft as it is now, "" when it is gone; DropDraft removes it.
	DraftHash func(id string) string
	DropDraft func(id string)
	// Changed tells whoever watches the chat that a card changed.
	Changed func()
}

// Answer is the owner's click on the bot's card, and returns the card as it ended. A card that is
// no longer pending comes back unchanged and nothing is done: a second click does nothing.
// store.ErrNoCard when the bot has no such card.
//
// The click is stored, as answered, before anything is done, so a second click finds it answered
// and a crash in between leaves a card that is never acted on again (see Recover). A card whose saved
// draft changed since the card was proposed is stale and does nothing, whichever button was
// clicked: the draft is newer than the text. A draft whose text went out, or whose card was
// discarded, is removed. If ctx ends while the action runs, the card stays answered.
func Answer(ctx context.Context, st *store.Store, botID, id int64, req api.AnswerCard,
	fx Effects) (store.Card, error) {
	owner, err := st.OwnerName(ctx)
	if err != nil {
		return store.Card{}, err
	}
	told := Told(owner)
	c, err := st.Card(ctx, botID, id)
	if err != nil || c.State != api.CardPending {
		return c, err
	}
	end := func(from, to, result string) (store.Card, error) {
		c, moved, err := st.MoveCard(ctx, botID, id, from, to, "", result, told)
		if moved {
			fx.Changed()
		}
		return c, err
	}
	switch {
	case c.DraftID != "" && fx.DraftHash(c.DraftID) != c.DraftHash:
		return end(api.CardPending, api.CardStale, "its draft changed")
	case !req.Accept:
		c, err := end(api.CardPending, api.CardDiscarded, "")
		if err == nil && c.State == api.CardDiscarded && c.DraftID != "" {
			fx.DropDraft(c.DraftID)
		}
		return c, err
	}
	final := c.Text
	if req.Text != nil {
		if final = *req.Text; strings.TrimSpace(final) == "" {
			return c, ErrBlank
		}
	}
	c, moved, err := st.MoveCard(ctx, botID, id, api.CardPending, api.CardAnswered, final, "", told)
	if err != nil || !moved {
		return c, err
	}
	fx.Changed()

	out := fx.Act(ctx, c, final)
	if ctx.Err() != nil {
		return c, context.Cause(ctx)
	}
	c, _, err = st.MoveCard(ctx, botID, id, api.CardAnswered, out.State, "", out.Result, told)
	if err != nil {
		return c, fmt.Errorf("card %d: %w", id, err)
	}
	if out.State == api.CardDone && c.DraftID != "" {
		fx.DropDraft(c.DraftID)
	}
	fx.Changed()
	return c, nil
}

// Recover ends every card a click began and nothing finished, left so by a reefd that stopped
// meanwhile, as unsure: its action may have happened, so it is never done again.
func Recover(ctx context.Context, st *store.Store) error {
	owner, err := st.OwnerName(ctx)
	if err != nil {
		return err
	}
	stuck, err := st.AnsweredCards(ctx)
	if err != nil {
		return err
	}
	for _, c := range stuck {
		why := "reefd stopped before the click was done"
		if c.Kind == api.CardSend {
			why = "the send run ended before Slack answered; check Slack"
		}
		_, _, err := st.MoveCard(ctx, c.Bot, c.ID, api.CardAnswered, api.CardUnsure, "", why, Told(owner))
		if err != nil {
			return fmt.Errorf("recover card %d: %w", c.ID, err)
		}
	}
	return nil
}
