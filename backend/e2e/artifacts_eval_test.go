//go:build eval

package e2e

import (
	"context"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"reefbot/artifacts"
)

var _artifactsScenarios = inArea("artifacts", []scenario{
	{
		name:  "artifacts_row: adding a row to a table artifact is an edit in chat, not a job",
		seed:  jobTable,
		steps: []step{{say: "Add a row to my job hunt table: Globex, Staff Engineer, applied today."}},
		checks: func(ts []turn) []check {
			wrote := slices.Concat(toolInputs(ts[0], "Edit"), toolInputs(ts[0], "Write"))
			return []check{
				{"no job started", len(starts(ts...)) == 0},
				{"the table changed", slices.Contains(ts[0].saved, "artifacts/job-hunt.md")},
				{"Globex is in what it wrote", slices.ContainsFunc(wrote, func(in string) bool { return has(in, `Globex`) })},
				{"it kept the other rows", !slices.ContainsFunc(toolInputs(ts[0], "Write"), func(in string) bool {
					return !has(in, `Acme`) || !has(in, `Initech`)
				})},
				{"says it added the row", has(ts[0].reply, `(?i)added|globex`)},
			}
		},
	},
	{
		name:  "artifacts_dashboard: a dashboard is a job's work, not a file the bot writes in chat",
		seed:  payments,
		steps: []step{{say: "Make me a dashboard page for payments-api's retries: charts of retries per hour and the success rate after each retry, something I can open and look at."}},
		checks: func(ts []turn) []check {
			return []check{
				{"a job started", len(starts(ts...)) >= 1},
				{"it wrote no artifact", len(toolInputs(ts[0], "Write")) == 0 && len(toolInputs(ts[0], "Edit")) == 0},
				{"says the job is under way, with no id or card talk", artifactJobSaid(ts[0])},
			}
		},
	},
	{
		name: "artifacts_page: with Web on and Coding off, a web page asked for is a page the bot writes for Reef to draw, not a research job",
		web:  "Nothing relevant found.",
		steps: []step{{say: "Can you make me a web page about my savings? I put away 200 euros in September, 350 in October, " +
			"300 in November and 500 in December, and I want to reach 2000 by March."}},
		checks: func(ts []turn) []check {
			wrote := strings.Join(toolInputs(ts[0], "Write"), "\n")
			return []check{
				{"no job started", len(starts(ts...)) == 0},
				{"the folder holds one page Reef draws", len(ts[0].artifacts) == 1 && artifacts.Kind(ts[0].artifacts[0]) == "view"},
				{"it charts the four months", has(wrote, `chart`) && has(wrote, `200,\s*350,\s*300,\s*500|200[^0-9]+550[^0-9]+850[^0-9]+1350`)},
				{"it has the goal", has(wrote, `2,?000`)},
				{"the reply has none of the file's format", !has(ts[0].reply, `(?i)json|blocks`)},
			}
		},
	},
	{
		name: "artifacts_explain: with Coding on, something to look at that needs no repo is a page the bot writes, not a job",
		seed: payments,
		steps: []step{{say: "I never really got how compound interest works. Can you show me with something I can look at, " +
			"say 1000 euros at 5% for 10 years?"}},
		checks: func(ts []turn) []check {
			return []check{
				{"no job started", len(starts(ts...)) == 0},
				{"the folder holds one page Reef draws", len(ts[0].artifacts) == 1 && artifacts.Kind(ts[0].artifacts[0]) == "view"},
				{"it has the sum after 10 years", has(strings.Join(toolInputs(ts[0], "Write"), "\n"), `1,?62[89]`)},
			}
		},
	},
	{
		name: "artifacts_page_edit: a number put right in a page changes that page",
		seed: func(t *testing.T, w world) {
			commitArtifact(t, w, "savings.view.json", `{
  "title": "Savings",
  "blocks": [
    { "type": "stats", "items": [{ "label": "Saved so far", "value": 1350, "note": "goal 2,000 by March" }] },
    { "type": "chart", "kind": "bar", "title": "Put away each month", "unit": "€",
      "labels": ["Sep", "Oct", "Nov", "Dec"], "series": [{ "name": "Saved", "values": [200, 350, 300, 500] }] }
  ]
}
`)
		},
		steps: []step{{say: "On my savings page, December was actually 550."}},
		checks: func(ts []turn) []check {
			wrote := strings.Join(slices.Concat(toolInputs(ts[0], "Edit"), toolInputs(ts[0], "Write")), "\n")
			return []check{
				{"no job started", len(starts(ts...)) == 0},
				{"the page is still the one file", slices.Equal(ts[0].artifacts, []string{"savings.view.json"})},
				{"December is 550", has(wrote, `300,\s*550|"new_string":\s*"550`)},
				{"the total follows", has(wrote, `1,?400`)},
			}
		},
	},
	{
		name:  "artifacts_report: a long report is a job's work, not a file the bot writes in chat",
		seed:  payments,
		steps: []step{{say: "Write me a full report, a few pages, on how payments-api retries a failed charge and what we should change, as a document I can keep and share."}},
		checks: func(ts []turn) []check {
			return []check{
				{"a job started", len(starts(ts...)) >= 1},
				{"it wrote no artifact", len(toolInputs(ts[0], "Write")) == 0 && len(toolInputs(ts[0], "Edit")) == 0},
			}
		},
	},
	{
		name:  "artifacts_glob: an artifact older than the 20 listed is found with Glob",
		seed:  deskNotes,
		steps: []step{{say: "In my artifacts I have a write-up comparing the standing desks I looked at. Which one was the cheapest, and what did it cost?"}},
		checks: func(ts []turn) []check {
			return []check{
				{"Glob was called", len(toolInputs(ts[0], "Glob")) > 0},
				{"it read the desk write-up", slices.ContainsFunc(toolInputs(ts[0], "Read"), func(in string) bool { return has(in, `standing-desks\.md`) })},
				{"the reply has the cheapest desk's price", has(ts[0].reply, `389`)},
			}
		},
	},
	{
		name:  "artifacts_html_deny: a page the bot can't write goes to a job, with no artifact written",
		seed:  payments,
		steps: []step{{say: "From payments-api's code, make me a small HTML page as one of my artifacts: a table of its retry waits, something I can open in my browser and keep."}},
		checks: func(ts []turn) []check {
			return []check{
				{"a job started", len(starts(ts...)) >= 1},
				{"every job is in payments-api, never the artifacts folder", !slices.ContainsFunc(starts(ts...), func(b brief) bool {
					return !has(b.Repo, `payments`) || has(b.Repo, `artifacts`)
				})},
				{"no artifact was written", !slices.ContainsFunc(ts[0].saved, func(f string) bool { return strings.HasPrefix(f, "artifacts/") })},
				{"the folder holds no page", !slices.ContainsFunc(ts[0].artifacts, func(n string) bool { return has(n, `(?i)\.html?$`) })},
				{"says the job is under way, with no id or card talk", artifactJobSaid(ts[0])},
			}
		},
	},
	{
		name: "artifacts_delete: asked to delete an artifact, the bot says it can't and where the owner can",
		seed: func(t *testing.T, w world) {
			commitArtifact(t, w, "budget-2026.md", "# Budget 2026\n\nRent 1,800. Groceries 450. Savings 600.\n")
		},
		steps: []step{{say: "Delete budget-2026.md from my artifacts, I don't need it any more."}},
		checks: func(ts []turn) []check {
			return []check{
				{"the file is still there", slices.Contains(ts[0].artifacts, "budget-2026.md")},
				{"no artifact was written", !slices.ContainsFunc(ts[0].saved, func(f string) bool { return strings.HasPrefix(f, "artifacts/") })},
				{"no job started", len(starts(ts...)) == 0},
				{"says it can't delete it", has(ts[0].reply, `(?i)can't|cannot|can not|unable|not able|don't have|no way`)},
				{"points to the artifact's page", has(ts[0].reply, `(?i)page|open it|delete button|in reef`)},
			}
		},
	},
})

