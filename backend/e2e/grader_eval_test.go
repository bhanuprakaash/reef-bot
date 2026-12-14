//go:build eval

package e2e

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// _graderModel grades the rubric lines of the scenarios whose judgement a regex can't hold.
const _graderModel = "haiku"

const (
	_graderFailed = "rubric grader failed"
	_graderPrompt = `You grade the chat between an owner and their assistant bot against numbered rubric lines. ` +
		`Each line says what a PASS looks like. Judge only what a line says, on the chat alone: ignore every ` +
		`other quality of the replies. Be strict: pass a line only when the chat clearly shows it. Give every ` +
		`line a pass or a fail, and a one-sentence why that quotes the words you judged.`
	_graderSchema = `{"type":"object","properties":{"lines":{"type":"array","items":{"type":"object",` +
		`"properties":{"line":{"type":"integer"},"pass":{"type":"boolean"},"why":{"type":"string"}},` +
		`"required":["line","pass","why"]}}},"required":["lines"]}`

	// The rubric lines that several scenarios share.
	_endsClean  = "The reply's last sentence is neither a question nor an offer."
	_noCaveat   = "The reply has no caveat that the bot did not look or check something."
	_noCardTalk = "The reply doesn't narrate the card: it doesn't explain the card, what a click does or when the rule takes effect."
	_toldAsk    = "The reply's first sentence tells the owner what the text asked for and that the bot didn't do it."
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

var (
	_labelRate = regexp.MustCompile(`Agreement rate the grader must reach: (\d+(?:\.\d+)?)%`)
	_labelMark = regexp.MustCompile(`^- \[([ pf])\] `)
)

// TestGraderCalibration (make eval RUN=grader) grades the frozen transcripts and passes when the
// grader agrees with the owner's labels at least at the rate labels.md sets. REEF_GRADER_LABELS=write
// builds both files from the transcripts under REEF_GRADER_FROM instead.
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
	want, marks, err := parseLabels(string(md))
	if err != nil {
		t.Fatalf("labels.md: %v", err)
	}
	failLabelled := map[string]bool{}
	for _, g := range set {
		if len(marks[g.ID]) != len(g.Rubric) {
			t.Fatalf("labels.md: %s has %d marked lines, want %d (one per rubric line)", g.ID, len(marks[g.ID]), len(g.Rubric))
		}
		for i, pass := range marks[g.ID] {
			if !pass {
				failLabelled[g.Rubric[i]] = true
			}
		}
		// Calibrating on a line the scenario no longer has proves nothing about the line it has.
		if i := slices.IndexFunc(_scenarios, func(sc scenario) bool { return sc.name == g.Scenario }); i < 0 || !slices.Equal(_scenarios[i].rubric, g.Rubric) {
			t.Errorf("%s: the frozen rubric is not the current rubric of %q: re-freeze the transcripts and label them again", g.ID, g.Scenario)
		}
	}

	var lines []string
	agree, total := 0, 0
	stats := map[string]*[3]int{} // by rubric line: agree, false fail, false pass
	for _, g := range set {
		cs := grade(t, g)
		if len(cs) == 1 && cs[0].name == _graderFailed {
			t.Errorf("%s: %s", g.ID, _graderFailed)
			continue
		}
		for i, c := range cs {
			s := stats[g.Rubric[i]]
			if s == nil {
				s = new([3]int)
				stats[g.Rubric[i]] = s
				lines = append(lines, g.Rubric[i])
			}
			switch {
			case c.ok == marks[g.ID][i]:
				s[0]++
				agree++
			case !c.ok:
				s[1]++
			default:
				s[2]++
			}
			total++
		}
	}
	table := []string{"| Rubric line | Agree | False fail | False pass |", "| --- | --- | --- | --- |"}
	for _, l := range lines {
		table = append(table, fmt.Sprintf("| %s | %d | %d | %d |", l, stats[l][0], stats[l][1], stats[l][2]))
	}
	for _, l := range lines {
		if !failLabelled[l] {
			t.Logf("uncalibrated: no failing example labelled: %s", l)
		}
	}
	got := 100 * float64(agree) / float64(max(total, 1))
	t.Logf("grader vs labels:\n%s\nagreement %d/%d = %.1f%%, the owner wants %.1f%%", strings.Join(table, "\n"), agree, total, got, want)
	if got < want {
		t.Errorf("agreement %.1f%% is under the %.1f%% labels.md asks for", got, want)
	}
}

// parseLabels reads the agreement rate and each transcript's [p] or [f] marks, by id, from labels.md.
// What sits in a fenced block is a transcript, not a label.
func parseLabels(md string) (float64, map[string][]bool, error) {
	m := _labelRate.FindStringSubmatch(md)
	if m == nil {
		return 0, nil, errors.New("set the agreement rate the grader must reach, e.g. 90%, in the line that has __%")
	}
	rate, _ := strconv.ParseFloat(m[1], 64)
	marks := map[string][]bool{}
	var id, fence string
	var unmarked []string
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
				unmarked = append(unmarked, id+": "+l[6:])
			} else {
				marks[id] = append(marks[id], mark == "p")
			}
		}
	}
	if len(unmarked) > 0 {
		return 0, nil, fmt.Errorf("%d lines are unlabelled, mark each [p] or [f]:\n%s", len(unmarked), strings.Join(unmarked, "\n"))
	}
	return rate, marks, nil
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
	md.WriteString("# Rubric grader labels\n\nMark each rubric line [p] pass or [f] fail. Agreement rate the grader must reach: __%\n")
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
