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

	// _tidy is the system prompt of the nightly memory tidy, with {owner} to fill: it has no core
	// prompt and no persona.
	//
	//go:embed tidy_system.md
	_tidy string
)

// _knownKey is the name in Plan.Seen of what in <known> after memory's is hashed (not the jobs and
// artifacts), but for Web's line: turning Web on or off starts a new session. The "Changed since you last saw them" line names it as it stands.
const _knownKey = "skills, routines, cards, Slack links and GitHub settings"

var _northAmerican = []string{
	"EST", "EDT", "CST", "CDT", "MST", "MDT", "PST", "PDT", "AKST", "AKDT", "AST", "ADT",
}

// A resumed session ends when it has grown _growth input tokens past its first model call, or is over
// _ceiling in all: the first call is the session's own weight, the rest is what the chat added.
const (
	_growth  = 35_000
	_ceiling = 80_000
)

// A new session whose last run ended under _handoffWithin ago holds _handoffExchanges of recent chat
// in place of _exchanges: the owner is likely still on the same thing.
const (
	_exchanges        = 5
	_handoffExchanges = 10
	_handoffWithin    = 15 * time.Minute
)

// Plan is what one run sends the model.
type Plan struct {
	System string // the system prompt
	Hash   string // the hash of the system prompt and the tools, which the session keeps
	Resume string
	Prompt string
	Date   string  // today in the bot's zone, YYYY-MM-DD
	Spent  float64 // what the resumed session cost before this run; claude reports its total
	Seen   map[string]string
	// Outside is what the session this run resumes, or for the first run on a job the chat before it, has
	// read from outside: it starts the run's.
	Outside store.Reads
	// Base is the session's first model call's input tokens when it is a resumed one's; a new
	// session's is known only when its run ends.
	Base int
	// Mark is the bot's highest outbox id when the prompt was built: the briefs above it are for the next run.
	Mark int64
	// Turn is the run's place in its session, from 1.
	Turn int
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
	mark, err := st.BriefMark(ctx, botID)
	if err != nil {
		return Plan{}, err
	}
	snap, err := mem.Snapshot(botID)
	if err != nil {
		return Plan{}, err
	}
	system := systemPrompt(c)
	sum := sha256.Sum256(append([]byte(system+"\x00"), tools...))
	p := Plan{System: system, Hash: hex.EncodeToString(sum[:]),
		Date: now.In(loc).Format(time.DateOnly), Seen: maps.Clone(snap.Hashes), Mark: mark, Turn: 1}
	knownSum := sha256.Sum256([]byte(seen))
	p.Seen[_knownKey] = hex.EncodeToString(knownSum[:])

	if c.Timer == nil && resumes(last, now, p.Date, p.Hash) {
		p.Resume, p.Prompt, p.Spent = last.Session.ID, events, last.SpentUSD
		p.Outside, p.Base, p.Turn = last.Session.Outside, last.Session.Base, last.Turn+1
		briefs, err := st.BriefsSince(ctx, botID, last.Session.Mark, mark)
		if err != nil {
			return Plan{}, err
		}
		p.Prompt = sinceLastTurn(c.Owner, briefs) + events
		if changed := changedFiles(last.Session.Seen, p.Seen); len(changed) > 0 {
			p.Prompt = "<known>\nChanged since you last saw them: " + strings.Join(changed, ", ") +
				". This copy replaces the earlier one; read a changed file again before relying " +
				"on what you read before:\n" + snap.Known + known + "\n</known>\n\n" + p.Prompt
		}
		return p, nil
	}
	// The first run on a job follows from what setup read, though its session is new.
	if slices.ContainsFunc(c.Events, func(e store.Event) bool { return e.Source == "start" }) {
		if p.Outside, err = st.ChatReads(ctx, botID); err != nil {
			return Plan{}, err
		}
	}
	n := _exchanges
	if c.Timer == nil && now.Sub(last.EndedAt) < _handoffWithin {
		n = _handoffExchanges
	}
	exchanges, err := st.Exchanges(ctx, botID, n)
	if err != nil {
		return Plan{}, err
	}
	p.Prompt = "<known>\n" + snap.Known + known + "\n</known>\n\n" + recentChat(c.Owner, exchanges) +
		"[Now: " + Stamp(now, loc) + "]\n" + events
	return p, nil
}

