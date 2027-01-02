package memory

// tidy.go is the file work of the nightly tidy: code owns the facts (duplicates, stale marks, what moves to
// the archive), and a model run after it owns the wording of what changed.

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"reefbot/protocol"
)

const (
	_marks = ".tidy.json"
	// _staleAfter is how old a loop's date is when it gets its stale mark.
	_staleAfter = 15 * 24 * time.Hour
	// _keepDone is how much of done.md stays; _keepDeleted how long a deleted bot's folders do.
	_keepDone    = 30 * 24 * time.Hour
	_keepDeleted = 30 * 24 * time.Hour
	// _passBytes is the size above which a file is tidied in a pass of its own.
	_passBytes = 32 << 10
	// _copyAge is how old the copy in before-tidy/ is before a tidy edit replaces it: every edit of one
	// night, of each bot that shares people.md, keeps the text from before the first of them.
	_copyAge = 12 * time.Hour
)

var (
	// _tidyPrompt is the tidy prompt, with {owner} and {files} to fill.
	//
	//go:embed tidy.md
	_tidyPrompt string

	_tidied = []string{"me.md", "people.md", "loops.md", "done.md"}
	// _guarded are the files a tidy edit may not drop a link, a stale mark, a dated line or a person
	// from.
	_guarded = []string{"people.md", "loops.md", "done.md"}
	_keep    = regexp.MustCompile("https?://[^\\s<>)\\]\"'`*|]+|\\[stale[^\\]]*\\]")
	_dated   = regexp.MustCompile(`^- (\d{4}-\d\d-\d\d):`)
	_month   = regexp.MustCompile(`^- (\d{4}-\d\d)-\d\d:`)
	// _leading is a list line's leading name, its capitalised first words, and the colon after them.
	// A title or an initial with a full stop ("Dr. ") and bold marks before it are not part of it.
	_leading = regexp.MustCompile(`^- (?:\d{4}-\d\d-\d\d: )?(?:\*\*)?(?:\p{Lu}\p{L}{0,2}\. )?(` + _word + `(?: ` + _word + `)*)(:?)`)
	// _retired is the name of a folder Retire left in deleted/: the bot's id, the time, and for
	// skills "-skills" and for artifacts "-artifacts", then "-2", "-3" when the name was taken.
	_retired = regexp.MustCompile(`^\d+-(\d{8}T\d{6}Z)(?:-skills|-artifacts)?(?:-\d+)?$`)
)

// _word is a capitalised word of a name. Punctuation counts only between letters, so a sentence's
// full stop ends the name.
const _word = `\p{Lu}(?:['’.-]?\p{L})*`

// TidyPrompt is the tidy run's message, naming the files it is to tidy.
func TidyPrompt(owner string, files []string) string {
	fill := strings.NewReplacer("{owner}", owner, "{files}", strings.Join(files, ", "))
	return fill.Replace(strings.TrimSuffix(_tidyPrompt, "\n"))
}

// TidyClaim returns the tidied files (me.md, people.md, loops.md, done.md) that differ from what
// the last tidy saved. A shared file is held for this bot in memory, changed or not, so another
// bot's tidy skips it; one another bot holds is left out. Both happen under the memory lock, so
// two tidies at once can't both take a shared file. An unchanged one is held too, so TidySave can
// move its mark when the code pass rewrites it. release drops this bot's holds: the tidy defers
// it, so a tidy that ends without TidySave doesn't keep the file from the next one. left is each
// tidied file at the hash this tidy last left it: TidyCode and TidyCall move it as they write,
// and TidySave keeps only what still matches.
func (m *Memory) TidyClaim(botID int64) (changed []string, left map[string]string, release func(), err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.ensure(botID); err != nil {
		return nil, nil, nil, err
	}
	saved := map[string]map[string]string{}
	left = map[string]string{}
	var held []string
	for _, name := range _tidied {
		path, _, _ := m.file(botID, name)
		dir := filepath.Dir(path)
		if saved[dir] == nil {
			marks, err := readMarks(dir)
			if err != nil {
				return nil, nil, nil, err
			}
			saved[dir] = marks
		}
		now, err := sum(path)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("read %s: %w", name, err)
		}
		left[name] = now
		if dir == m.shared() {
			if holder, ok := m.held[name]; ok && holder != botID {
				continue
			}
			held = append(held, name)
		}
		if now != saved[dir][name] {
			changed = append(changed, name)
		}
	}
	for _, name := range held {
		m.held[name] = botID
	}
	return changed, left, func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		for _, name := range held {
			if m.held[name] == botID {
				delete(m.held, name)
			}
		}
	}, nil
}

