package run

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"reefbot/store"
)

var _northAmerican = []string{
	"EST", "EDT", "CST", "CDT", "MST", "MDT", "PST", "PDT", "AKST", "AKDT", "AST", "ADT",
}

type plan struct {
	system string // the system prompt
	hash   string // its hash, which the session keeps
	resume string
	prompt string
	date   string  // today in the bot's zone, YYYY-MM-DD
	spent  float64 // what the resumed session cost before this run; claude reports its total
	seen   map[string]string
}

func (wk *Worker) plan(ctx context.Context, botID int64, c store.Claim, events string,
	now time.Time) (plan, error) {
	loc, err := time.LoadLocation(c.Timezone)
	if err != nil {
		return plan{}, fmt.Errorf("time zone %q: %w", c.Timezone, err)
	}
	last, err := wk.store.LastRun(ctx, botID)
	if err != nil {
		return plan{}, err
	}
	snap, err := wk.memory.Snapshot(botID)
	if err != nil {
		return plan{}, err
	}
	system := systemPrompt(c.Owner, c.Persona)
	sum := sha256.Sum256([]byte(system))
	p := plan{system: system, hash: hex.EncodeToString(sum[:]),
		date: now.In(loc).Format(time.DateOnly), seen: maps.Clone(snap.Hashes)}

	if resumes(last, now, p.date, p.hash) {
		p.resume, p.prompt, p.spent = last.Session.ID, events, last.SpentUSD
		if changed := changedFiles(last.Session.Seen, snap.Hashes); len(changed) > 0 {
			p.prompt = "<known>\nChanged since you last saw them: " + strings.Join(changed, ", ") +
				". This copy replaces the earlier one; read a changed file again before relying " +
				"on what you read before:\n" + snap.Known + "\n</known>\n\n" + events
		}
		return p, nil
	}
	exchanges, err := wk.store.Exchanges(ctx, botID, 5)
	if err != nil {
		return plan{}, err
	}
	p.prompt = "<known>\n" + snap.Known + "\n</known>\n\n" + recentChat(c.Owner, exchanges) +
		"[Now: " + stamp(now, loc) + "]\n" + events
	return p, nil
}

// resumes is the one rule for a run: it continues the bot's last session only when that run
// committed, ended under 60 minutes ago (the prompt cache lasts an hour), its last model call was
// under 40k tokens, today in the bot's zone is the date it ran on, and the system prompt is the
// session's (claude keeps a resumed session's first one, tools included). Otherwise a new session.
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
	}
	return "<recent_chat>\nThe last messages of this chat:\n\n" + strings.Join(lines, "\n\n") +
		"\n</recent_chat>\n\n"
}

// stamp is t in loc as the mock-up writes [Now: …]: "Thu, Dec 3, 2026, 16:46 UTC (UTC)".
func stamp(t time.Time, loc *time.Location) string {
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