// Tidy plans the nightly memory tidy's run at now: a new session whose first message is the memory
// without its progress items and without recent chat (the tidy has no tool for either), known's
// blocks, the time, and then instruction. Its system prompt is the memory worker's, not the core
// prompt with the bot's persona.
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
	return Plan{System: strings.ReplaceAll(_tidy, "{owner}", c.Owner),
		Prompt: "<known>\n" + snap.Files + known + "\n</known>\n\n[Now: " + Stamp(now, loc) + "]\n" + instruction}, nil
}

// resumes is the one rule for a chat run (a timer run always starts a new session): it continues
// the bot's last session only when that run
// committed, ended under 60 minutes ago (the prompt cache lasts an hour), its last model call is
// within _growth of the session's first and under _ceiling, today in the bot's zone is the date it
// ran on, and the system prompt and tools (as one hash) are the session's: claude keeps a resumed
// session's first of each. Otherwise a new session.
func resumes(last store.Last, now time.Time, today, system string) bool {
	return last.Session.ID != "" &&
		now.Sub(last.EndedAt) < 60*time.Minute &&
		last.Session.Tokens-last.Session.Base <= _growth &&
		last.Session.Tokens <= _ceiling &&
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
	return "<recent_chat>\nThe last messages of this chat:\n\n" + chatLines(owner, exchanges) +
		"\n</recent_chat>\n\n"
}

// sinceLastTurn is the briefs a resumed session has not seen: they were posted in the chat after
// its last run's prompt was built.
func sinceLastTurn(owner string, briefs []store.Exchange) string {
	if len(briefs) == 0 {
		return ""
	}
	return "<since_last_turn>\nPosted in this chat since your last turn:\n\n" + chatLines(owner, briefs) +
		"\n</since_last_turn>\n\n"
}

func chatLines(owner string, exchanges []store.Exchange) string {
	lines := make([]string, len(exchanges))
	for i, e := range exchanges {
		lines[i] = owner + ": " + e.Say + "\nYou: " + strings.TrimSpace(e.Reply)
		if e.Label != "" {
			lines[i] = "(" + e.Label + ")\nYou: " + strings.TrimSpace(e.Reply)
		}
	}
	return strings.Join(lines, "\n\n")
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
// An empty persona is setup: setup.md goes in its place, with what the bot can use now.
func systemPrompt(c store.Claim) string {
	persona := c.Persona
	if strings.TrimSpace(persona) == "" {
		persona = strings.Replace(_setup, "{capabilities_manifest}", capabilities(c), 1)
	}
	fill := strings.NewReplacer("{owner}", c.Owner).Replace
	return strings.Replace(fill(_core), "{persona}", strings.TrimSpace(fill(persona)), 1)
}

// _capabilities are the switches setup lists, in this order: a bot has one when its claim has the
// connection (or Web) on, and the setup is told the others are not connected. The connection names
// are connections', which a shared package can't import.
var _capabilities = []struct{ connection, name, what string }{
	{"slack", "Slack", "read channels and threads; a message goes out only after {owner} approves it"},
	{"github:code", "GitHub code", "read repositories, files, branches and commits"},
	{"github:pulls", "GitHub pull requests", "read and search pull requests"},
	{"github:issues", "GitHub issues", "read and search issues"},
	{"github:ci", "GitHub CI", "read workflow runs and job logs"},
}

// capabilities is what c's switches let the bot do, one line each. It states the switches, not
// whether a sign-in works: a capability that is off reads "Not connected yet". A GitHub group is on
// only with "github" itself, which adds the server.
func capabilities(c store.Claim) string {
	const off = "Not connected yet"
	var lines []string
	for _, k := range _capabilities {
		what := off
		if slices.Contains(c.Connections, k.connection) &&
			(!strings.HasPrefix(k.connection, "github:") || slices.Contains(c.Connections, "github")) {
			what = k.what
		}
		lines = append(lines, k.name+": "+what)
	}
	coding := map[string]string{
		"explore": "explore jobs that read a repo and answer questions about its code",
		"code":    "explore jobs, and coding jobs that change a repo's code in a branch for a draft pull request",
	}[c.Coding]
	if coding == "" {
		coding = off
	}
	web := off
	if c.Web {
		web = "search the web, and research jobs that read pages and report"
	}
	return strings.Join(append(lines, "Coding: "+coding, "Web: "+web), "\n")
}
