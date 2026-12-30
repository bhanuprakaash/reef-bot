package jobs

// tools.go is what the bot sees of jobs: the four tools and what they answer, and the block of its
// jobs in a new session's `<known>`.

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"reefbot/api"
	"reefbot/protocol"
	"reefbot/store"
)

// Server is the in-process server of the job tools, StartTool and FollowUpTool the tools the gate
// treats apart (after an outside read they make a card) and ReadTool the one that reads a job.
const (
	Server       = "jobs"
	StartTool    = "mcp__jobs__start"
	FollowUpTool = "mcp__jobs__follow_up"
	ReadTool     = "mcp__jobs__jobs"
)

const (
	// _listed is how many jobs a page of the list holds: a line is at most about 130 characters, so
	// a page stays under _pageChars.
	_listed = 100
	// _paged is how many jobs a page of the side panel's list holds.
	_paged     = 50
	_pageChars = 16_000
	_more      = "More follows: call this tool again with `cursor` set to next_cursor to read the " +
		"rest.\n"
)

var _digits = regexp.MustCompile(`^\d+$`)

const _exploreStart = "This bot can start explore jobs only. It can't start code jobs or push fixes, so " +
	"never offer one, not even for a small fix: if the owner wants code changed, say this bot can't " +
	"and that they can set its Coding to \"Code and explore\" in its Profile. An explore job (kind " +
	"explore) answers a question about a repo's code: it reads the repo as it is and changes " +
	"nothing, and its report wakes you to answer the owner from it. Start one when the owner asks " +
	"a question about code; not for a status check or an idea they are only thinking aloud about. " +
	"A further question on a repo a job of yours already read goes to that job with follow_up, not " +
	"a new start. It works only in a run that holds a message from the owner; in any other run, " +
	"propose the job in your message and the owner's yes starts it next run. It never shows a " +
	"card: it returns the job id at once, and the job runs on in the background, for minutes or " +
	"longer. The job sees the brief and the repo, nothing else, and never a secret. goal is one " +
	"paragraph a stranger could act on: the question and where to look. kind is explore. repo is " +
	"the folder's name of a repo you have used, or its full path the first time; use the repo the " +
	"owner named, and if more than one repo could fit, ask the owner."

const _researchPart = " A research job (kind research) answers a question from the web: it searches and " +
	"reads pages, and its report, with its sources, wakes you to answer the owner from it. It needs no " +
	"repo and holds none of your memory, so put everything it needs in goal. Start one for a question a " +
	"quick search of your own won't settle (options to compare, several pages to read), not for a quick " +
	"fact, which you search yourself. done_when (what the answer must cover) and limits are optional; " +
	"limits default to 15 minutes and $1. After you have read Slack, email or the web in this run, a " +
	"research job's start shows the owner a card too. A further question on a topic a research job " +
	"already answered goes to that job with follow_up, which after such a read shows the owner a card too."

// _researchProps are the brief fields a research job takes besides goal.
const _researchProps = `"done_when":{"description":"what the answer must cover","type":"array",` +
	`"items":{"type":"string"}},` +
	`"limits":{"description":"stop the job after this many minutes or dollars; default 15 minutes and $1",` +
	`"type":"object","properties":{"minutes":{"type":"number"},"usd":{"type":"number"}}}`

// researchStartTool is start for a bot with Web on and Coding off: research jobs only.
func researchStartTool() protocol.Tool {
	return protocol.Tool{
		Name: "start",
		Description: "Hand a question to a research agent that searches and reads the web and reports back. " +
			"It changes nothing. Start one when the owner asks something a quick search of your own won't " +
			"settle (options to compare, several pages to read); not for a quick fact, which you search " +
			"yourself, or an idea they are only thinking aloud about. Its report, with its sources, wakes " +
			"you to answer the owner from it. It holds none of your memory, so put everything it needs in " +
			"goal, written so a stranger could answer it. A further question on a topic a research job " +
			"already answered goes to that job with follow_up, not a new start. It works only in a run " +
			"that holds a message from the owner; in any other run, propose the job in your message and " +
			"the owner's yes starts it next run. After you have read Slack, email or the web in this run, " +
			"its start shows the owner a card: the job starts only if they " +
			"approve it after your turn, and they see the card, so don't describe it. Don't retry, and " +
			"don't say it started. Otherwise it returns the job id at once; the job runs on in the " +
			"background, for minutes. done_when is what the answer must cover; limits only when the " +
			"owner said so (default 15 minutes and $1). kind is research.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"goal":{"type":"string",` +
			`"description":"the question to answer, written so it needs no other context"},` +
			`"kind":{"type":"string","enum":["research"],"description":"research to answer a question ` +
			`from the web"},` + _researchProps + `},` +
			`"required":["goal","kind"],"$schema":"http://json-schema.org/draft-07/schema#"}`),
	}
}

