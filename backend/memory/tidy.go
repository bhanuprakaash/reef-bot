package memory

// tidy.go is the file work of the nightly tidy, from the mock-up's tidyChanged, saveTidyHashes,
// tidyCode, rollDone and meDuplicates: code owns the facts (duplicates, stale marks, what moves to
// the archive), and a model run after it owns the wording of what changed.

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"
)

const (
	_marks = ".tidy.json"
	// _staleAfter is how old a loop's date is when it gets its stale mark.
	_staleAfter = 15 * 24 * time.Hour
	// _keepDone is how much of done.md stays; _keepDeleted how long a deleted bot's folders do.
	_keepDone    = 30 * 24 * time.Hour
	_keepDeleted = 30 * 24 * time.Hour
)

var (
	// _tidyPrompt is the mock-up's tidyPrompt, word for word, with {owner} and {files} to fill.
	//
	//go:embed tidy.md
	_tidyPrompt string

	_tidied = []string{"me.md", "people.md", "loops.md", "done.md"}
	_dated  = regexp.MustCompile(`^- (\d{4}-\d\d-\d\d):`)
	_month  = regexp.MustCompile(`^- (\d{4}-\d\d)-\d\d:`)
	// _retired is the name of a folder Retire left in deleted/: the bot's id, the time, and for
	// skills "-skills", then "-2", "-3" when the name was taken.
	_retired = regexp.MustCompile(`^\d+-(\d{8}T\d{6}Z)(?:-skills)?(?:-\d+)?$`)
)

// TidyPrompt is the tidy run's message, naming the files it is to tidy.
func TidyPrompt(owner string, files []string) string {
	fill := strings.NewReplacer("{owner}", owner, "{files}", strings.Join(files, ", "))
	return fill.Replace(strings.TrimSuffix(_tidyPrompt, "\n"))
}

// TidyClaim returns the tidied files (me.md, people.md, loops.md, done.md) that differ from what
// the last tidy saved, and claims the shared ones among them: another bot's tidy then finds them
// saved and skips them. Both happen under the memory lock, so two tidies at once can't both take
// a shared file.
func (m *Memory) TidyClaim(botID int64) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.ensure(botID); err != nil {
		return nil, err
	}
	saved := map[string]map[string]string{}
	var changed []string
	claimed := false
	for _, name := range _tidied {
		path, _, _ := m.file(botID, name)
		dir := filepath.Dir(path)
		if saved[dir] == nil {
			marks, err := readMarks(dir)
			if err != nil {
				return nil, err
			}
			saved[dir] = marks
		}
		now, err := sum(path)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", name, err)
		}
		if now == saved[dir][name] {
			continue
		}
		changed = append(changed, name)
		if dir == m.shared() {
			saved[dir][name], claimed = now, true
		}
	}
	if claimed {
		if err := writeMarks(m.shared(), saved[m.shared()]); err != nil {
			return nil, err
		}
	}
	return changed, nil
}

// TidySave records every tidied file as it is now, so the next tidy gives the model only what
// changes after it.
func (m *Memory) TidySave(botID int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.ensure(botID); err != nil {
		return err
	}
	marks := map[string]map[string]string{m.shared(): {}, m.own(botID): {}}
	for _, name := range _tidied {
		path, _, _ := m.file(botID, name)
		h, err := sum(path)
		if err != nil {
			return fmt.Errorf("read %s: %w", name, err)
		}
		marks[filepath.Dir(path)][name] = h
	}
	for dir, saved := range marks {
		if err := writeMarks(dir, saved); err != nil {
			return err
		}
	}
	return nil
}

// TidyCode is the tidy's code pass at now, in the bot's zone: exact duplicate lines go from
// people.md, loops.md and done.md (me.md is the owner's, changed only by a card); a loop dated 15
// or more days ago gets `[stale: open since <date>]`, once, and no loop is deleted; then done.md
// is rolled.
func (m *Memory) TidyCode(botID int64, now time.Time, zone string) error {
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return fmt.Errorf("time zone: %w", err)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.ensure(botID); err != nil {
		return err
	}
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
		lines := withoutRepeats(strings.Split(strings.TrimRightFunc(before, unicode.IsSpace), "\n"))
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
		if err := write(archive, text+strings.Join(moved[month], "\n")+"\n"); err != nil {
			return err
		}
	}
	if len(months) == 0 {
		return nil
	}
	return write(path, strings.Join(append([]string{head}, kept...), "\n")+"\n")
}

// MeRepeats is me.md's exact repeated lines as one change for a card: old is the file under its
// first line, text the same without the repeats. ok is false when there are none. Code can't write
// the owner's file, and edit_memory can't name one of two equal lines.
func (m *Memory) MeRepeats(botID int64) (old, text string, ok bool, err error) {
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
	kept := withoutRepeats(lines)
	if len(kept) == len(lines) {
		return "", "", false, nil
	}
	return strings.Join(lines, "\n"), strings.Join(kept, "\n"), true, nil
}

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

// withoutRepeats is lines with each repeat of a line dropped; blank lines all stay.
func withoutRepeats(lines []string) []string {
	seen := make(map[string]bool, len(lines))
	kept := make([]string, 0, len(lines))
	for _, l := range lines {
		if strings.TrimSpace(l) == "" || !seen[l] {
			kept = append(kept, l)
		}
		seen[l] = true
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