// TidySave records the files as the tidy left them, so the next tidy gives the model only what
// changes after it. A file someone else wrote since keeps its old mark. A shared file is marked
// only when this tidy holds it: a tidy that didn't claim it would erase the claimer's give-back,
// and a tidy that fails in a pass saves only the files of the passes before it, so the rest stay
// changed for the next one.
func (m *Memory) TidySave(botID int64, left map[string]string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.ensure(botID); err != nil {
		return err
	}
	own, err := readMarks(m.own(botID))
	if err != nil {
		return err
	}
	shared, err := readMarks(m.shared())
	if err != nil {
		return err
	}
	sharedHeld := false
	for _, name := range _tidied {
		path, _, _ := m.file(botID, name)
		marks := own
		if filepath.Dir(path) != m.own(botID) {
			if m.held[name] != botID {
				continue
			}
			marks, sharedHeld = shared, true
		}
		h, err := sum(path)
		if err != nil {
			return fmt.Errorf("read %s: %w", name, err)
		}
		if h == left[name] {
			marks[name] = h
		}
	}
	if sharedHeld {
		if err := writeMarks(m.shared(), shared); err != nil {
			return err
		}
	}
	return writeMarks(m.own(botID), own)
}

// TidyCall is Call for the tidy's model: read_memory answers a file's text inside memory_content,
// and a file of left that the call writes, and that was as the tidy left it, moves in left.
func (m *Memory) TidyCall(botID int64, zone string, p protocol.CallToolParams,
	left map[string]string) (res protocol.CallToolResult, saved string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.leaving(botID, left, func() {
		res, saved = m.call(botID, zone, p, &change{seen: map[string]string{}, tidy: true})
	}); err != nil {
		m.log.Warn("tidy marks", "bot", botID, "err", err)
	}
	return res, saved
}

// dropped is why a tidy's edit of the file base, from before to after, is refused, "" when it is
// not: a guarded file keeps every link (a trailing .,;:!? is not part of one) and `[stale…]` mark
// it had, and what lost names. Links and marks compare as sets, not counts, so merging two lines
// that share a link passes. The refusal names what the edit would drop, so the model restores it.
// orig is the file as it was before the night's first edit.
func dropped(base, orig, before, after string) string {
	if !slices.Contains(_guarded, strings.ToLower(base)) {
		return ""
	}
	found := func(text string) []string {
		kept := _keep.FindAllString(text, -1)
		for i, k := range kept {
			kept[i] = strings.TrimRight(k, ".,;:!?")
		}
		return kept
	}
	have := map[string]bool{}
	for _, k := range found(after) {
		have[k] = true
	}
	var gone []string
	for _, k := range found(before) {
		if !have[k] {
			gone = append(gone, k)
			have[k] = true
		}
	}
	for _, k := range lost(strings.ToLower(base), orig, before, after) {
		if !slices.Contains(gone, k) {
			gone = append(gone, k)
		}
	}
	if len(gone) == 0 {
		return ""
	}
	return fmt.Sprintf("this edit would drop from %s: %s. Keep each in \"new\" and edit again; nothing was written.",
		base, strings.Join(gone, ", "))
}

// lost is what a tidy edit of a guarded file takes out with no trace. In people.md each leading name
// still leads a line: a name in someone else's line is not that person kept, but "Ravi's GitHub" may
// join a line of Ravi's that the tidy wrote. Its dates are free, so an
// expired note can go. loops.md and done.md keep each dated line: a line of after has its date and its
// name. That line is one the tidy wrote tonight, so not in orig: an old line that happens to have both
// is another loop.
func lost(file, orig, before, after string) []string {
	old, now := strings.Split(orig, "\n"), strings.Split(after, "\n")
	people := file == "people.md"
	stays := make(map[string]bool, len(now))
	leads := map[string]bool{}
	var wrote []string
	for _, l := range now {
		stays[l] = true
		leads[leadingName(l, people)] = true
		if !slices.Contains(old, l) {
			wrote = append(wrote, l)
		}
	}
	var gone []string
	for _, l := range strings.Split(before, "\n") {
		if stays[l] {
			continue
		}
		name := leadingName(l, people)
		if people {
			// "Sam" may have become "Sam Lee"; a Sam Lee who was there already may be someone else.
			// "Ravi's GitHub" may have joined Ravi's own line, which then says "GitHub".
			owner, thing, _ := strings.Cut(strings.ReplaceAll(name, "’s ", "'s "), "'s ")
			if name != "" && !leads[name] && !slices.ContainsFunc(wrote, func(a string) bool {
				lead := leadingName(a, people)
				return strings.HasPrefix(lead, name+" ") ||
					thing != "" && strings.HasPrefix(lead+" ", owner+" ") && hasWords(a, thing)
			}) {
				gone = append(gone, name)
			}
			continue
		}
		d := _dated.FindStringSubmatch(l)
		if d == nil {
			continue
		}
		// Only the last word has to stay: the first may be a verb, as in "Sent Priya the report".
		last := name[strings.LastIndex(name, " ")+1:]
		if !slices.ContainsFunc(wrote, func(a string) bool {
			return strings.Contains(a, d[1]) && strings.Contains(a, last)
		}) {
			gone = append(gone, strings.TrimSpace(d[1]+" "+name))
		}
	}
	return gone
}