// _codeResearchSchema and _exploreResearchSchema are start's schema for a bot with Web on whose
// Coding is code or explore: it also takes research jobs, which need no repo, so repo isn't required.
const _codeResearchSchema = `{"type":"object","properties":{"goal":{"type":"string",` +
	`"description":"what the job must achieve, written so it needs no other context"},` +
	`"repo":{"type":"string","description":"the folder's name of a repo you have used, or its ` +
	`full path the first time; the owner's repo, never a guess; none for research"},` +
	`"kind":{"type":"string","enum":["code","explore","research"],"description":"code to change the repo, ` +
	`explore to answer a question about it, research to answer one from the web"},` +
	`"ref":{"description":"branch, tag or commit to start from; default the repo's current HEAD",` +
	`"type":"string"},` +
	`"paths_forbidden":{"description":"paths the job must not change","type":"array",` +
	`"items":{"type":"string"}},` +
	`"done_when":{"description":"acceptance lines: what must be true when it is done",` +
	`"type":"array","items":{"type":"string"}},` +
	`"check":{"description":"commands the owner named to prove it; leave out when they named none",` +
	`"type":"array",` +
	`"items":{"type":"string"}},` +
	`"limits":{"description":"stop the job after this many minutes or dollars","type":"object",` +
	`"properties":{"minutes":{"type":"number"},"usd":{"type":"number"}}}},` +
	`"required":["goal","kind"],"$schema":"http://json-schema.org/draft-07/schema#"}`

const _exploreResearchSchema = `{"type":"object","properties":{"goal":{"type":"string",` +
	`"description":"what the job must answer, written so it needs no other context"},` +
	`"repo":{"type":"string","description":"the folder's name of a repo you have used, or its ` +
	`full path the first time; the owner's repo, never a guess; none for research"},` +
	`"kind":{"type":"string","enum":["explore","research"],"description":"explore to answer a question ` +
	`about the repo, research to answer one from the web"},` +
	`"ref":{"description":"branch, tag or commit to start from; default the repo's current HEAD",` +
	`"type":"string"},` + _researchProps + `},` +
	`"required":["goal","kind"],"$schema":"http://json-schema.org/draft-07/schema#"}`

// withResearch is start, the code or explore one, for a bot with Web on: schema is the one that also
// takes research jobs.
func withResearch(start protocol.Tool, schema string) protocol.Tool {
	start.Description += _researchPart
	start.InputSchema = json.RawMessage(schema)
	return start
}