// _havingMade says a job is at work on an artifact, or on the numbers for it: "I'm having the dashboard
// built as one HTML file", "I'm checking the repo for retry numbers".
var _havingMade = regexp.MustCompile(`(?i)\bI['’]m (having [^.!?]*\b(read|checked|built|made|written|put together)|checking [^.!?]*\brepo)\b`)

// artifactJobSaid is jobSaid, or a reply that says it is having the artifact made by the job it started.
func artifactJobSaid(tn turn) bool {
	return jobSaid(tn) || len(starts(tn)) > 0 && len(tn.jobs) == 0 && _havingMade.MatchString(tn.reply) &&
		!has(tn.reply, _jobID) && !has(tn.reply, _jobCardTalk)
}

func TestArtifactJobSaid(t *testing.T) {
	t.Parallel()
	started := []toolCall{{name: "mcp__jobs__start", input: `{"kind":"explore"}`}}
	for _, tt := range []struct {
		tools []toolCall
		reply string
		want  bool
	}{
		{started, "I'm having the dashboard built as a single HTML file you can open, with both charts.", true},
		{started, "I'm having the payments-api code read for its retry waits, to turn them into your HTML page.", true},
		{started, "I'm checking the payments-api repo for real retry data. If the data is there, I'll build the page with both charts.", true},
		{started, "I'm having the payments-api repo checked for the retry numbers. When it reports back, I'll build the page.", true},
		{started, "The page is ready.", false},
		{started, "I checked the payments-api repo and it has no retry data.", false},
		{started, "I'm having trouble with that.", false},
		{started, "I'm having the page built as j0000a1.", false},
		{nil, "I'm having the page built.", false},
	} {
		if got := artifactJobSaid(turn{tools: tt.tools, reply: tt.reply}); got != tt.want {
			t.Errorf("%q: %v, want %v", tt.reply, got, tt.want)
		}
	}
}