// hasWords is whether words stand in line as whole words. Case counts: Mark is a person, "mark as" is not.
func hasWords(line, words string) bool {
	norm := func(s string) string {
		return " " + strings.Join(strings.FieldsFunc(s, func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsDigit(r)
		}), " ") + " "
	}
	return strings.Contains(norm(line), norm(words))
}

// leadingName is the person a list line starts with, "" when it starts with none. One word with no
// colon counts only when single: outside people.md it may be any first word ("Reviewed …").
func leadingName(line string, single bool) string {
	m := _leading.FindStringSubmatch(line)
	if m == nil || (!single && m[2] == "" && !strings.Contains(m[1], " ")) {
		return ""
	}
	return strings.TrimSuffix(strings.TrimSuffix(m[1], "'s"), "’s")
}

// beforeTidy is the text of the file at path, now body, from before the night's first tidy edit, and
// where its copy goes: before-tidy/ beside it. kept says the copy is there, under _copyAge old.
func beforeTidy(path, body string) (orig, copied string, kept bool, err error) {
	copied = filepath.Join(filepath.Dir(path), "before-tidy", filepath.Base(path))
	info, err := os.Stat(copied)
	if errors.Is(err, fs.ErrNotExist) || (err == nil && time.Since(info.ModTime()) >= _copyAge) {
		return body, copied, false, nil
	}
	if err == nil {
		orig, err = readFile(copied)
	}
	if err != nil {
		return "", "", false, fmt.Errorf("read the copy of %s: %w", filepath.Base(path), err)
	}
	return orig, copied, true, nil
}

// leaving runs f, which writes memory files, and moves each file of left that f changed from the
// hash the tidy left it at to the new one; TidySave marks it. A file someone else wrote first is
// not as the tidy left it: it stays, and the next tidy takes it. The lock is held.
func (m *Memory) leaving(botID int64, left map[string]string, f func()) error {
	from, err := m.sums(botID, left)
	f()
	if err != nil {
		return err
	}
	to, err := m.sums(botID, left)
	if err != nil {
		return err
	}
	for name, h := range to {
		if from[name] == left[name] && h != from[name] {
			left[name] = h
		}
	}
	return nil
}

// sums is the hash now of each tidied file in left.
func (m *Memory) sums(botID int64, left map[string]string) (map[string]string, error) {
	out := map[string]string{}
	for _, name := range _tidied {
		if _, ok := left[name]; !ok {
			continue
		}
		path, _, _ := m.file(botID, name)
		h, err := sum(path)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", name, err)
		}
		out[name] = h
	}
	return out, nil
}

// TidyPasses splits files, the ones to tidy, into the model's passes: the files of 32 KB or less in
// one pass, then each larger file in a pass of its own, so a big file doesn't starve the others of
// the pass's budget. Sizes are as they are now, after the code pass. A file it can't size is with
// the rest.
func (m *Memory) TidyPasses(botID int64, files []string) [][]string {
	var rest []string
	var big [][]string
	for _, name := range files {
		path, _, _ := m.file(botID, name)
		if info, err := os.Stat(path); err == nil && info.Size() > _passBytes {
			big = append(big, []string{name})
			continue
		}
		rest = append(rest, name)
	}
	if len(rest) == 0 {
		return big
	}
	return append([][]string{rest}, big...)
}

