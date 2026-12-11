// Package prompt builds what a run sends the model: the system prompt, the first message of a new
// session, and the rule for when a run resumes the last session.
package prompt

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"reefbot/memory"
	"reefbot/store"
)

var (
	// _core is the core prompt: the same for every bot, with {owner} and {persona} to fill.
	//
	//go:embed core.md
	_core string

	// _setup goes in the persona's place while a bot's persona is empty, with {owner} to fill.
	//
	//go:embed setup.md
	_setup string
)

// _knownKey is the name in Plan.Seen of what in <known> after memory's is hashed (not the jobs and
// artifacts); the "Changed since you last saw them" line names it as it stands.
const _knownKey = "skills, routines, cards, Slack links and GitHub settings"

var _northAmerican = []string{
	"EST", "EDT", "CST", "CDT", "MST", "MDT", "PST", "PDT", "AKST", "AKDT", "AST", "ADT",
}

// Plan is what one run sends the model.
type Plan struct {
	System string // the system prompt
	Hash   string // the hash of the system prompt and the tools, which the session keeps
	Resume string
	Prompt string
	Date   string  // today in the bot's zone, YYYY-MM-DD
	Spent  float64 // what the resumed session cost before this run; claude reports its total
	Seen   map[string]string
	// Outside is what the session this run resumes has read from outside: it starts the run's.
	Outside store.Reads
}

// Build plans the run that claimed events (the owner's messages, joined, or a timer's text) at now. tools says which
// tools the run has (their definitions and the connections wired): claude keeps a resumed session's
// first tool list, so the session is resumed only by a run with the same tools. known is the index
// blocks the features add to <known> after memory's, each with its leading newline; seen is the part
// of them whose change sends <known> again to a resumed session.
func Build(ctx context.Context, st *store.Store, mem *memory.Memory, botID int64, c store.Claim,
	events, known, seen string, tools []byte, now time.Time) (Plan, error) {
	loc, err := time.LoadLocation(c.Timezone)
	if err != nil {
		return Plan{}, fmt.Errorf("time zone %q: %w", c.Timezone, err)
	}
	last, err := st.LastRun(ctx, botID)
	if err != nil {
		return Plan{}, err
	}
	snap, err := mem.Snapshot(botID)
	if err != nil {
		return Plan{}, err
	}
	system := systemPrompt(c.Owner, c.Persona)
	sum := sha256.Sum256(append([]byte(system+"\x00"), tools...))
	p := Plan{System: system, Hash: hex.EncodeToString(sum[:]),
		Date: now.In(loc).Format(time.DateOnly), Seen: maps.Clone(snap.Hashes)}
	knownSum := sha256.Sum256([]byte(seen))
	p.Seen[_knownKey] = hex.EncodeToString(knownSum[:])

	if c.Timer == nil && resumes(last, now, p.Date, p.Hash) {
		p.Resume, p.Prompt, p.Spent = last.Session.ID, events, last.SpentUSD
		p.Outside = last.Session.Outside
		if changed := changedFiles(last.Session.Seen, p.Seen); len(changed) > 0 {
			p.Prompt = "<known>\nChanged since you last saw them: " + strings.Join(changed, ", ") +
				". This copy replaces the earlier one; read a changed file again before relying " +
				"on what you read before:\n" + snap.Known + known + "\n</known>\n\n" + events
		}
		return p, nil
	}
	exchanges, err := st.Exchanges(ctx, botID, 5)
	if err != nil {
		return Plan{}, err
	}
	p.Prompt = "<known>\n" + snap.Known + known + "\n</known>\n\n" + recentChat(c.Owner, exchanges) +
		"[Now: " + Stamp(now, loc) + "]\n" + events
	return p, nil
}

// Tidy plans the nightly memory tidy's run at now: a new session whose first message is the memory
// without its progress items and without recent chat (the tidy has no tool for either), known's
// blocks, the time, and then instruction.
func Tidy(mem *memory.Memory, botID int64, c store.Claim, known, instruction string,
	now time.Time) (Plan, error) {
	loc, err := time.LoadLocation(c.Timezone)
	if err != nil {
		return Plan{}, fmt.Errorf("time zone %q: %w", c.Timezone, err)
	}
	snap, err := mem.Snapshot(botID)
	if err != nil {
		return Plan{}, err
	}
	return Plan{System: systemPrompt(c.Owner, c.Persona), Prompt: "<known>\n" + snap.Files + known +
		"\n</known>\n\n[Now: " + Stamp(now, loc) + "]\n" + instruction}, nil
}

// resumes is the one rule for a chat run (a timer run always starts a new session): it continues
// the bot's last session only when that run
// committed, ended under 60 minutes ago (the prompt cache lasts an hour), its last model call was
// under 40k tokens, today in the bot's zone is the date it ran on, and the system prompt and tools
// (as one hash) are the session's: claude keeps a resumed session's first of each. Otherwise a new
// session.
func resumes(last store.Last, now time.Time, today, system string) bool {
	return last.Session.ID != "" &&
		now.Sub(last.EndedAt) < 60*time.Minute &&
		last.Session.Tokens < 40_000 &&
		last.Session.Date == today &&
		last.Session.System == system
}

func changedFiles(seen, now map[string]string) []string {
	var out []string
	for name, hash := range now {
		if seen[name] != hash {
			out = append(out, name)
		}
	}
	for name := range seen {
		if _, ok := now[name]; !ok {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

func recentChat(owner string, exchanges []store.Exchange) string {
	if len(exchanges) == 0 {
		return ""
	}
	lines := make([]string, len(exchanges))
	for i, e := range exchanges {
		lines[i] = owner + ": " + e.Say + "\nYou: " + strings.TrimSpace(e.Reply)
		if e.Label != "" {
			lines[i] = "(" + e.Label + ")\nYou: " + strings.TrimSpace(e.Reply)
		}
	}
	return "<recent_chat>\nThe last messages of this chat:\n\n" + strings.Join(lines, "\n\n") +
		"\n</recent_chat>\n\n"
}

// Stamp is t in loc as [Now: …] shows it: "Thu, Dec 3, 2026, 16:46 UTC (UTC)".
func Stamp(t time.Time, loc *time.Location) string {
	t = t.In(loc)
	return t.Format("Mon, Jan 2, 2006, 15:04") + " " + zoneName(t) + " (" + loc.String() + ")"
}

// zoneName is the short zone name as JavaScript's en-US "short" writes it: UTC, the North American
// abbreviations (EST, PDT…), else GMT with the offset (GMT, GMT+5:30, GMT-8).
func zoneName(t time.Time) string {
	abbr, offset := t.Zone()
	switch {
	case abbr == "UTC":
		return "UTC"
	case strings.HasPrefix(t.Location().String(), "America/") &&
		slices.Contains(_northAmerican, abbr),
		t.Location().String() == "Pacific/Honolulu":
		return abbr
	case offset == 0:
		return "GMT"
	}
	sign := "+"
	if offset < 0 {
		sign, offset = "-", -offset
	}
	if offset%3600 == 0 {
		return fmt.Sprintf("GMT%s%d", sign, offset/3600)
	}
	return fmt.Sprintf("GMT%s%d:%02d", sign, offset/3600, offset%3600/60)
}

// systemPrompt is the core prompt with the owner's name in every {owner}, the persona's included.
// An empty persona is setup: setup.md goes in its place.
func systemPrompt(owner, persona string) string {
	if strings.TrimSpace(persona) == "" {
		persona = _setup
	}
	fill := strings.NewReplacer("{owner}", owner).Replace
	return strings.Replace(fill(_core), "{persona}", strings.TrimSpace(fill(persona)), 1)
}
