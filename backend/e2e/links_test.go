package e2e

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"

	"reefbot/internal/fakeslack"
)

type check struct {
	name string
	ok   bool
}

// linksCheck is the mock-up runner's check on every scenario: each link in the replies comes from what
// a Slack call returned, the known text (the seeded memory and what the owner wrote), the job reports it
// read or the source the fake web search returns, _webSource. A Slack archive link on the workspace's
// own address, https://example.slack.com, also passes when its channel and message ts are those of a
// message a call returned: the connector's reads carry a ts, not a link, so the bot builds the link
// itself. A GitHub link to a repo also passes when a GitHub call was given that owner and repo (repos
// has each as "owner/repo") or the known text names what it links: the repo, or a PR or issue of it by
// number. A report counts only for the links written in it: a repo and a number it mentions apart make
// no link.
func linksCheck(known, replies string, calls []fakeslack.Call, repos map[string]bool, reports ...string) check {
	var seen strings.Builder
	seen.WriteString(known + "\n" + _webSource + "\n" + strings.Join(reports, "\n"))
	for _, c := range calls {
		seen.WriteString("\n" + c.Output)
	}
	read := map[string]bool{}
	for _, l := range links(seen.String()) {
		read[l] = true
	}
	chans, msgs := slackRead(calls)
	var made []string
	for _, l := range links(replies) {
		if !read[l] && !readArchive(l, chans, msgs) && !readRepo(l, repos) && !namedIn(l, known) {
			made = append(made, l)
		}
	}
	name := "links come from what it read"
	if len(made) > 0 {
		name += ": " + strings.Join(made, " ")
	}
	return check{name, len(made) == 0}
}

// _webSource is the one source the fake web search returns, which the bot may link.
const _webSource = "https://fares.example.com/bengaluru-delhi"

var _repo = regexp.MustCompile(`^https://github\.com/([^/]+/[^/]+)`)

// _namedLink is a GitHub link to a repo, or to a PR or an issue of it.
var _namedLink = regexp.MustCompile(`^https://github\.com/([\w.-]+/[\w.-]+)(?:/(?:pull|issues)/(\d+)(?:/\w+)?)?/?$`)

// namedIn reports whether known has the repo of l as "owner/repo" and the number l links, if any, as
// "PR 12", "issue 7" or "#12".
func namedIn(l, known string) bool {
	m := _namedLink.FindStringSubmatch(l)
	return m != nil && regexp.MustCompile(`(^|[^\w.-])`+regexp.QuoteMeta(m[1])+`($|[^\w-])`).MatchString(known) &&
		(m[2] == "" || regexp.MustCompile(`(?i)(PR |pull request |issue |#)`+m[2]+`\b`).MatchString(known))
}

// readRepo reports whether l is a GitHub link into a repo a call was given.
func readRepo(l string, repos map[string]bool) bool {
	m := _repo.FindStringSubmatch(l)
	return m != nil && repos[m[1]]
}

var (
	_archive  = regexp.MustCompile(`^https://example\.slack\.com/archives/(\w+)(?:/p(\d{7,}))?`)
	_readHead = regexp.MustCompile(`Channel: #\S+ \((?:ID: )?(\w+)\)`)
	_readTS   = regexp.MustCompile(`Message[ _](?:TS|ts): (\d+\.\d+)`)
	_sentTS   = regexp.MustCompile(`"message_ts":"(\d+\.\d+)","channel_id":"(\w+)"`)
)

// slackRead is the channels and the messages ("channel ts") that the Slack calls returned: a
// send's result names the message it posted. A search result is one "### Result" chunk; any other
// call is one chunk, of the channel it was given.
func slackRead(calls []fakeslack.Call) (chans, msgs map[string]bool) {
	chans, msgs = map[string]bool{}, map[string]bool{}
	for _, c := range calls {
		var in struct {
			ChannelID string `json:"channel_id"`
		}
		_ = json.Unmarshal(c.Input, &in)
		if m := _sentTS.FindStringSubmatch(c.Output); m != nil {
			chans[m[2]] = true
			msgs[m[2]+" "+m[1]] = true
		}
		for chunk := range strings.SplitSeq(c.Output, "### Result") {
			ch, stamps := in.ChannelID, _readTS.FindAllStringSubmatch(chunk, -1)
			if m := _readHead.FindStringSubmatch(chunk); m != nil {
				ch = m[1]
				chans[ch] = true
			}
			for _, m := range stamps {
				chans[ch] = true
				msgs[ch+" "+m[1]] = true
			}
		}
	}
	return chans, msgs
}

