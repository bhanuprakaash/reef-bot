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

// SetFile ends a card whose file the click wrote, keeping the file as it was and as it is for an
// Undo.
func SetFile(ctx context.Context, st *store.Store, c store.Card, before, after string) (Outcome, error) {
	owner, err := st.OwnerName(ctx)
	if err != nil {
		return Outcome{}, err
	}
	ended, err := st.SetFileCard(ctx, c.Bot, c.ID, before, after, Told(owner))
	return Outcome{State: ended.State, Result: ended.Result}, err
}

// MemoryKey is the key of a memory card. me.md's has no file name, as cards stored before people.md
// had them have none.
func MemoryKey(ch MemoryChange) string {
	texts := []string{ch.Old, ch.Text}
	if ch.File != "me.md" {
		texts = append(texts, ch.File)
	}
	return sameKey(api.CardMemory, texts...)
}

// ProposeMemory turns the bot's change of a shared memory file into a card and answers the call:
// nothing is written until the card is applied. undo makes one the caller applies at once. read is
// what the held result names as read from outside, else nil. A change equal to one already waiting
// makes no card, nor does one the owner discarded, until they write again.
func ProposeMemory(ctx context.Context, st *store.Store, run int64, owner string,
	ch MemoryChange, read store.Reads, undo bool) (protocol.CanUseToolResult, store.Card, error) {
	input, _ := json.Marshal(memoryInput{File: ch.File, Old: ch.Old, Date: ch.Date})
	return propose(ctx, st, run, owner, store.NewCard{
		Kind: api.CardMemory, Key: MemoryKey(ch), Text: ch.Text, Input: input, Undo: undo,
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
	read store.Reads, undo bool) (protocol.CanUseToolResult, store.Card, error) {
	input, _ := json.Marshal(personaInput{Was: digest(ch.Old), Old: ch.Old, Needs: ch.Needs})
	return propose(ctx, st, run, owner, store.NewCard{
		Kind: api.CardPersona, Key: personaKey(ch), Text: ch.Text, Input: input,
		Replaces: true, Undo: undo,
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
// with the matching text. The card it returns is the one it made or found: for a waiting one, only
// when that applies at once, as a cut-off run left it to apply. A retried run finds its own card, as
// for a send. A follow-up or job card counts only in the run that took its events, as each is keyed;
// the others count from any run, a discarded one only until the owner writes again (see
// store.SameCards).
func propose(ctx context.Context, st *store.Store, run int64, owner string, n store.NewCard,
	say refusals) (protocol.CanUseToolResult, store.Card, error) {
	refused := func(why string, err error) (protocol.CanUseToolResult, store.Card, error) {
		return deny(why), store.Card{}, err
	}
	lookup := st.SameCards
	if n.Kind == api.CardFollowup || n.Kind == api.CardJob {
		lookup = st.SameRunCards
	}
	same, err := lookup(ctx, run, n.Kind, n.Key)
	if err != nil {
		return refused("Not proposed: the card could not be made. Tell "+owner+".", err)
	}
	at := func(state string) int {
		return slices.IndexFunc(same, func(c store.Card) bool { return c.State == state })
	}
	if at(api.CardDiscarded) >= 0 {
		return refused(say.declined, nil)
	}
	if i := at(api.CardPending); i >= 0 {
		if same[i].Applied {
			return deny(say.waiting), same[i], nil
		}
		return refused(say.waiting, nil)
	}
	c, existing, err := st.AddCard(ctx, run, n, Told(owner))
	switch {
	case err != nil:
		return refused("Not proposed: the card could not be made. Tell "+owner+".", err)
	case existing && c.State != api.CardPending:
		return deny("This was already proposed: " + described(owner, c) +
			". Don't propose it again."), c, nil
	}
	return deny(held(n.Kind, false, say.read, say.off)), c, nil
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

// Undone words what the bot is told of a card that applied at once and the owner undid.
func Undone(owner string) store.Told {
	return func(c store.Card) string {
		var what string
		switch c.Kind {
		case api.CardMemory:
			ch := MemoryOf(c, c.Final)
			what = fmt.Sprintf(`your change to %s: "%s"`, ch.File, ch.Text)
			if strings.TrimSpace(ch.Text) == "" {
				what = fmt.Sprintf(`your removal from %s of "%s"`, ch.File, ch.Old)
			}
		case api.CardPersona:
			what = "your persona change"
		case api.CardRoutine:
			what = fmt.Sprintf(`your change to the routine "%s"`, RoutineOf(c).Name)
		case api.CardFollowup:
			what = fmt.Sprintf(`your follow-up "%s"`, FollowupOf(c).Name)
		case api.CardSkill:
			what = fmt.Sprintf(`your change to the skill "%s"`, SkillOf(c).Name)
		}
		return "[Update: " + owner + " undid " + what + "]"
	}
}

// DescribedOwn is how a memory, persona, routine, follow-up, skill or job card stands.
func DescribedOwn(owner string, c store.Card) string {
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