// researchJobsTool is jobs for a bot with Web on and Coding off: it has no diff, verifier or push.
func researchJobsTool() protocol.Tool {
	return protocol.Tool{
		Name: "jobs",
		Description: "With no id: one line per job, newest first. With an id: its state, times, cost, last " +
			"activity and report. `part: \"log\"` is its tool calls. All of it comes in pages.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"},` +
			`"part":{"type":"string","enum":["log"]},` +
			`"cursor":{"description":"next_cursor from the previous page, to read the rest",` +
			`"type":"string"}},"$schema":"http://json-schema.org/draft-07/schema#"}`),
	}
}

// Servers is the job tools, for a bot whose Coding isn't off or whose Web is on. The schemas
// stay literal JSON so their key order reaches the model unchanged; the descriptions are fixed text,
// start's by mode and by Web, which adds research jobs.
func Servers(access Access) []protocol.Server {
	servers := []protocol.Server{{Name: Server, Tools: []protocol.Tool{{
		Name: "start",
		Description: "Hand a coding task to a coding agent that works in its own git branch and never " +
			"pushes: Reef pushes the branch and opens a draft pull request once its work has been " +
			"verified. You write the brief and never code yourself. Start one when the owner asks for a " +
			"change to code, with the facts the job needs from Slack or the chat; not for a status check " +
			"or an idea they are only thinking aloud about. A question about a repo's code is an " +
			"explore job (kind explore): it reads the repo as it is and changes nothing, and its report " +
			"wakes you to answer the owner from it. A further question or change on a repo a job of yours " +
			"already worked on, even from a new angle, goes to that job with follow_up, not a new start, " +
			"unless its worktree is gone. It works only in " +
			"a run that holds a message from the owner; in any other run, propose the job in your " +
			"message and the owner's yes starts it next run. After you have read outside content in this " +
			"run, a code job's start shows the owner a card: the job " +
			"starts only if they approve it after your turn, and they see the card, so don't describe it. " +
			"Don't retry, and don't say it started. An explore job's start never shows a card. " +
			"Otherwise it returns " +
			"the job id at once; the job runs on in the background, for minutes or longer. The job sees " +
			"the brief and the repo, nothing else, and never a secret. Brief: goal is one paragraph a " +
			"stranger could act on; done_when is two to four lines a reviewer can check, one fact each; " +
			"check is only for commands the owner named, each one shell command the verifier runs word " +
			"for word, never a sentence and never chained with &&; when they named none, leave it out: " +
			"the verifier finds the repo's own tests and runs them; paths_forbidden, ref and limits only " +
			"when the owner said so. kind is code to change the " +
			"repo and explore to answer a question about it. repo is the folder's name of a repo you " +
			"have used, or its full path the first time; use the repo the owner named, and if more " +
			"than one repo could fit, ask the owner.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"goal":{"type":"string",` +
			`"description":"what the job must achieve, written so it needs no other context"},` +
			`"repo":{"type":"string","description":"the folder's name of a repo you have used, or its ` +
			`full path the first time; the owner's repo, never a guess"},` +
			`"kind":{"type":"string","enum":["code","explore"],"description":"code to change the repo, ` +
			`explore to answer a question about it"},` +
			`"ref":{"description":"branch, tag or commit to start from; default the repo's current HEAD",` +
			`"type":"string"},` +
			`"paths_forbidden":{"description":"paths the job must not change","type":"array",` +
			`"items":{"type":"string"}},` +
			`"done_when":{"description":"acceptance lines: what must be true when it is done",` +
			`"type":"array","items":{"type":"string"}},` +
			`"check":{"description":"commands the owner named to prove it; leave out when they named none",` +
			`"type":"array",` +
			`"items":{"type":"string"}},` +
			`"limits":{"description":"stop the job after this many minutes or dollars","type":"object",` +
			`"properties":{"minutes":{"type":"number"},"usd":{"type":"number"}}}},` +
			`"required":["goal","repo","kind"],"$schema":"http://json-schema.org/draft-07/schema#"}`),
	}, {
		Name: "jobs",
		Description: "With no id: the repos start can take by name, then one line per job, newest first. With an id: its state, repo, times, cost, " +
			"last activity, report, the verifier's verdict and checks, and the outcome of its push (Reef " +
			"pushes a verified job and opens the draft pull request itself). `part: \"diff\"` is what " +
			"it committed, `part: \"log\"` its tool calls. All of it comes in pages.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"},` +
			`"part":{"type":"string","enum":["diff","log"]},` +
			`"cursor":{"description":"next_cursor from the previous page, to read the rest",` +
			`"type":"string"}},"$schema":"http://json-schema.org/draft-07/schema#"}`),
	}, {
		Name: "follow_up",
		Description: "Send the owner's words to a job that isn't running (e.g. the answer to the " +
			"question it ended on): its session continues with them. More work on the same repo and " +
			"topic as a job you have goes here, not in a new start; answer from the job's report when " +
			"that is enough. Same rule as start: only in a run with a message from the owner.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"},` +
			`"text":{"type":"string"}},"required":["id","text"],` +
			`"$schema":"http://json-schema.org/draft-07/schema#"}`),
	}, {
		Name:        "stop",
		Description: "Stop a running or queued job when the owner asks. It does not wake you.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"}},` +
			`"required":["id"],"$schema":"http://json-schema.org/draft-07/schema#"}`),
	}}}}
	for i, tool := range servers[0].Tools {
		switch {
		case tool.Name == "start" && access.Coding == api.CodingOff:
			tool = researchStartTool()
		case tool.Name == "start" && access.Coding == api.CodingExplore && access.Web:
			tool = withResearch(exploreStartTool(), _exploreResearchSchema)
		case tool.Name == "start" && access.Coding == api.CodingExplore:
			tool = exploreStartTool()
		case tool.Name == "start" && access.Web:
			tool = withResearch(tool, _codeResearchSchema)
		case tool.Name == "jobs" && access.Coding == api.CodingOff:
			tool = researchJobsTool()
		}
		servers[0].Tools[i] = tool
	}
	return servers
}

// exploreStartTool is start for a bot whose Coding is explore: its schema offers only what an
// explore job takes.
func exploreStartTool() protocol.Tool {
	return protocol.Tool{
		Name:        "start",
		Description: _exploreStart,
		InputSchema: json.RawMessage(`{"type":"object","properties":{"goal":{"type":"string",` +
			`"description":"what the job must answer, written so it needs no other context"},` +
			`"repo":{"type":"string","description":"the folder's name of a repo you have used, or its ` +
			`full path the first time; the owner's repo, never a guess"},` +
			`"kind":{"type":"string","enum":["explore"],"description":"explore to answer a question ` +
			`about the repo"},` +
			`"ref":{"description":"branch, tag or commit to start from; default the repo's current HEAD",` +
			`"type":"string"}},` +
			`"required":["goal","repo","kind"],"$schema":"http://json-schema.org/draft-07/schema#"}`),
	}
}

