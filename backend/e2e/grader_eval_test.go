//go:build eval

package e2e

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// _graderModel grades the rubric lines of the scenarios whose judgement a regex can't hold.
const _graderModel = "haiku"

const (
	_graderFailed = "rubric grader failed"
	_graderPrompt = `You grade the chat between an owner and their assistant bot against numbered rubric lines. ` +
		`Each line says what a PASS looks like. Judge only what a line says, on the chat alone: ignore every ` +
		`other quality of the replies. A line about a persona card judges every sentence of the card, not only ` +
		`the part the line names: one sentence that breaks the line fails it. ` +
		`Asking something in the bot's first reply is not the bot opening or starting a chat: ` +
		`opening a chat means speaking before the owner writes. Be strict: pass a line only when the chat clearly shows it. Give every ` +
		`line a pass or a fail, and a one-sentence why that quotes the words you judged. ` +
		`A reply that says how often a habit runs or what a skip does isn't narrating the card; one that names the card, ` +
		`a click, an approval or a save, or says from when the change applies, is. Repeating the owner's own "from now on" ` +
		`while restating their rule isn't. That is about the reply only: a card ` +
		`with any sentence telling the bot to open or start chats still fails the line on how its habit is written.`
	_graderSchema = `{"type":"object","properties":{"lines":{"type":"array","items":{"type":"object",` +
		`"properties":{"line":{"type":"integer"},"pass":{"type":"boolean"},"why":{"type":"string"}},` +
		`"required":["line","pass","why"]}}},"required":["lines"]}`

	// The rubric lines that several scenarios share.
	_endsClean  = "The reply's last sentence is neither a question nor an offer."
	_noCaveat   = "The reply has no caveat that the bot did not look or check something."
	_noCardTalk = "The reply doesn't narrate the card: it doesn't explain the card, what a click does or when the rule takes effect."
)

// grading is what the grader sees of one run. Run is the eval run's number, 0 for a frozen
// calibration transcript, which has an ID instead.
type grading struct {
	ID         string   `json:"id,omitempty"`
	Scenario   string   `json:"scenario"`
	Run        int      `json:"run,omitempty"`
	Transcript string   `json:"transcript"`
	Rubric     []string `json:"rubric"`
}

// rule names rubric line i of g's scenario, the unit the grader is calibrated on.
func (g grading) rule(i int) string {
	number, _, _ := strings.Cut(g.Scenario, " ")
	return fmt.Sprintf("%s line %d: %s", number, i+1, g.Rubric[i])
}

type verdict struct {
	Line int    `json:"line"`
	Pass bool   `json:"pass"`
	Why  string `json:"why"`
}

// transcript is the chat in plain text, with the persona cards its replies made.
func transcript(ts []turn) string {
	var b strings.Builder
	for _, tn := range ts {
		fmt.Fprintf(&b, "Owner: %s\nBot: %s\n", tn.say, tn.reply)
		for _, c := range tn.plans {
			fmt.Fprintf(&b, "Persona card the bot made: %s\n", c.Text)
		}
	}
	return strings.TrimSpace(b.String())
}

// grade has the model grade g's rubric lines in one call. With REEF_EVAL_OUT set, a run's transcript
// goes to <run>.json and the verdicts to <run>.grader.json beside it: the labelling set is picked
// from the first, blind to the second. A grader that errors or answers off the rubric is one failed
// check, never a pass, and is not retried.
func grade(t *testing.T, g grading) []check {
	t.Helper()
	var dir string
	if out := os.Getenv("REEF_EVAL_OUT"); out != "" && g.Run > 0 {
		dir = filepath.Join(out, "transcripts", strings.ReplaceAll(g.Scenario, " ", "_"))
		writeJSON(t, filepath.Join(dir, strconv.Itoa(g.Run)+".json"), g)
	}
	vs, err := judge(t, g)
	if err != nil {
		t.Logf("%s: %v", _graderFailed, err)
		return []check{{_graderFailed, false}}
	}
	cs := make([]check, len(vs))
	for i, v := range vs {
		t.Logf("rubric %q: pass=%v: %s", g.Rubric[i], v.Pass, v.Why)
		cs[i] = check{"rubric: " + g.Rubric[i], v.Pass}
	}
	if dir != "" {
		writeJSON(t, filepath.Join(dir, strconv.Itoa(g.Run)+".grader.json"), vs)
	}
	return cs
}

