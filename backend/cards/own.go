package cards

// own.go is the cards for what is the owner's own: a change to me.md or people.md, and a new persona.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"reefbot/api"
	"reefbot/protocol"
	"reefbot/store"
)

// MemoryChange is a change to File, a shared memory file: without Old, Text is added as a line dated
// Date; with it, Text replaces Old.
type MemoryChange struct {
	File string
	Old  string
	Text string
	Date string
}

type memoryInput struct {
	File string `json:"file"`
	Old  string `json:"old"`
	Date string `json:"date"`
}

// PersonaChange is a new whole persona: Text replaces Old, the persona now. Needs are the sources the
// job uses, on or off, and Off the names of those that are off now.
type PersonaChange struct {
	Old, Text  string
	Needs, Off []string
}

type personaInput struct {
	Was   string   `json:"was"` // the hash of the persona when the card was proposed
	Old   string   `json:"old"` // that persona, so the card can show what changes
	Needs []string `json:"needs,omitempty"`
}

// MemoryOf is the memory change a memory card stands for, with final as its text.
func MemoryOf(c store.Card, final string) MemoryChange {
	var in memoryInput
	_ = json.Unmarshal(c.Input, &in)
	return MemoryChange{File: in.File, Old: in.Old, Text: final, Date: in.Date}
}

// PersonaOld is the persona a persona card was proposed over; "" for a card from before it was kept.
func PersonaOld(c store.Card) string {
	var in personaInput
	_ = json.Unmarshal(c.Input, &in)
	return in.Old
}

// PersonaNeeds are the sources the job of a persona card uses, on or off.
func PersonaNeeds(c store.Card) []string {
	var in personaInput
	_ = json.Unmarshal(c.Input, &in)
	return in.Needs
}

// PersonaIs is true when persona is the one a persona card was proposed over.
func PersonaIs(c store.Card, persona string) bool {
	var in personaInput
	_ = json.Unmarshal(c.Input, &in)
	return in.Was == digest(persona)
}

// SetPersona is the click on a persona card, which is answered: it writes text as the persona and ends
// the card in one transaction, unless the persona changed since the card was proposed, when the card
// ends stale and nothing is written. A bot's first persona starts a run, told start.
func SetPersona(ctx context.Context, st *store.Store, c store.Card, text, start string) (Outcome, error) {
	owner, err := st.OwnerName(ctx)
	if err != nil {
		return Outcome{}, err
	}
	ended, err := st.SetPersonaCard(ctx, c.Bot, c.ID, func(persona string) bool { return PersonaIs(c, persona) },
		text, start, Told(owner))
	return Outcome{State: ended.State, Result: ended.Result}, err
}

// ProposeMemory turns the bot's change of a shared memory file into a card and answers the call:
// nothing is written until the owner approves. read is what the session read from outside when the
// card waits only because of it, else nil. A change equal to one already waiting makes no card, nor
// does one the owner discarded, until they write again.
func ProposeMemory(ctx context.Context, st *store.Store, run int64, owner string,
	ch MemoryChange, read store.Reads) (protocol.CanUseToolResult, error) {
	input, _ := json.Marshal(memoryInput{File: ch.File, Old: ch.Old, Date: ch.Date})
	texts := []string{ch.Old, ch.Text}
	// me.md's key has no file name, as cards stored before people.md had them have none.
	if ch.File != "me.md" {
		texts = append(texts, ch.File)
	}
	return propose(ctx, st, run, owner, store.NewCard{
		Kind: api.CardMemory, Key: sameKey(api.CardMemory, texts...), Text: ch.Text, Input: input,
	}, refusals{
		declined: owner + " already declined this change to " + ch.File + "; don't propose it again.",
		waiting:  "This change to " + ch.File + " is already waiting for " + owner + "'s answer.",
		read:     read,
	})
}

// ProposePersona turns the bot's new whole persona into a card and answers the call. The card is stale
// if ch.Old is not the persona at the click. read is what the session read from outside when the call is
// one during setup, else nil. A newer persona card replaces the older pending one.
func ProposePersona(ctx context.Context, st *store.Store, run int64, owner string, ch PersonaChange,
	read store.Reads) (protocol.CanUseToolResult, error) {
	input, _ := json.Marshal(personaInput{Was: digest(ch.Old), Old: ch.Old, Needs: ch.Needs})
	return propose(ctx, st, run, owner, store.NewCard{
		Kind: api.CardPersona, Key: personaKey(ch), Text: ch.Text, Input: input,
		Replaces: true,
	}, refusals{
		declined: owner + " already declined this persona; don't propose it again.",
		waiting:  "This persona is already waiting for " + owner + "'s answer.",
		read:     read,
		off:      ch.Off,
	})
}

// personaKey is the key of a persona card. One with the same text and other needs is another proposal,
// so a corrected list replaces the card that waits.
func personaKey(ch PersonaChange) string {
	needs := slices.Compact(slices.Sorted(slices.Values(ch.Needs)))
	return sameKey(api.CardPersona, append([]string{"", ch.Text}, needs...)...)
}