// Call runs one call of the job tools for the bot, which may do what access says and whose run holds
// the owner's messages owner.
func (r *Runner) Call(ctx context.Context, bot int64, access Access, owner []int64,
	p protocol.CallToolParams, lands *Landings) protocol.CallToolResult {
	switch p.Tool {
	case "start":
		b, err := ParseBrief(p.Input)
		if err != nil {
			return fail("bad input: " + err.Error())
		}
		return r.Start(ctx, bot, access, owner, b, lands)
	case "jobs":
		var a struct {
			ID     string  `json:"id"`
			Part   string  `json:"part"`
			Cursor *string `json:"cursor"`
		}
		if err := json.Unmarshal(p.Input, &a); err != nil {
			return fail("bad input: " + err.Error())
		}
		if a.ID == "" {
			return r.list(ctx, bot, access, a.Cursor)
		}
		return r.show(ctx, bot, a.ID, a.Part, a.Cursor)
	case "follow_up":
		var a struct {
			ID   string `json:"id"`
			Text string `json:"text"`
		}
		if err := json.Unmarshal(p.Input, &a); err != nil {
			return fail("bad input: " + err.Error())
		}
		return r.FollowUp(context.WithoutCancel(ctx), bot, access, owner, a.ID, a.Text)
	case "stop":
		var a struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(p.Input, &a); err != nil {
			return fail("bad input: " + err.Error())
		}
		j, was, err := r.Stop(context.WithoutCancel(ctx), bot, a.ID, "the bot stopped it")
		switch {
		case errors.Is(err, ErrNoJob):
			return fail("no job " + a.ID)
		case err != nil:
			return r.failed("stop", err)
		case was == "":
			return text(fmt.Sprintf("Job %s is %s; nothing to stop.", a.ID, j.State))
		}
		return text(fmt.Sprintf("Job %s is stopped.", a.ID))
	}
	return fail("no tool " + p.Server + "." + p.Tool)
}

