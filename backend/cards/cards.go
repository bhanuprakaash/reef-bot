// Package cards is what a bot proposes and the owner clicks: an action that runs only on the
// click, or at once with an Undo when the owner asked for it, with no model judgement. A send, a
// me.md or people.md change, a persona change, a routine, a follow-up, a skill and a job are the
// kinds so far (own.go has the middle two, timers.go the next two, skills.go and jobs.go the last
// two). The bot's call is turned into a card and never runs; Answer does what the click says. How a
// card ended reaches the bot as an `[Update: …]` line with the owner's next message, but for one that
// applied at once, whose call was answered with it. Nothing here knows memory or the run: what a
// click does outside the store is the caller's Effects.
package cards

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"reefbot/api"
	"reefbot/protocol"
	"reefbot/store"
)

// SendServer is the in-process server of the bot's send tool, and SendTool the tool as the model
// calls it. Slack's own send is hidden from the model.
const (
	SendServer = "send"
	SendTool   = "mcp__send__send_message"
)

// Servers is the tools a bot with Slack on gets for cards: `send_message` with a `to`.
// Its schema stays literal JSON so its key order reaches the model unchanged.
func Servers() []protocol.Server {
	return []protocol.Server{{Name: SendServer, Tools: []protocol.Tool{{
		Name: "send_message",
		Description: `Post a message as the owner, when they ask you to send it. It shows them an ` +
			`approval card: the message goes out only if they approve it, ` +
			`after your turn. They see the card, so don't describe it. Don't retry, and don't say ` +
			`it was sent.`,
		InputSchema: json.RawMessage(`{"type":"object","properties":{"channel":{"type":"string",` +
			`"description":"a channel id, or a user id to DM them, as a read result shows it"},` +
			`"to":{"type":"string","description":"who or where it goes, as a person would say it, ` +
			`e.g. Sam Lee or #eng; shown on the card beside the id"},` +
			`"text":{"type":"string"},"reply_to":{"description":` +
			`"ts of the message to reply to in a thread","type":"string"}},` +
			`"required":["channel","to","text"],"$schema":"http://json-schema.org/draft-07/schema#"}`),
	}}}}
}

// Sentence is the status line for a call of a card tool ("send.send_message");
// ok is false for any other tool.
func Sentence(tool string, input json.RawMessage) (line string, ok bool) {
	if tool != SendServer+".send_message" {
		return "", false
	}
	var in struct {
		Channel string `json:"channel"`
	}
	_ = json.Unmarshal(input, &in)
	channel := "a channel"
	if in.Channel != "" {
		channel = "#" + strings.TrimPrefix(in.Channel, "#")
	}
	return "Preparing a message to " + channel + " for your approval…", true
}

// sendInput is a send card's Input: what it shows for its channel, as known when it was proposed.
type sendInput struct {
	Name string `json:"name,omitempty"`
	// ToOwner is that the channel is the owner's own id and the bot's `to` means them too.
	ToOwner bool `json:"to_owner,omitempty"`
}

// SendName is the name a send card shows for its channel: "You" for the owner's own id, else the one
// Slack gave, "" when it gave none. toOwner is that the bot's `to` means the owner as the channel
// does, so the card has no other word of the bot's to show.
func SendName(c store.Card) (name string, toOwner bool) {
	var in sendInput
	_ = json.Unmarshal(c.Input, &in)
	return in.Name, in.ToOwner
}

// What may follow a name in the bot's `to`, as in "me, in a thread".
var _afterName = regexp.MustCompile(`^\s*($|[,(:])`)

// isNamed is whether to is one of names, compared as the web's card compares the bot's word with
// Slack's name.
func isNamed(to string, names ...string) bool {
	plain := func(s string) string {
		s = strings.TrimSpace(s)
		if s != "" && (s[0] == '#' || s[0] == '@') {
			s = s[1:]
		}
		return strings.ToLower(strings.TrimSpace(s))
	}
	return slices.ContainsFunc(names, func(name string) bool {
		rest, ok := strings.CutPrefix(plain(to), plain(name))
		return ok && plain(name) != "" && _afterName.MatchString(rest)
	})
}

// Draft is the saved progress item a proposed text came from, as it was when the card was made;
// the zero Draft says there is none.
type Draft struct {
	ID   string
	Hash string
}

// Propose turns the bot's call of a card tool into a card and answers it: the call never runs, and
// the model is told the card waits. The call is the retry's own when a run before it, cut off, took
// the same owner message and proposed the same send: then no second card is made, and the model is
// told how the first stands. Proposing a send also replaces the bot's older pending send to the
// same channel and thread. When the card can't be stored the answer says so and err says why.
func Propose(ctx context.Context, st *store.Store, run int64, owner, slackUser string,
	p protocol.CanUseToolParams, draftOf func(text string) Draft) (protocol.CanUseToolResult, error) {
	var in struct {
		Channel string `json:"channel"`
		To      string `json:"to"`
		Text    string `json:"text"`
		ReplyTo string `json:"reply_to"`
	}
	if err := json.Unmarshal(p.Input, &in); err != nil || in.Channel == "" || in.To == "" ||
		in.Text == "" {
		return deny("channel, to and text are required"), nil
	}
	name, err := st.SlackName(ctx, in.Channel)
	if err != nil {
		return deny("Not sent: the card could not be made. Tell " + owner + "."), err
	}
	shown := sendInput{Name: name}
	if slackUser != "" && in.Channel == slackUser {
		shown = sendInput{Name: "You",
			ToOwner: isNamed(in.To, "you", "yourself", "me", "myself", owner, name, slackUser)}
	}
	input, _ := json.Marshal(shown)
	draft := draftOf(in.Text)
	key, _ := json.Marshal([]string{api.CardSend, in.Channel, in.ReplyTo, in.Text})
	sum := sha256.Sum256(key)
	c, existing, err := st.AddCard(ctx, run, store.NewCard{
		Kind: api.CardSend, Key: hex.EncodeToString(sum[:]), Channel: in.Channel, Label: in.To,
		ReplyTo: in.ReplyTo, Text: in.Text, Input: input, DraftID: draft.ID, DraftHash: draft.Hash, Replaces: true,
	}, Told(owner))
	switch {
	case err != nil:
		return deny("Not sent: the card could not be made. Tell " + owner + "."), err
	case existing && c.State != api.CardPending:
		return deny("This message was already proposed: " + described(owner, c) +
			". Don't propose it again."), nil
	}
	return deny(held(api.CardSend, c.Replaces, nil, nil)), nil
}