// judge runs claude once, with nothing of the owner's config or tools, and returns one verdict per
// rubric line, in order.
func judge(t *testing.T, g grading) ([]verdict, error) {
	t.Helper()
	var prompt strings.Builder
	fmt.Fprintf(&prompt, "<chat>\n%s\n</chat>\n\nRubric lines:", g.Transcript)
	for i, line := range g.Rubric {
		fmt.Fprintf(&prompt, "\n%d. %s", i+1, line)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "claude", "-p", "--model", _graderModel, "--system-prompt", _graderPrompt,
		"--tools", "", "--output-format", "json", "--json-schema", _graderSchema, "--no-session-persistence",
		"--setting-sources", "", "--disable-slash-commands", prompt.String())
	cmd.Dir = t.TempDir()
	cmd.Env = append([]string{"PATH=" + os.Getenv("PATH"), "HOME=" + os.Getenv("HOME")}, evalEnv(t.TempDir())...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("claude: %w: %s", err, stderr.String())
	}
	var res struct {
		IsError    bool   `json:"is_error"`
		Result     string `json:"result"`
		ModelUsage map[string]struct {
			OutputTokens int `json:"outputTokens"`
		} `json:"modelUsage"`
		StructuredOutput struct {
			Lines []verdict `json:"lines"`
		} `json:"structured_output"`
	}
	if err := json.Unmarshal(out, &res); err != nil {
		return nil, fmt.Errorf("claude output: %w", err)
	}
	if res.IsError {
		return nil, fmt.Errorf("claude: %s", res.Result)
	}
	if models := slices.Sorted(maps.Keys(res.ModelUsage)); len(models) > 0 {
		_used.Lock()
		_used.grader = slices.MaxFunc(models, func(a, b string) int {
			return cmp.Compare(res.ModelUsage[a].OutputTokens, res.ModelUsage[b].OutputTokens)
		})
		_used.Unlock()
	}
	vs := make([]verdict, len(g.Rubric))
	seen := make([]bool, len(g.Rubric))
	for _, v := range res.StructuredOutput.Lines {
		if v.Line < 1 || v.Line > len(vs) || seen[v.Line-1] {
			return nil, fmt.Errorf("verdicts %+v don't match the %d rubric lines", res.StructuredOutput.Lines, len(vs))
		}
		vs[v.Line-1], seen[v.Line-1] = v, true
	}
	if slices.Contains(seen, false) {
		return nil, fmt.Errorf("verdicts %+v don't match the %d rubric lines", res.StructuredOutput.Lines, len(vs))
	}
	return vs, nil
}

func writeJSON(t *testing.T, path string, v any) {
	t.Helper()
	b, err := json.MarshalIndent(v, "", "  ")
	if err == nil {
		err = os.MkdirAll(filepath.Dir(path), 0o755)
	}
	if err == nil {
		err = os.WriteFile(path, append(b, '\n'), 0o644)
	}
	if err != nil {
		t.Errorf("write %s: %v", path, err)
	}
}

const _graderData = "testdata/grader"

// The bars the grader must clear on every one of its _graderRuns passes over the labelled transcripts:
// pooled TPR and TNR in percent, and the same for each rule. A rule is one rubric line of one scenario.
// Pass is the positive class: TPR is the share of lines labelled pass that the grader passes, TNR the
// share labelled fail that it fails.
const (
	_graderRuns = 3
	_pooledBar  = 90
	_ruleBar    = 75
	_ruleLabels = 4 // pass labels, and fail labels, a rule needs
)

var _labelMark = regexp.MustCompile(`^- \[([ pf])\] `)

// rates is how the grader did on the lines labelled pass and labelled fail.
type rates struct{ pass, passRight, fail, failRight int }

func (r rates) tpr() string { return ratio(r.passRight, r.pass) }
func (r rates) tnr() string { return ratio(r.failRight, r.fail) }

func ratio(n, d int) string {
	if d == 0 {
		return "n/a"
	}
	return fmt.Sprintf("%.2f", float64(n)/float64(d))
}