// list is the bot's jobs, newest first, _listed at a time; cursor is the id that ended the page before.
// The first page starts with the repos a start can name, unless the bot's Coding is off: start's
// description can't list them, and a bot that doesn't know them asks the owner for a path Reef has.
func (r *Runner) list(ctx context.Context, bot int64, access Access, cursor *string) protocol.CallToolResult {
	before := ""
	if cursor != nil {
		before = *cursor
	}
	var known string
	if before == "" && access.Coding != api.CodingOff {
		repos, err := r.st.Repos(ctx)
		if err != nil {
			return r.failed("read the repos", err)
		}
		if len(repos) > 0 {
			known = "Known repos, for start's repo: " + repoNames(repos) + ".\n"
		}
	}
	js, err := r.st.JobsBefore(ctx, bot, before, _listed+1)
	switch {
	case err != nil:
		return r.failed("read the jobs", err)
	case len(js) == 0 && before != "":
		return fail(fmt.Sprintf(`bad cursor "%s": use the next_cursor of the last page`, before))
	case len(js) == 0:
		return text(known + "no jobs")
	}
	more := len(js) > _listed
	js = js[:min(len(js), _listed)]
	lines := make([]string, len(js))
	for i, j := range js {
		lines[i] = fmt.Sprintf("- %s %s: %s (%s ago)", j.ID, j.State, short(Goal(j), 80), age(time.Since(j.Created)))
	}
	if more {
		lines = append(lines, _more+fmt.Sprintf(`paging: {"has_more":true,"next_cursor":"%s"}`, js[len(js)-1].ID))
	}
	return text(known + strings.Join(lines, "\n"))
}

func (r *Runner) show(ctx context.Context, bot int64, id, part string, cursor *string) protocol.CallToolResult {
	j, ok, err := r.settled(ctx, bot, id)
	switch {
	case err != nil:
		return r.failed("read the job", err)
	case !ok:
		return fail("no job " + id)
	}
	switch part {
	case "log":
		body, err := os.ReadFile(filepath.Join(r.home, "jobs", id+".log"))
		if err != nil {
			return text("the job has no log yet")
		}
		return paged(string(body), cursor)
	case "diff":
		if j.Kind != KindCode {
			return text("explore and research jobs commit nothing, so they have no diff")
		}
		if j.State == store.JobQueued && !r.holdsWorktree(id) {
			return text("the job hasn't started, so nothing is committed")
		}
		out, err := git(ctx, j.Repo, "diff", j.Base+"...refs/heads/"+j.Branch)
		if err != nil {
			// The branch comes into the repo as a session ends.
			if j.State == store.JobQueued || j.State == store.JobRunning {
				return text("no commits yet: they show here once the session ends")
			}
			return fail("can't read the diff: " + err.Error())
		}
		if out == "" {
			out = "no committed changes yet"
		}
		return paged(out, cursor)
	}
	return paged(describe(j), cursor)
}

// Goal is the goal of the job's brief.
func Goal(j store.Job) string {
	var b Brief
	_ = json.Unmarshal([]byte(j.Brief), &b)
	return b.Goal
}