// held is what the model reads of a call that made a card: it waits for the owner's answer, which
// the model can't see. replaced says the card ended an older pending one: without it the bot tells the
// owner to discard a card that is already gone. read is what the session read from outside when the
// card waits only because of it, in store.ReadKinds order. off are the sources a persona's job uses
// that are off.
func held(kind string, replaced bool, read store.Reads, off []string) string {
	out, _ := json.Marshal(struct {
		Status         string   `json:"status"`
		Action         string   `json:"action"`
		VisibleToOwner bool     `json:"visible_to_owner"`
		Replaced       bool     `json:"replaced_older_card,omitempty"`
		Read           []string `json:"read,omitempty"`
		Off            []string `json:"off,omitempty"`
	}{"pending_approval", kind, true, replaced, read, off})
	return string(out)
}

// Block is the `<cards>` block of a session's first message, with its leading newline: the pending
// cards, so the bot doesn't propose them again. "" when there are none. It shows the cards of the
// last 14 days, the 20 newest at most, in at most 4096 bytes, and counts the pending cards it left
// out in one line.
func Block(owner string, pending []store.Card, now time.Time) string {
	if len(pending) == 0 {
		return ""
	}
	cutoff := now.AddDate(0, 0, -14)
	recent := slices.DeleteFunc(slices.Clone(pending), func(c store.Card) bool { return c.At.Before(cutoff) })
	if len(recent) > 20 {
		recent = recent[len(recent)-20:]
	}
	lines := make([]string, len(recent))
	for i, c := range recent {
		lines[i] = fmt.Sprintf("- card waiting for %s's answer since %s: %s \"%s\"",
			owner, c.At.UTC().Format("2006-01-02"), what(c), clip(c.Text, 80))
	}
	for {
		body := slices.Clone(lines)
		switch left := len(pending) - len(lines); left {
		case 0:
		case 1:
			body = append(body, "- 1 older pending card")
		default:
			body = append(body, fmt.Sprintf("- %d older pending cards", left))
		}
		block := "\n<cards>\nWaiting for an answer: don't propose these again.\n"
		if len(body) > 0 {
			block += strings.Join(body, "\n") + "\n"
		}
		block += "</cards>"
		if len(block) <= 4096 || len(lines) == 0 {
			return block
		}
		lines = lines[1:]
	}
}

// Told words how a card ended as the line the bot is told it by, which rides the owner's next
// message.
func Told(owner string) store.Told {
	return func(c store.Card) string { return "[Update: " + described(owner, c) + "]" }
}

// what is what a pending card would do, up to its text.
func what(c store.Card) string {
	if c.Kind == api.CardSend {
		return "send to " + recipient(c) + ":"
	}
	return whatOwn(c)
}

// recipient is who a send goes to: the bot's label and the id beside it, since the label is the
// bot's word and the id is what goes out. A card without a label shows the id.
func recipient(c store.Card) string {
	if c.Label == "" {
		return c.Channel
	}
	return c.Label + " (" + c.Channel + ")"
}

// described is how a card stands for a card that is no longer pending.
func described(owner string, c store.Card) string {
	if c.Kind != api.CardSend {
		return DescribedOwn(owner, c)
	}
	to := recipient(c)
	switch c.State {
	case api.CardDone:
		if c.Final != c.Text {
			return fmt.Sprintf(`%s edited and sent your message to %s: "%s"`, owner, to, c.Final)
		}
		return fmt.Sprintf(`%s sent your message to %s: "%s"`, owner, to, c.Text)
	case api.CardFailed:
		return fmt.Sprintf("the send to %s didn't go: %s", to, c.Result)
	case api.CardDiscarded:
		return fmt.Sprintf("%s discarded the message to %s", owner, to)
	case api.CardStale:
		return fmt.Sprintf("the card for %s was stale (its draft changed), nothing sent", to)
	case api.CardReplaced:
		return fmt.Sprintf("the card for %s was replaced by a newer one", to)
	case api.CardUnsure:
		return fmt.Sprintf("the send to %s may have gone out; check Slack", to)
	}
	return fmt.Sprintf("%s clicked Send on the message to %s; it is going out now", owner, to)
}

// clip is s cut to n characters with "..." after it when it was longer.
func clip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n]) + "..."
}

func deny(message string) protocol.CanUseToolResult {
	return protocol.CanUseToolResult{Behavior: "deny", Message: message}
}
