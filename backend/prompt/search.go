package prompt

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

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
var _filler = []string{"an", "and", "are", "at", "be", "did", "do", "for", "in", "is", "it", "me",
	"my", "of", "on", "or", "so", "the", "to", "was", "we", "you"}

// SearchChat answers a search_chat call of the claimed run: the bot's exchanges that hold the
// query's words, as recent chat shows them, each with its time. It returns outside with
// store.ReadChat when one of them is Outside.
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
		words[i] = strings.TrimFunc(w, unicode.IsPunct)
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
		return searched("no message in this chat has those words", false), outside, nil
	}
	blocks := make([]string, len(found))
	for i, f := range found {
		e := f.Exchange
		outside = carried(outside, []store.Exchange{e})
		e.Say, e.Reply = cut(e.Say), cut(e.Reply)
		blocks[i] = "[" + Stamp(f.At, loc) + "]\n" + chatLines(c.Owner, []store.Exchange{e})
	}
	return searched(strings.Join(blocks, "\n\n"), false), outside, nil
}

func cut(text string) string {
	r := []rune(strings.TrimSpace(text))
	if len(r) <= _matchRunes {
		return string(r)
	}
	return string(r[:_matchRunes]) + "…"
}

func searched(text string, isError bool) protocol.CallToolResult {
	return protocol.CallToolResult{Content: []protocol.TextContent{{Type: "text", Text: text}}, IsError: isError}
}
