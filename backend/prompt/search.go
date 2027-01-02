package prompt

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"reefbot/protocol"
	"reefbot/store"
)

// A search gives _matches exchanges, each side cut at _matchRunes characters, so its result stays
// small beside the rest of the session.
const (
	_matches    = 10
	_matchRunes = 1500
)

// _filler are words in so many messages that they say nothing of which one is meant.
var _filler = []string{"about", "an", "and", "are", "at", "be", "did", "do", "for", "have", "how", "in",
	"is", "it", "me", "much", "my", "of", "on", "or", "said", "say", "so", "tell", "that", "the", "this",
	"to", "told", "was", "we", "what", "when", "where", "which", "who", "with", "you"}

// SearchChat answers a search_chat call of the claimed run: the bot's exchanges that hold the
// query's words, as recent chat shows them, each with its time. It returns outside with
// store.ReadChat when one of them is Tainted.
func SearchChat(ctx context.Context, st *store.Store, c store.Claim, input json.RawMessage,
	outside store.Reads) (protocol.CallToolResult, store.Reads, error) {
	var in struct {
		Query string `json:"query"`
	}
	_ = json.Unmarshal(input, &in)
	words := strings.FieldsFunc(strings.ToLower(in.Query), func(r rune) bool {
		return unicode.IsSpace(r) || r == '-'
	})
	for i, w := range words {
		w = strings.TrimFunc(w, unicode.IsPunct)
		words[i] = strings.TrimSuffix(strings.TrimSuffix(w, "'s"), "’s")
	}
	words = slices.DeleteFunc(words, func(w string) bool {
		return len([]rune(w)) < 2 || slices.Contains(_filler, w)
	})
	if len(words) == 0 {
		return searched("give a few key words to search for, e.g. plumber quote tap", true), outside, nil
	}
	loc, err := time.LoadLocation(c.Timezone)
	var found []store.Found
	if err == nil {
		found, err = st.SearchChat(ctx, c.Bot, words, _matches)
	}
	if err != nil {
		return searched("the chat can't be searched", true), outside, fmt.Errorf("search chat: %w", err)
	}
	if len(found) == 0 {
		return searched("no answered message in this chat has those words", false), outside, nil
	}
	blocks := make([]string, len(found))
	for i, f := range found {
		if f.Tainted {
			outside = outside.With(store.ReadChat)
		}
		e := f.Exchange
		e.Say, e.Reply = cut(e.Say, words), cut(e.Reply, words)
		blocks[i] = "[" + Stamp(f.At, loc) + "]\n" + chatLines(c.Owner, []store.Exchange{e})
	}
	return searched(strings.Join(blocks, "\n\n"), false), outside, nil
}

// cut is the first _matchRunes characters of text or, when none of words is in them, those around the
// first place one is.
func cut(text string, words []string) string {
	r := []rune(strings.TrimSpace(text))
	if len(r) <= _matchRunes {
		return string(r)
	}
	lower := strings.Map(unicode.ToLower, string(r)) // rune for rune, so a place in it is one in r
	from := len(r)
	for _, w := range words {
		if i := strings.Index(lower, w); i >= 0 {
			from = min(from, utf8.RuneCountInString(lower[:i]))
		}
	}
	if from == len(r) || from < _matchRunes {
		return string(r[:_matchRunes]) + "…"
	}
	from = min(from-_matchRunes/2, len(r)-_matchRunes)
	out := "…" + string(r[from:from+_matchRunes])
	if from+_matchRunes < len(r) {
		out += "…"
	}
	return out
}

func searched(text string, isError bool) protocol.CallToolResult {
	return protocol.CallToolResult{Content: []protocol.TextContent{{Type: "text", Text: text}}, IsError: isError}
}