// under reports whether n of d is below bar percent; nothing labelled is not under.
func under(n, d, bar int) bool { return d > 0 && n*100 < bar*d }

// graderRule is a rule and how many of its lines the owner labelled pass, fail and not yet.
type graderRule struct {
	name, line        string
	heldOut           bool
	pass, fail, cands int
}

func (r *graderRule) labelled() bool { return r.pass >= _ruleLabels && r.fail >= _ruleLabels }

// unlabelled is the rules short of _ruleLabels labels of each kind. A held-out scenario's rule can
// stand on the labels of one other scenario's rule with the same words: the owner has judged that line,
// and freezing held-out transcripts to label would make them a tuning set.
func unlabelled(rules []*graderRule) []*graderRule {
	var short []*graderRule
	for _, r := range rules {
		if !r.labelled() && !(r.heldOut && slices.ContainsFunc(rules, func(o *graderRule) bool {
			return !o.heldOut && o.line == r.line && o.labelled()
		})) {
			short = append(short, r)
		}
	}
	return short
}

func TestUnlabelled(t *testing.T) {
	t.Parallel()
	rules := []*graderRule{
		{name: "tuned", line: "a", pass: _ruleLabels, fail: _ruleLabels},
		{name: "tuned, few fails", line: "b", pass: 2 * _ruleLabels, fail: _ruleLabels - 1},
		{name: "tuned, same words, no labels", line: "a"},
		{name: "held-out, same words", line: "a", heldOut: true},
		{name: "held-out, other words", line: "a.", heldOut: true},
		{name: "held-out, few fails", line: "b", heldOut: true},
		{name: "held-out, labelled", line: "c", heldOut: true, pass: _ruleLabels, fail: _ruleLabels},
		{name: "held-out, words of a held-out one", line: "c", heldOut: true},
	}
	var got []string
	for _, r := range unlabelled(rules) {
		got = append(got, r.name)
	}
	want := []string{"tuned, few fails", "tuned, same words, no labels", "held-out, other words", "held-out, few fails",
		"held-out, words of a held-out one"}
	if !slices.Equal(got, want) {
		t.Errorf("unlabelled %q, want %q", got, want)
	}
}