// refusals are what the model is told about a card: it waits (and for what the session read, and
// which sources its job uses are off), an equal one is waiting, or the owner declined an equal one.
type refusals struct {
	read              store.Reads
	off               []string
	waiting, declined string
}

// propose stores the card unless an equal one is waiting or was declined, and answers the call
// with the matching text. A retried run finds its own card, as for a send. A follow-up or job card
// counts only in the run that took its events, as each is keyed; the others count from any run, a
// discarded one only until the owner writes again (see store.SameCards).
func propose(ctx context.Context, st *store.Store, run int64, owner string, n store.NewCard,
	say refusals) (protocol.CanUseToolResult, error) {
	lookup := st.SameCards
	if n.Kind == api.CardFollowup || n.Kind == api.CardJob {
		lookup = st.SameRunCards
	}
	same, err := lookup(ctx, run, n.Kind, n.Key)
	if err != nil {
		return deny("Not proposed: the card could not be made. Tell " + owner + "."), err
	}
	has := func(state string) bool {
		return slices.ContainsFunc(same, func(c store.Card) bool { return c.State == state })
	}
	switch {
	case has(api.CardDiscarded):
		return deny(say.declined), nil
	case has(api.CardPending):
		return deny(say.waiting), nil
	}
	c, existing, err := st.AddCard(ctx, run, n, Told(owner))
	switch {
	case err != nil:
		return deny("Not proposed: the card could not be made. Tell " + owner + "."), err
	case existing && c.State != api.CardPending:
		return deny("This was already proposed: " + described(owner, c) +
			". Don't propose it again."), nil
	}
	return deny(held(n.Kind, say.read, say.off)), nil
}

// sameKey is what two equal proposals share: the kind and their texts, whitespace aside.
func sameKey(kind string, texts ...string) string {
	parts := []string{kind}
	for _, t := range texts {
		parts = append(parts, strings.Join(strings.Fields(t), " "))
	}
	key, _ := json.Marshal(parts)
	return digest(string(key))
}

func digest(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// describedOwn is how a memory, persona, routine, follow-up, skill or job card stands.
func describedOwn(owner string, c store.Card) string {
	if c.Kind == api.CardJob {
		return describedJob(owner, c)
	}
	if c.Kind == api.CardRoutine || c.Kind == api.CardFollowup {
		return describedTimer(owner, c)
	}
	if c.Kind == api.CardSkill {
		return describedSkill(owner, c)
	}
	if c.Kind == api.CardPersona {
		switch c.State {
		case api.CardDone:
			if c.Final != c.Text {
				return fmt.Sprintf(`%s edited and set your persona: "%s"`, owner, c.Final)
			}
			return fmt.Sprintf(`%s set your persona: "%s"`, owner, c.Text)
		case api.CardFailed:
			return "your persona change was not set: " + c.Result
		case api.CardDiscarded:
			return owner + " discarded your persona change"
		case api.CardStale:
			return "your persona change was stale (the persona changed since), nothing set"
		case api.CardReplaced:
			return "the persona card was replaced by a newer one"
		case api.CardUnsure:
			return "your persona change may have been set before a restart; check your persona"
		}
		return owner + " clicked Set on your persona change; it is being set now"
	}
	file := MemoryOf(c, "").File
	switch c.State {
	case api.CardDone:
		if c.Final != c.Text {
			return fmt.Sprintf(`%s edited and approved your change to %s: "%s"`, owner, file, c.Final)
		}
		return fmt.Sprintf(`%s approved your change to %s: "%s"`, owner, file, c.Text)
	case api.CardFailed:
		return fmt.Sprintf("your change to %s was not written: %s", file, c.Result)
	case api.CardDiscarded:
		return fmt.Sprintf(`%s discarded your change to %s: "%s"`, owner, file, c.Text)
	case api.CardStale:
		return fmt.Sprintf("your change to %s was stale (the file changed since), nothing written", file)
	case api.CardUnsure:
		return fmt.Sprintf("your change to %s may have been written before a restart; check it", file)
	}
	return fmt.Sprintf("%s clicked Approve on your change to %s; it is being written now", owner, file)
}

// whatOwn is what a pending memory, persona, routine, follow-up, skill or job card would do, for the `<cards>` block.
func whatOwn(c store.Card) string {
	if c.Kind == api.CardJob {
		return whatJob(c)
	}
	if c.Kind == api.CardRoutine || c.Kind == api.CardFollowup {
		return whatTimer(c)
	}
	if c.Kind == api.CardSkill {
		return whatSkill(c)
	}
	if c.Kind == api.CardPersona {
		return "change the persona to"
	}
	ch := MemoryOf(c, "")
	if ch.Old != "" {
		return fmt.Sprintf(`change %s ("%s") to`, ch.File, clip(ch.Old, 40))
	}
	return "change " + ch.File + " to"
}