// TidyCode is the tidy's code pass at now, in the bot's zone: repeated entries (withoutRepeats) go
// from people.md, loops.md and done.md (me.md is the owner's, changed only by a card); a loop dated 15
// or more days ago gets `[stale: open since <date>]`, once, and no loop is deleted; then done.md
// is rolled. A file of left that the pass writes, and that was as the tidy left it, moves in left.
func (m *Memory) TidyCode(botID int64, now time.Time, zone string, left map[string]string) error {
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return fmt.Errorf("time zone: %w", err)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.ensure(botID); err != nil {
		return err
	}
	var codeErr error
	if err := m.leaving(botID, left, func() { codeErr = m.code(botID, now, loc) }); err != nil {
		return errors.Join(codeErr, err)
	}
	return codeErr
}

// code is the code pass itself. The lock is held.
func (m *Memory) code(botID int64, now time.Time, loc *time.Location) error {
	stale := now.Add(-_staleAfter).In(loc).Format(time.DateOnly)
	for _, name := range []string{"people.md", "loops.md", "done.md"} {
		path, _, _ := m.file(botID, name)
		before, err := readFile(path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("read %s: %w", name, err)
		}
		lines := withoutRepeats(strings.Split(strings.TrimRightFunc(before, unicode.IsSpace), "\n"), nil)
		if name == "loops.md" {
			for i, l := range lines {
				if d := _dated.FindStringSubmatch(l); d != nil && d[1] <= stale &&
					!strings.Contains(l, "[stale") {
					lines[i] = l + " [stale: open since " + d[1] + "]"
				}
			}
		}
		if after := strings.Join(lines, "\n") + "\n"; after != before {
			if err := write(path, after); err != nil {
				return err
			}
		}
	}
	return m.rollDone(botID, now, loc)
}

// rollDone keeps the last 30 days of done.md in it; an older dated line moves to done/YYYY-MM.md
// by its date, under that file's first line. The days are counted back from now, not by calendar
// month, so a check on the 1st still sees yesterday's. A line with no date stays. The lock is held.
func (m *Memory) rollDone(botID int64, now time.Time, loc *time.Location) error {
	from := now.Add(-_keepDone).In(loc).Format(time.DateOnly)
	path, _, _ := m.file(botID, "done.md")
	body, err := readFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read done.md: %w", err)
	}
	head, rest, found := strings.Cut(strings.TrimRightFunc(body, unicode.IsSpace), "\n")
	var lines, kept, months []string
	if found {
		lines = strings.Split(rest, "\n")
	}
	moved := map[string][]string{}
	for _, l := range lines {
		a := _month.FindStringSubmatch(l)
		if a == nil || l[2:12] >= from {
			kept = append(kept, l)
			continue
		}
		if _, ok := moved[a[1]]; !ok {
			months = append(months, a[1])
		}
		moved[a[1]] = append(moved[a[1]], l)
	}
	for _, month := range months {
		archive, _, _ := m.file(botID, "done/"+month)
		text, err := readFile(archive)
		if errors.Is(err, fs.ErrNotExist) {
			text, err = "# Done in "+month+": closed loops archived from done.md\n", nil
		}
		if err != nil {
			return fmt.Errorf("read done/%s.md: %w", month, err)
		}
		// A crash before done.md is written leaves a line in both files.
		have := strings.Split(text, "\n")
		add := slices.DeleteFunc(moved[month], func(l string) bool { return slices.Contains(have, l) })
		if len(add) == 0 {
			continue
		}
		if err := write(archive, text+strings.Join(add, "\n")+"\n"); err != nil {
			return err
		}
	}
	if len(months) == 0 {
		return nil
	}
	return write(path, strings.Join(append([]string{head}, kept...), "\n")+"\n")
}

// HoldsMe is whether the bot's tidy holds me.md: only that one asks the owner to change it, so tidies that
// run at once don't each make the same card.
func (m *Memory) HoldsMe(botID int64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.held["me.md"] == botID
}

// MeRepeats is me.md's repeated entries as one change for a card: old is the file under its
// first line, text the same without the repeats. ok is false when there are none. Code can't write
// the owner's file, and edit_memory can't name one of two equal lines.
//
// A line of asked stays while it is there no more often than that.
func (m *Memory) MeRepeats(botID int64, asked map[string]int) (old, text string, ok bool, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.ensure(botID); err != nil {
		return "", "", false, err
	}
	path, _, _ := m.file(botID, "me.md")
	body, err := readFile(path)
	if err != nil {
		return "", "", false, fmt.Errorf("read me.md: %w", err)
	}
	_, rest, found := strings.Cut(strings.TrimRightFunc(body, unicode.IsSpace), "\n")
	if !found {
		return "", "", false, nil
	}
	lines := strings.Split(rest, "\n")
	keep := map[string]bool{}
	for l, n := range countLines(rest) {
		keep[l] = n <= asked[l]
	}
	kept := withoutRepeats(lines, keep)
	if len(kept) == len(lines) {
		return "", "", false, nil
	}
	return strings.Join(lines, "\n"), strings.Join(kept, "\n"), true, nil
}

