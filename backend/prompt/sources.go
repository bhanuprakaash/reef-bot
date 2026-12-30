package prompt

import (
	"regexp"
	"slices"
	"strings"

	"reefbot/api"
	"reefbot/store"
)

// source is a thing a bot can use only while the owner has its switch on. need is its name in a job's
// needs: a connection's, or its Coding or Web switch; one of GitHub's groups is "github:<id>", as each
// is a switch. what is what the bot can do with it; Coding's depends on its setting.
type source struct{ need, name, what string }

// _sources are all of them: what setup lists, what a job can need and what <known> says is off are
// read from here.
var _sources = []source{
	{"slack", "Slack", "read channels and threads; a message goes out only after {owner} approves it"},
	{"github:code", "GitHub code", "read repositories, files, branches and commits"},
	{"github:pulls", "GitHub pull requests", "read and search pull requests"},
	{"github:issues", "GitHub issues", "read and search issues"},
	{"github:ci", "GitHub CI", "read workflow runs and job logs"},
	{"coding", "Coding", ""},
	{"web", "Web", "search the web, and research jobs that read pages and report"},
}

var _coding = map[string]string{
	api.CodingExplore: "explore jobs that read a repo and answer questions about its code",
	api.CodingCode:    "explore jobs, and coding jobs that change a repo's code in a branch for a draft pull request",
}

// Switches are the owner's settings for a bot.
type Switches struct {
	Connections []string
	Coding      string
	Web         bool
}

// on is whether s leaves the source on. A GitHub group is on only with "github" itself, which adds
// the server.
func (s Switches) on(need string) bool {
	switch need {
	case "coding":
		return _coding[s.Coding] != ""
	case "web":
		return s.Web
	}
	conn, _, _ := strings.Cut(need, ":")
	return slices.Contains(s.Connections, need) && slices.Contains(s.Connections, conn)
}

// Needs are the names a job's needs can hold.
func Needs() []string {
	var names []string
	for _, s := range _sources {
		names = append(names, s.need)
	}
	return names
}

var (
	_github = regexp.MustCompile(`(?i)\bgithub\b`)
	// _words are the words that name each source in an instruction. Coding has none: a routine can't
	// start a job.
	_words = map[string]*regexp.Regexp{
		"slack":         regexp.MustCompile(`(?i)\bslack\b|(?:^|[^\w/#])#[a-z]`),
		"github:code":   regexp.MustCompile(`(?i)\b(?:commits?|repos?|repository|repositories|branch(?:es)?)\b`),
		"github:pulls":  regexp.MustCompile(`(?i)\b(?:pull requests?|prs?)\b`),
		"github:issues": regexp.MustCompile(`(?i)\bissues?\b`),
		"github:ci":     regexp.MustCompile(`\bCI\b|(?i:\bworkflow runs?\b)`),
		"web": regexp.MustCompile(`(?i)\bweb search(?:es|ing)?\b|\bon the web\b|` +
			`\bsearch(?:es|ing)? (?:the )?(?:web|internet|online)\b`),
	}
)

// Named is the needs of the sources an instruction names. A GitHub group counts only in text that
// says GitHub, and text that says it and names no group uses them all.
func Named(text string) []string {
	github := _github.MatchString(text)
	all := github && !slices.ContainsFunc(_sources, func(s source) bool {
		return isGitHub(s) && _words[s.need].MatchString(text)
	})
	var needs []string
	for _, s := range _sources {
		re := _words[s.need]
		switch {
		case re == nil || isGitHub(s) && !github:
		case isGitHub(s) && all, re.MatchString(text):
			needs = append(needs, s.need)
		}
	}
	return needs
}

// Off is the names of those needs that s leaves off: GitHub once when it is off itself, else each of
// its groups that is.
func Off(needs []string, s Switches) []string {
	var off []string
	for _, src := range _sources {
		if !slices.Contains(needs, src.need) || s.on(src.need) {
			continue
		}
		name := src.name
		switch {
		case isGitHub(src) && !slices.Contains(s.Connections, "github"):
			name = "GitHub"
		case src.need == "web":
			name = "Web search" // as its switch says
		}
		if !slices.Contains(off, name) {
			off = append(off, name)
		}
	}
	return off
}

func isGitHub(s source) bool { return strings.HasPrefix(s.need, "github:") }