// describe is what jobs shows for one job.
func describe(j store.Job) string {
	ago := func(t time.Time) string { return age(time.Since(t)) + " ago" }
	head := "goal: " + Goal(j)
	where := fmt.Sprintf("branch %s in %s, from %s", j.Branch, j.Repo, j.Base[:min(12, len(j.Base))])
	switch j.Kind {
	case KindExplore:
		where = fmt.Sprintf("explore, reads %s as it is (HEAD %s)", j.Repo, j.Base[:min(12, len(j.Base))])
	case KindResearch:
		head, where = "research: "+Goal(j), ""
	}
	lines := []string{fmt.Sprintf("%s: %s (run %d)", j.ID, j.State, j.RunNo), head}
	if where != "" {
		lines = append(lines, where)
	}
	lines = append(lines,
		fmt.Sprintf("created %s; last event %s; cost $%.4f", ago(j.Created), ago(j.LastEvent), j.USD),
		"last activity: "+cmp.Or(j.LastActivity, "none yet"))
	if j.Error != "" {
		lines = append(lines, "error: "+j.Error)
	}
	if j.Report != "" {
		lines = append(lines, "report:\n"+j.Report)
	} else {
		lines = append(lines, "report: none yet")
	}
	if j.Verdict != "" {
		lines = append(lines, "verdict: "+j.Verdict)
	}
	checks := readChecks(j.Checks)
	if len(checks) > 0 {
		lines = append(lines, "checks:")
	}
	for _, c := range checks {
		lines = append(lines, "- "+c.Command+": "+c.result())
	}
	if j.Verifier != "" {
		lines = append(lines, "verifier:\n"+j.Verifier)
	}
	if j.Push != "" {
		lines = append(lines, "push: "+j.Push)
	}
	lines = append(lines, "Report to the owner only what this shows; don't claim more than the report and state say.")
	if m := _saved.FindStringSubmatch(j.Report); j.Kind == KindResearch && m != nil {
		lines = append(lines, "The report is saved as "+m[1]+". Give the owner a short answer, not the whole report, "+
			"and point to it by name: the notice in chat opens it.")
	}
	return strings.Join(lines, "\n")
}

// _saved finds the line of a research report that names the artifact it was saved as.
var _saved = regexp.MustCompile(`(?m)^Artifacts added or updated: (.+)\.$`)

// Block is the `<jobs>` block of a session's first message, with its leading newline: the bot's
// jobs that still hold their folder, so it can follow them up. "" when there are none.
func (r *Runner) Block(ctx context.Context, bot int64) (string, error) {
	js, err := r.st.BotJobs(ctx, bot)
	if err != nil {
		return "", err
	}
	var lines []string
	for _, j := range js {
		if j.Kind == KindCode && r.holdsWorktree(j.ID) {
			lines = append(lines, fmt.Sprintf("- %s %s %s %s: %s", j.ID, j.Kind, filepath.Base(j.Repo), j.State,
				short(Goal(j), 80)))
		}
	}
	if len(lines) == 0 {
		return "", nil
	}
	return "\n<jobs>\nCoding jobs that still hold a worktree (read one with jobs, continue it with " +
		"follow_up):\n" + strings.Join(lines, "\n") + "\n</jobs>", nil
}

// repoName is the folder's name of the job's repo, "" for a research job.
func repoName(j store.Job) string {
	if j.Repo == "" {
		return ""
	}
	return filepath.Base(j.Repo)
}

// paged is body as the result of a read: one page, cut on a line end (a line longer than a page is
// cut at the page size), with a paging line after it. A body that fits one page is returned as it
// is. The cursor is a character offset as a string.
func paged(body string, cursor *string) protocol.CallToolResult {
	chars := []rune(body)
	start := 0
	if cursor != nil {
		n, err := strconv.Atoi(*cursor)
		if err != nil || !_digits.MatchString(*cursor) || n > len(chars) || (n > 0 && n == len(chars)) {
			return fail(fmt.Sprintf(`bad cursor "%s": use the next_cursor of the last page`, *cursor))
		}
		start = n
	}
	end := min(len(chars), start+_pageChars)
	if end < len(chars) {
		for i := end - 1; i >= start; i-- {
			if chars[i] == '\n' {
				end = i + 1
				break
			}
		}
	}
	page := string(chars[start:end])
	if page == body {
		return text(body)
	}
	var b strings.Builder
	b.WriteString(page)
	if !strings.HasSuffix(page, "\n") {
		b.WriteString("\n")
	}
	if end < len(chars) {
		b.WriteString(_more)
		fmt.Fprintf(&b, `paging: {"has_more":true,"next_cursor":"%d","total_chars":%d}`, end, len(chars))
	} else {
		fmt.Fprintf(&b, `paging: {"has_more":false,"total_chars":%d}`, len(chars))
	}
	return text(b.String())
}

func text(s string) protocol.CallToolResult {
	return protocol.CallToolResult{Content: []protocol.TextContent{{Type: "text", Text: s}}}
}

func fail(s string) protocol.CallToolResult {
	r := text(s)
	r.IsError = true
	return r
}
