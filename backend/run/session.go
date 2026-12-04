package run

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"reefbot/store"
)

// _northAmerican are the zone abbreviations an en-US browser writes as they are.
var _northAmerican = []string{
	"EST", "EDT", "CST", "CDT", "MST", "MDT", "PST", "PDT", "AKST", "AKDT", "AST", "ADT", "HAST", "HADT",
}

// plan is what a run needs before it starts: the session to continue ("" starts a new one), the
// message to send, and what its session will have seen of the bot's memory.
type plan struct {
	resume string
	prompt string
	date   string  // today in the bot's zone, YYYY-MM-DD
	spent  float64 // what the resumed session cost before this run; claude reports its running total
	seen   map[string]string
}

// plan decides whether the run continues the bot's last session and builds its message. events is
// the owner's text for the run.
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
	p := plan{date: now.In(loc).Format(time.DateOnly), seen: maps.Clone(snap.Hashes)}

	if resumes(last, now, p.date) {
		p.resume, p.prompt, p.spent = last.ID, events, last.SpentUSD
		if changed := changedFiles(last.Seen, snap.Hashes); len(changed) > 0 {
			p.prompt = "<known>\nChanged since you last saw them: " + strings.Join(changed, ", ") +
				". This copy replaces the earlier one; read a changed file again before relying on what " +
				"you read before:\n" + snap.Known + "\n</known>\n\n" + events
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
// under 40k tokens, and today in the bot's zone is the date it ran on. Otherwise a new session.
func resumes(last store.Last, now time.Time, today string) bool {
	return last.ID != "" &&
		now.Sub(last.EndedAt) < 60*time.Minute &&
		last.Tokens < 40_000 &&
		last.Date == today
}

// changedFiles lists the memory files and progress items whose hash is not what the session saw,
// a file added or removed since included.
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

// recentChat is a new session's last exchanges as plain text, "" when there are none.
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
	case strings.HasPrefix(t.Location().String(), "America/") && slices.Contains(_northAmerican, abbr),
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
