package briefs

import (
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"reefbot/prompt"
	"reefbot/store"
)

// Since is when a read of the source starts: its bookmark, or FirstWindow before started when it has
// none. A channel of it ("" for the source whole) starts at the later of that and its own bookmark,
// kept as "<source>:<channel>". No read starts before started less store.LookBack.
func Since(marks map[string]time.Time, started time.Time, source, channel string) time.Time {
	since, ok := marks[source]
	if !ok {
		since = started.Add(-store.FirstWindow)
	}
	if own := marks[source+":"+channel]; channel != "" && own.After(since) {
		since = own
	}
	if floor := started.Add(-store.LookBack); since.Before(floor) {
		since = floor
	}
	return since
}

// Bookmarks is the <bookmarks> block of a routine run's first message, with its leading newline:
// each source's time to read from (see Since), in the bot's zone as well as UTC. Slack's line says
// how to search and to read a channel from its time, and a channel with a bookmark of its own newer
// than that has a line after it. "" when it has no sources.
func Bookmarks(sources []string, marks map[string]time.Time, started time.Time, zone string) string {
	if len(sources) == 0 {
		return ""
	}
	loc := location(zone)
	when := func(t time.Time) string {
		return ": since " + t.UTC().Format("2006-01-02T15:04") + "Z (" + prompt.Stamp(t, loc) + ")"
	}
	// slack_read_channel takes its oldest as a ts: seconds, a dot, microseconds.
	readFrom := func(t time.Time, channel string) string {
		return "To read " + channel + " from then, give slack_read_channel oldest \"" +
			strconv.FormatInt(t.Unix(), 10) + ".000000\" and page to the end."
	}
	lines := make([]string, 0, len(sources))
	for _, source := range sources {
		since := Since(marks, started, source, "")
		line := "- " + source + when(since)
		if source == "slack" {
			// The connector's search finds nothing for after:<Unix time> in its query, and has no OR.
			line += ". To search it from then, give slack_search_public after \"" +
				strconv.FormatInt(since.Unix(), 10) + "\", or put after:" +
				since.UTC().AddDate(0, 0, -1).Format(time.DateOnly) + " in the query; a Unix time in the " +
				"query finds nothing, and search takes keywords, with no OR. " +
				readFrom(since, "a channel")
		}
		lines = append(lines, line)
		if source != "slack" {
			continue
		}
		for _, key := range slices.Sorted(maps.Keys(marks)) {
			channel, ok := strings.CutPrefix(key, source+":")
			if own := Since(marks, started, source, channel); ok && own.After(since) {
				lines = append(lines, "- "+key+when(own)+". "+readFrom(own, "it"))
			}
		}
	}
	return "\n<bookmarks>\nRead each source from its time; what came before was covered by an earlier " +
		"run:\n" + strings.Join(lines, "\n") + "\n</bookmarks>"
}

// _ledgerBytes is the most the <ledger> block may be, so a long ledger can't crowd out the run's
// own work.
const _ledgerBytes = 8 << 10

// Ledger is the <ledger> block of a routine run's first message, with its leading newline, and what a
// chat's resolve_item lists: the bot's open items in the order given, each with when it was asked, or first reported, and last reported,
// in the bot's zone. It holds as many as fit in 8 KB, then says how many it left out. "" when none
// is open.
func Ledger(open []store.Reported, zone string) string {
	if len(open) == 0 {
		return ""
	}
	loc := location(zone)
	date := func(t time.Time) string { return t.In(loc).Format(time.DateOnly) }
	const head = "\n<ledger>\nOpen items earlier runs reported. News on one, even in a newer message, is " +
		"told under its id here:"
	const tail = "\n</ledger>"
	lines := make([]string, len(open))
	size := len(head) + len(tail)
	for i, r := range open {
		asked := "first reported " + date(r.First)
		if t, ok := store.SlackAsked(r.ID); ok {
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

func location(zone string) *time.Location {
	if loc, err := time.LoadLocation(zone); err == nil {
		return loc
	}
	return time.UTC
}