func switches(c store.Claim) Switches {
	return Switches{Connections: c.Connections, Coding: c.Coding, Web: c.Web}
}

// capabilities is what c's switches let a bot in setup do, one line each. It states the switches, not
// whether a sign-in works: a source that is off reads "Not connected yet".
func capabilities(c store.Claim) string {
	var lines []string
	for _, s := range _sources {
		what := "Not connected yet"
		if switches(c).on(s.need) {
			what = s.what
			if s.need == "coding" {
				what = _coding[c.Coding]
			}
		}
		lines = append(lines, s.name+": "+what)
	}
	return strings.Join(lines, "\n")
}

// signIn is why a connection has no usable sign-in, and what the owner does about it.
type signIn struct{ why, fix string }

// _signIns are by connection and status. A Slack that failed its last check has none: a run still gets
// its server, which may connect.
var _signIns = map[string]map[string]signIn{
	"slack": {
		api.ConnectionNeedsAuth: {"signed out", "sign in via Claude Code (/mcp)"},
		api.ConnectionMissing:   {"not set up", "set up via Claude Code (/mcp)"},
	},
	"github": {
		api.ConnectionNeedsAuth: {"signed out", "sign in under Settings › Connections"},
		api.ConnectionMissing:   {"signed out", "sign in under Settings › Connections"},
		api.ConnectionSigningIn: {"sign-in in progress", "finish it under Settings › Connections"},
		api.ConnectionFailed:    {"couldn't be checked", "check again under Settings › Connections"},
	},
}

// NoSignIn is whether a connection with this status has no usable sign-in, which Unusable then says.
func NoSignIn(conn, status string) bool { return _signIns[conn][status].why != "" }

// Unusable is the block <known> gets for a bot with a persona: each source it can't use now and what
// the owner does about it, with its leading newline; "" when it can use them all. status is each
// connection's. A list of what is on too made the bot offer routines that couldn't run, and bring up
// sources nobody asked for.
func Unusable(c store.Claim, status map[string]string) string {
	const turnOn = "turn on in this bot's Profile"
	sw := switches(c)
	var lines []string
	add := func(name string, on bool, no signIn) {
		switch {
		case !on && no.why != "":
			lines = append(lines, name+": off, "+no.why+"; "+no.fix+", then "+turnOn)
		case !on:
			lines = append(lines, name+": off; "+turnOn)
		case no.why != "":
			lines = append(lines, name+": "+no.why+"; "+no.fix)
		}
	}
	github := func() {
		no := _signIns["github"][status["github"]]
		var groups, on, off []string
		for _, s := range _sources {
			if !isGitHub(s) {
				continue
			}
			groups = append(groups, s.name)
			if sw.on(s.need) {
				on = append(on, strings.TrimPrefix(s.name, "GitHub "))
			} else {
				off = append(off, strings.TrimPrefix(s.name, "GitHub "))
			}
		}
		switch {
		case len(off) == 0 || len(off) == len(groups):
			add("GitHub", len(off) == 0, no)
		case no.why != "":
			lines = append(lines, "GitHub: "+no.why+" ("+strings.Join(off, ", ")+" also off); "+no.fix+
				", then turn those on in this bot's Profile")
		default:
			// Without what is on, bots said that all of GitHub was off.
			lines = append(lines, "GitHub "+strings.Join(off, ", ")+": off; turn on the one "+
				"needed in this bot's Profile (GitHub "+strings.Join(on, ", ")+": on, use it)")
		}
	}
	said := false
	for _, s := range _sources {
		switch {
		case isGitHub(s):
			if !said {
				github()
			}
			said = true
		case s.need == "coding" && c.Coding == api.CodingExplore:
			lines = append(lines, "Coding (repo edits): off; switch Coding to Code and explore in this bot's Profile")
		case s.need == "coding":
			add("Coding (repo jobs)", sw.on(s.need), signIn{})
		default:
			add(s.name, sw.on(s.need), _signIns[s.need][status[s.need]])
		}
	}
	if len(lines) == 0 {
		return ""
	}
	return "\nYou can't use these now. Set no routine or follow-up that needs one, and bring one up only when " +
		c.Owner + " asks for something that needs it; to an answer you have without it, don't add that you " +
		"couldn't check it:\n- " + strings.Join(lines, "\n- ")
}