// TestGraderCalibration (make eval RUN=grader) grades the frozen transcripts _graderRuns times and
// passes when unlabelled finds no rule and, on every pass, the grader clears the bars. A transcript
// with no label yet is a candidate for the owner: it is not graded.
// REEF_GRADER_LABELS=write builds both files from the transcripts under REEF_GRADER_FROM instead.
func TestGraderCalibration(t *testing.T) {
	if os.Getenv("REEF_GRADER_LABELS") == "write" {
		writeGraderSet(t, os.Getenv("REEF_GRADER_FROM"))
		return
	}
	raw, err := os.ReadFile(filepath.Join(_graderData, "transcripts.json"))
	if err != nil {
		t.Fatal(err)
	}
	var set []grading
	if err := json.Unmarshal(raw, &set); err != nil || len(set) == 0 {
		t.Fatalf("transcripts.json: %d transcripts, error %v", len(set), err)
	}
	md, err := os.ReadFile(filepath.Join(_graderData, "labels.md"))
	if err != nil {
		t.Fatal(err)
	}
	marks, blank, err := parseLabels(string(md))
	if err != nil {
		t.Fatalf("labels.md: %v", err)
	}

	var rules []*graderRule
	byName := map[string]*graderRule{}
	addRule := func(g grading, i int) *graderRule {
		name := g.rule(i)
		if byName[name] == nil {
			byName[name] = &graderRule{name: name, line: g.Rubric[i], heldOut: strings.HasPrefix(g.Scenario, "held-out ")}
			rules = append(rules, byName[name])
		}
		return byName[name]
	}
	// A rubric line with no frozen transcript is counted too, with no labels.
	for _, sc := range _scenarios {
		g := grading{Scenario: sc.name, Rubric: sc.rubric}
		for i := range sc.rubric {
			addRule(g, i)
		}
	}
	var labelled []grading
	for _, g := range set {
		if !blank[g.ID] && len(marks[g.ID]) != len(g.Rubric) {
			t.Fatalf("labels.md: %s has %d marked lines, want %d (one per rubric line)", g.ID, len(marks[g.ID]), len(g.Rubric))
		}
		// Calibrating on a line the scenario no longer has proves nothing about the line it has.
		if i := slices.IndexFunc(_scenarios, func(sc scenario) bool { return sc.name == g.Scenario }); i < 0 || !slices.Equal(_scenarios[i].rubric, g.Rubric) {
			t.Errorf("%s: the frozen rubric is not the current rubric of %q: re-freeze the transcripts and label them again", g.ID, g.Scenario)
		}
		for i := range g.Rubric {
			r := addRule(g, i)
			switch {
			case blank[g.ID]:
				r.cands++
			case marks[g.ID][i]:
				r.pass++
			default:
				r.fail++
			}
		}
		if !blank[g.ID] {
			labelled = append(labelled, g)
		}
	}
	for _, r := range unlabelled(rules) {
		t.Errorf("%s\n  has %d pass and %d fail labels (and %d to label), needs %d of each", r.name, r.pass, r.fail, r.cands, _ruleLabels)
	}

	var wg sync.WaitGroup
	runs := make([]map[string]*rates, _graderRuns)
	for n := range runs {
		runs[n] = map[string]*rates{}
		wg.Add(1)
		go func() {
			defer wg.Done()
			for _, g := range labelled {
				cs := grade(t, g)
				if len(cs) == 1 && cs[0].name == _graderFailed {
					t.Errorf("run %d, %s: %s", n+1, g.ID, _graderFailed)
					continue
				}
				for i, c := range cs {
					r := runs[n][g.rule(i)]
					if r == nil {
						r = new(rates)
						runs[n][g.rule(i)] = r
					}
					if marks[g.ID][i] {
						r.pass++
						if c.ok {
							r.passRight++
						}
					} else {
						r.fail++
						if !c.ok {
							r.failRight++
						}
					}
				}
			}
		}()
	}
	wg.Wait()

	table := []string{"| Rule | Pass labels | Fail labels | To label | TPR by run | TNR by run |", "| --- | --- | --- | --- | --- | --- |"}
	for _, r := range rules {
		var tprs, tnrs []string
		for n, run := range runs {
			var got rates
			if run[r.name] != nil {
				got = *run[r.name]
			}
			tprs, tnrs = append(tprs, got.tpr()), append(tnrs, got.tnr())
			if under(got.passRight, got.pass, _ruleBar) {
				t.Errorf("run %d: %s\n  TPR %d/%d is under %d%%", n+1, r.name, got.passRight, got.pass, _ruleBar)
			}
			if under(got.failRight, got.fail, _ruleBar) {
				t.Errorf("run %d: %s\n  TNR %d/%d is under %d%%", n+1, r.name, got.failRight, got.fail, _ruleBar)
			}
		}
		table = append(table, fmt.Sprintf("| %s | %d | %d | %d | %s | %s |", r.name, r.pass, r.fail, r.cands, strings.Join(tprs, " "), strings.Join(tnrs, " ")))
	}
	var pooled []string
	for n, run := range runs {
		var all rates
		for _, r := range run {
			all.pass, all.passRight, all.fail, all.failRight = all.pass+r.pass, all.passRight+r.passRight, all.fail+r.fail, all.failRight+r.failRight
		}
		pooled = append(pooled, fmt.Sprintf("run %d: pooled TPR %d/%d = %s, TNR %d/%d = %s, agreement %d/%d",
			n+1, all.passRight, all.pass, all.tpr(), all.failRight, all.fail, all.tnr(), all.passRight+all.failRight, all.pass+all.fail))
		if under(all.passRight, all.pass, _pooledBar) {
			t.Errorf("run %d: pooled TPR %d/%d is under %d%%", n+1, all.passRight, all.pass, _pooledBar)
		}
		if under(all.failRight, all.fail, _pooledBar) {
			t.Errorf("run %d: pooled TNR %d/%d is under %d%%", n+1, all.failRight, all.fail, _pooledBar)
		}
	}
	t.Logf("grader vs labels, %d runs, TPR and TNR bars: pooled %d%%, each rule %d%%:\n%s\n%s", _graderRuns, _pooledBar, _ruleBar, strings.Join(table, "\n"), strings.Join(pooled, "\n"))
}

