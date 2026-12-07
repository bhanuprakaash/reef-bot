package cards

// skills.go is the card for a skill the bot saved after an outside read. A skill card's Input is
// the skill's name, description and the SKILL.md it read, and Text is the skill's text.

import (
	"context"
	"encoding/json"
	"fmt"

	"reefbot/api"
	"reefbot/protocol"
	"reefbot/store"
)

type skillInput struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Old         string `json:"old"` // the whole SKILL.md when the card was proposed, "" for a new skill
}

// SkillOf is the change a skill card stands for.
func SkillOf(c store.Card) api.SkillChange {
	var in skillInput
	_ = json.Unmarshal(c.Input, &in)
	return api.SkillChange{Name: in.Name, Description: in.Description, Text: c.Text, Old: in.Old}
}

// ProposeSkill turns the bot's save of a skill, made after an outside read, into a card and
// answers the call: nothing is written until the owner saves it. A newer card for the same skill
// replaces the older pending one.
func ProposeSkill(ctx context.Context, st *store.Store, run int64, owner string,
	ch api.SkillChange) (protocol.CanUseToolResult, error) {
	input, _ := json.Marshal(skillInput{Name: ch.Name, Description: ch.Description, Old: ch.Old})
	return propose(ctx, st, run, owner, store.NewCard{
		Kind: api.CardSkill, Channel: ch.Name, Text: ch.Text, Input: input,
		Key:      sameKey(api.CardSkill, ch.Name, ch.Description, ch.Text),
		Replaces: true,
	}, refusals{
		declined: owner + " already declined this skill; don't propose it again.",
		waiting:  "This skill is already waiting for " + owner + "'s answer.",
		held: "Not saved yet: this session has read Slack or email, so " + owner + " sees a card for " +
			"it. Don't retry, don't say it is saved, and don't mention the card, approving or waiting: a word like \"Got it.\" is enough.",
	})
}

// describedSkill is how a skill card stands, for a card that is no longer pending.
func describedSkill(owner string, c store.Card) string {
	name := SkillOf(c).Name
	switch c.State {
	case api.CardDone:
		verb := "saved"
		if c.Final != c.Text {
			verb = "edited and saved"
		}
		return fmt.Sprintf(`%s %s your skill "%s"`, owner, verb, name)
	case api.CardFailed:
		return fmt.Sprintf(`your skill "%s" was not saved: %s`, name, c.Result)
	case api.CardDiscarded:
		return fmt.Sprintf(`%s discarded your skill "%s"`, owner, name)
	case api.CardStale:
		return fmt.Sprintf(`your skill "%s" was stale (the skill changed since), nothing saved`, name)
	case api.CardReplaced:
		return fmt.Sprintf(`the card for the skill "%s" was replaced by a newer one`, name)
	case api.CardUnsure:
		return fmt.Sprintf(`your skill "%s" may have been saved before a restart; check <skills>`, name)
	}
	return fmt.Sprintf(`%s clicked Save it on your skill "%s"; it is being saved now`, owner, name)
}

// whatSkill is what a pending skill card would do, up to its text.
func whatSkill(c store.Card) string {
	ch := SkillOf(c)
	if ch.Old == "" {
		return fmt.Sprintf(`add the skill "%s":`, ch.Name)
	}
	return fmt.Sprintf(`change the skill "%s":`, ch.Name)
}
