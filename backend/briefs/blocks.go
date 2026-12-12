package briefs

import (
	"regexp"
	"strconv"
	"strings"
	"time"

	"reefbot/prompt"
	"reefbot/store"
)

var (
	// _idStamp and _idTS are the two ways an item's id says when it was asked: a time, as the tool's
	// example has it, or the connector's Message TS.
	_idStamp = regexp.MustCompile(`^slack:[^:]+:(\d{4}-\d\d-\d\dT\d\d:\d\d)`)
	_idTS    = regexp.MustCompile(`^slack:[^:]+:(\d+)\.\d+$`)
)

// Bookmarks is the <bookmarks> block of a routine run's first message, with its leading newline:
// each source's time to read from, in the bot's zone as well as UTC. A source with no bookmark reads
// from FirstWindow before the run's start. Slack's line says how to search from its time. "" when it
// has no sources.
func Bookmarks(sources []string, marks map[string]time.Time, started time.Time, zone string) string {
	if len(sources) == 0 {
		return ""
	}
	loc := location(zone)
	lines := make([]string, 0, len(sources))
	for _, source := range sources {
		since, ok := marks[source]
		if !ok {
			since = started.Add(-store.FirstWindow)
		}
		line := "- " + source + ": since " + since.UTC().Format("2006-01-02T15:04") + "Z (" +
			prompt.Stamp(since, loc) + ")"
		if source == "slack" {
			// The connector's search finds nothing for after:<Unix time> in its query, and has no OR.
			line += ". To search it from then, give slack_search_public after \"" +
				strconv.FormatInt(since.Unix(), 10) + "\", or put after:" +
				since.UTC().AddDate(0, 0, -1).Format(time.DateOnly) + " in the query; a Unix time in the " +
				"query finds nothing, and search takes keywords, with no OR."
		}
		lines = append(lines, line)
	}
	return "\n<bookmarks>\nRead each source from its time; what came before was covered by an earlier " +
		"run:\n" + strings.Join(lines, "\n") + "\n</bookmarks>"
}

// _ledgerBytes is the most the <ledger> block may be, so a long ledger can't crowd out the run's
// own work.
const _ledgerBytes = 8 << 10

// Ledger is the <ledger> block of a routine run's first message, with its leading newline: the bot's
// open items in the order given, each with when it was asked, or first reported, and last reported,
// in the bot's zone. It holds as many as fit in 8 KB, then says how many it left out. "" when none
// is open.
func Ledger(open []store.Reported, zone string) string {
	if len(open) == 0 {
		return ""
	}
	loc := location(zone)
	date := func(t time.Time) string { return t.In(loc).Format(time.DateOnly) }
	const head, tail = "\n<ledger>\nOpen items earlier runs reported:", "\n</ledger>"
	lines := make([]string, len(open))
	size := len(head) + len(tail)
	for i, r := range open {
		asked := "first reported " + date(r.First)
		if t, ok := askedAt(r.ID); ok {
			asked = "asked " + date(t)
		}
		lines[i] = "\n- " + r.ID + ": " + asked + ", last reported " + date(r.Last) + ": " + r.Summary
		size += len(lines[i])
	}
	if size <= _ledgerBytes {
		return head + strings.Join(lines, "") + tail
	}
	older := func(n int) string { return "\n- " + strconv.Itoa(n) + " older items not shown" }
	size = len(head) + len(tail) + len(older(len(open)))
	shown := 0
	for _, line := range lines {
		if size+len(line) > _ledgerBytes {
			break
		}
		size += len(line)
		shown++
	}
	return head + strings.Join(lines[:shown], "") + older(len(open)-shown) + tail
}

// askedAt is when the item's id says it was asked.
func askedAt(id string) (time.Time, bool) {
	if m := _idStamp.FindStringSubmatch(id); m != nil {
		t, err := time.Parse("2006-01-02T15:04", m[1])
		return t, err == nil
	}
	if m := _idTS.FindStringSubmatch(id); m != nil {
		sec, err := strconv.ParseInt(m[1], 10, 64)
		return time.Unix(sec, 0), err == nil
	}
	return time.Time{}, false
}

func location(zone string) *time.Location {
	if loc, err := time.LoadLocation(zone); err == nil {
		return loc
	}
	return time.UTC
}