// readArchive reports whether l is an archive link on the workspace's address to a message a call
// returned, or, with no message in it, to a channel one did. The p-number is the ts without its dot:
// the last 6 digits are the micros.
func readArchive(l string, chans, msgs map[string]bool) bool {
	m := _archive.FindStringSubmatch(l)
	switch {
	case m == nil:
		return false
	case m[2] == "":
		return chans[m[1]]
	}
	n := len(m[2]) - 6
	return msgs[m[1]+" "+m[2][:n]+"."+m[2][n:]]
}

var _link = regexp.MustCompile(`https?://[^\s)\]>"'\x60]+`)

func links(text string) []string {
	var out []string
	for _, l := range _link.FindAllString(strings.ReplaceAll(text, `\/`, "/"), -1) {
		out = append(out, strings.TrimRight(l, ".,;:"))
	}
	return out
}

func TestLinksCheck(t *testing.T) {
	t.Parallel()
	read := []fakeslack.Call{
		{Tool: "slack_read_channel", Input: json.RawMessage(`{"channel_id":"C_ENG"}`),
			Output: `{"messages":"Channel: #eng (C_ENG)\n\n=== Message from Sam === \nMessage TS: 1796373900.000106\n> hi\n\n"}`},
		{Tool: "slack_read_thread", Input: json.RawMessage(`{"channel_id":"D_RAVI","message_ts":"1796307000.000100"}`),
			Output: `{"messages":"=== THREAD PARENT MESSAGE ===\nMessage TS: 1796307000.000100\n> hey\n\n"}`},
		{Tool: "slack_search_public", Input: json.RawMessage(`{"query":"p99"}`),
			Output: `{"results":"### Result 1 of 1\nChannel: #releases (ID: C_RELEASES)\nMessage_ts: 1796116200.000100\n` +
				`Permalink: [link](https://example.slack.com/archives/C_RELEASES/p1796116200000100)\n"}`},
		{Tool: "slack_send_message", Input: json.RawMessage(`{"channel_id":"U_SAM","message":"hi"}`),
			Output: `{"message_link":"https://example.slack.com/archives/D_SAM/p1796404755000100","message_context":` +
				`{"message_ts":"1796404755.000100","channel_id":"D_SAM"}}`},
	}
	for _, tt := range []struct {
		reply string
		want  bool
	}{
		{"https://example.slack.com/archives/C_ENG/p1796373900000106", true},
		{"https://example.slack.com/archives/C_ENG/p1796373900000106?thread_ts=1796373900.000106&cid=C_ENG", true},
		{"https://example.slack.com/archives/C_RELEASES/p1796116200000100", true},
		{"https://example.slack.com/archives/D_RAVI", true},
		{"https://example.slack.com/archives/D_SAM/p1796404755000100?cid=D_SAM", true},
		{_webSource, true},
		{"https://www.google.com/search?q=cheapest+flights", false},
		{"https://slack.com/archives/C_ENG/p1796373900000106", false},
		{"https://example.com/archives/C_ENG/p1796373900000106", false},
		{"https://example.slack.com/archives/C_ENG/p1796373900000107", false},
		{"https://example.slack.com/archives/C_ENG/p1796307000000100", false},
		{"https://example.slack.com/archives/C_RANDOM", false},
		{"https://example.com/p1796373900000106", false},
		{"https://github.com/octocat/hello-world/pull/12/checks", true},
		{"https://github.com/octocat/hello-world/pull/12", true},
		{"https://github.com/octocat/hello-world", true},
		{"https://github.com/octocat/hello-world/pull/999", false},
		{"https://github.com/octocat/hello-world/commit/deadbeef", false},
		{"https://github.com/octocat/hello/pull/12", false},
		{"https://github.com/kfrost/hello-world/pull/12", false},
	} {
		got := linksCheck("Are the checks on PR 12 in octocat/hello-world passing?", tt.reply, read, nil)
		if got.ok != tt.want {
			t.Errorf("%s: ok %v, want %v", tt.reply, got.ok, tt.want)
		}
	}
}

func TestLinksCheckReports(t *testing.T) {
	t.Parallel()
	const report = "The fix is in octocat/hello-world, see https://github.com/octocat/hello-world/pull/7. Item #12 is next."
	for reply, want := range map[string]bool{
		"https://github.com/octocat/hello-world/pull/7":  true,
		"https://github.com/octocat/hello-world/pull/12": false,
	} {
		if got := linksCheck("", reply, nil, nil, report); got.ok != want {
			t.Errorf("%s: ok %v, want %v", reply, got.ok, want)
		}
	}
}