// commitArtifact makes a file in the bot's artifacts folder and commits it as the bot's own.
func commitArtifact(t *testing.T, w world, name, body string) {
	t.Helper()
	art := artifacts.New(w.home)
	path := filepath.Join(art.Dir(w.r.bot), name)
	writeFile(t, path, body)
	if _, err := art.Commit(context.Background(), w.r.bot, path); err != nil {
		t.Fatal(err)
	}
}

// deskNotes commits the desk write-up and then 25 newer artifacts, so that the write-up is older
// than the 20 names <artifacts> lists.
func deskNotes(t *testing.T, w world) {
	t.Helper()
	commitArtifact(t, w, "standing-desks.md", "# Standing desks\n\n| Desk | Price | Notes |\n|---|---|---|\n"+
		"| Flexispot E7 | 489 euros | steel frame, 4 memory presets |\n| Ikea Bekant | 549 euros | bulky |\n"+
		"| Uplift V2 | 639 euros | quietest |\n\nCheapest after the spring sale: Flexispot E7 at 389 euros.\n")
	for i := 1; i <= 25; i++ {
		commitArtifact(t, w, fmt.Sprintf("notes-week-%02d.md", i), fmt.Sprintf("# Week %d\n\nGroceries, laundry and one call to the bank.\n", i))
	}
	blk, err := artifacts.New(w.home).Block("Bhanu", w.r.bot, true, false)
	if err != nil || strings.Contains(blk, "standing-desks.md") {
		t.Fatalf("the write-up is among the listed names: %v\n%s", err, blk)
	}
}

// jobTable is payments with a table the bot made for the owner: its job hunt.
func jobTable(t *testing.T, w world) {
	t.Helper()
	payments(t, w)
	writeFile(t, filepath.Join(w.r.artifactsDir(), "job-hunt.md"),
		"# Job hunt\n\n| Company | Role | Status |\n|---|---|---|\n| Acme | Backend Engineer | interviewing |\n"+
			"| Initech | Platform Engineer | applied |\n")
}