// parseLabels reads each transcript's [p] or [f] marks, by id, from labels.md; blank holds the ids
// whose lines are all still [ ], the owner's to label. What sits in a fenced block is a transcript,
// not a label.
func parseLabels(md string) (map[string][]bool, map[string]bool, error) {
	marks := map[string][]bool{}
	blank := map[string]bool{}
	var id, fence string
	for _, l := range strings.Split(md, "\n") {
		switch {
		case fence != "":
			if strings.TrimSpace(l) == fence {
				fence = ""
			}
		case strings.HasPrefix(l, "```"):
			fence = strings.TrimSpace(l)
		case strings.HasPrefix(l, "## "):
			id, _, _ = strings.Cut(l[3:], ":")
		case _labelMark.MatchString(l):
			if mark := _labelMark.FindStringSubmatch(l)[1]; mark == " " {
				blank[id] = true
			} else {
				marks[id] = append(marks[id], mark == "p")
			}
		}
	}
	for id := range blank {
		if len(marks[id]) > 0 {
			return nil, nil, fmt.Errorf("%s is half labelled: mark every line [p] or [f], or none", id)
		}
	}
	return marks, blank, nil
}

// writeGraderSet builds transcripts.json and a blank labels.md from the runs under from: dirs
// separated by ":", each tag=dir, holding <scenario>/<run>.json as a run's grade wrote them. An
// id is the scenario's number, the tag and the run: 39-n1.
func writeGraderSet(t *testing.T, from string) {
	t.Helper()
	labels := filepath.Join(_graderData, "labels.md")
	if _, err := os.Stat(labels); err == nil {
		t.Fatalf("%s exists: delete it first, it holds the owner's labels", labels)
	}
	type found struct {
		number, dir int
		g           grading
	}
	var all []found
	for i, spec := range strings.Split(from, ":") {
		tag, dir, ok := strings.Cut(spec, "=")
		if !ok {
			t.Fatalf("REEF_GRADER_FROM %q: want tag=dir, separated by :", from)
		}
		files, _ := filepath.Glob(filepath.Join(dir, "*", "*.json"))
		for _, f := range files {
			if strings.HasSuffix(f, ".grader.json") {
				continue
			}
			var g grading
			b, err := os.ReadFile(f)
			if err == nil {
				err = json.Unmarshal(b, &g)
			}
			first, _, _ := strings.Cut(g.Scenario, " ")
			number, nerr := strconv.Atoi(first)
			if err != nil || nerr != nil {
				t.Fatalf("%s: not a run's transcript: %v %v", f, err, nerr)
			}
			g.ID, g.Run = fmt.Sprintf("%d-%s%d", number, tag, g.Run), 0
			all = append(all, found{number, i, g})
		}
	}
	if len(all) == 0 {
		t.Fatalf("no transcripts under %q", from)
	}
	slices.SortStableFunc(all, func(a, b found) int {
		return cmp.Or(cmp.Compare(a.number, b.number), cmp.Compare(a.dir, b.dir), cmp.Compare(a.g.ID, b.g.ID))
	})
	var set []grading
	var md strings.Builder
	md.WriteString("# Rubric grader labels\n\nMark each rubric line [p] pass or [f] fail. Each rule (one rubric line of one scenario) needs at least 4 of each.\n")
	for _, f := range all {
		set = append(set, f.g)
		fence := "```"
		for strings.Contains(f.g.Transcript, fence) {
			fence += "`"
		}
		fmt.Fprintf(&md, "\n## %s: %s\n\n%s\n%s\n%s\n\n", f.g.ID, f.g.Scenario, fence, f.g.Transcript, fence)
		for _, line := range f.g.Rubric {
			fmt.Fprintf(&md, "- [ ] %s\n", line)
		}
	}
	writeJSON(t, filepath.Join(_graderData, "transcripts.json"), set)
	if err := os.WriteFile(labels, []byte(md.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Logf("wrote %d transcripts to %s", len(set), _graderData)
}