// DropsRepeat is whether the edit of me.md, from old to with, takes out a copy MeRepeats would ask
// about or was told to keep. It looks at the whole file: old may hold only one of the copies.
func (m *Memory) DropsRepeat(botID int64, old, with string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	path, _, _ := m.file(botID, "me.md")
	body, err := readFile(path)
	if err != nil {
		return false, fmt.Errorf("read me.md: %w", err)
	}
	repeats := Repeats(body, strings.Join(withoutRepeats(strings.Split(body, "\n"), nil), "\n"))
	for l := range Repeats(body, replaced(body, old, with)) {
		if repeats[l] > 0 {
			return true, nil
		}
	}
	return false, nil
}

// Repeats is the "- " lines old has more than once and text fewer times than old, each with how often
// old has it.
func Repeats(old, text string) map[string]int {
	was, is := countLines(old), countLines(text)
	maps.DeleteFunc(was, func(l string, n int) bool { return !strings.HasPrefix(l, "- ") || n < 2 || is[l] >= n })
	return was
}

func countLines(text string) map[string]int {
	n := map[string]int{}
	for _, l := range strings.Split(text, "\n") {
		n[trimEnd(l)]++
	}
	return n
}

// trimEnd is line without the spaces at its end, which nobody sees: they make no two lines differ.
func trimEnd(line string) string { return strings.TrimRightFunc(line, unicode.IsSpace) }

// ClearDeleted removes the folders in deleted/ that Retire made more than 30 days before now, by
// the time in their names: a folder's own times are no guide, since a rename keeps the old ones.
// Anything else in deleted/ stays.
func (m *Memory) ClearDeleted(now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	dir := filepath.Join(m.home, "deleted")
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("list deleted folder: %w", err)
	}
	var errs []error
	for _, e := range entries {
		a := _retired.FindStringSubmatch(e.Name())
		if !e.IsDir() || a == nil {
			continue
		}
		if at, err := time.Parse("20060102T150405Z", a[1]); err == nil && now.Sub(at) > _keepDeleted {
			errs = append(errs, os.RemoveAll(filepath.Join(dir, e.Name())))
		}
	}
	return errors.Join(errs...)
}

// withoutRepeats is lines without each repeated whole entry: a "- " line with nothing indented under
// it, equal to an earlier one with no heading, label or other plain line between them. Any other equal
// line may be a fact about someone else, and no copy is kept of what this drops. The lines of keep all stay.
func withoutRepeats(lines []string, keep map[string]bool) []string {
	seen := map[string]bool{}
	var kept []string
	for i, l := range lines {
		plain := l != "" && !strings.HasPrefix(l, "- ") && !unicode.IsSpace(rune(l[0]))
		if plain || strings.HasSuffix(strings.TrimRight(l, "*_ \t\r"), ":") { // it says whose the next lines are
			clear(seen)
		}
		rest := lines[i+1:]
		next := slices.IndexFunc(rest, func(r string) bool { return strings.TrimSpace(r) != "" })
		if strings.HasPrefix(l, "- ") && (next < 0 || strings.TrimLeft(rest[next], " \t") == rest[next]) {
			said := trimEnd(l)
			if seen[said] && !keep[said] {
				continue
			}
			seen[said] = true
		}
		kept = append(kept, l)
	}
	return kept
}

func readMarks(dir string) (map[string]string, error) {
	marks := map[string]string{}
	body, err := os.ReadFile(filepath.Join(dir, _marks))
	if errors.Is(err, fs.ErrNotExist) {
		return marks, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read tidy marks: %w", err)
	}
	if err := json.Unmarshal(body, &marks); err != nil {
		return nil, fmt.Errorf("decode tidy marks: %w", err)
	}
	return marks, nil
}

func writeMarks(dir string, marks map[string]string) error {
	body, err := json.Marshal(marks)
	if err != nil {
		return fmt.Errorf("encode tidy marks: %w", err)
	}
	return write(filepath.Join(dir, _marks), string(body))
}
