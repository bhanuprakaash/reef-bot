package memory

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
)

// Hunk is the lines that differ between before and after, the common head and tail lines left out.
func Hunk(before, after string) (was, is string) {
	b, a := lines(before), lines(after)
	head, tail := common(b, a)
	return strings.Join(b[head:len(b)-tail], ""), strings.Join(a[head:len(a)-tail], "")
}

// Unedit takes the change from before to after out of now. When now is still after, that is before
// to the byte. When it is before already, as after a crash between an Undo's write and its record, it
// stays. Else only the changed lines go back, when they still stand whole and exactly once in
// now; ok is false when they don't.
func Unedit(before, after, now string) (text string, ok bool) {
	if now == after || now == before {
		return before, true
	}
	b, a, n := lines(before), lines(after), lines(now)
	head, tail := common(b, a)
	// A pure removal left no line to find, so the lines on each side of it stand in.
	pre, post := 0, 0
	if head+tail == len(a) {
		pre, post = min(head, 1), min(tail, 1)
	}
	find := a[head-pre : len(a)-tail+post]
	at := -1
	for i := 0; i+len(find) <= len(n); i++ {
		if !slices.EqualFunc(n[i:i+len(find)], find, sameLine) {
			continue
		}
		if at >= 0 {
			return "", false
		}
		at = i
	}
	if at < 0 || len(find) == 0 {
		return "", false
	}
	out := slices.Concat(n[:at+pre], b[head:len(b)-tail], n[at+len(find)-post:])
	end := "\n"
	if strings.Contains(now, "\r\n") {
		end = "\r\n"
	}
	// A file's last line may have no ending, and it needs one once a line follows it.
	for i := range len(out) - 1 {
		if !strings.HasSuffix(out[i], "\n") {
			out[i] += end
		}
	}
	return strings.Join(out, ""), true
}

// UndoShared takes the change from before to after out of the shared file, as Unedit does.
// ErrNoMatch, with nothing written, when it can't.
func (m *Memory) UndoShared(file, before, after string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	path := filepath.Join(m.shared(), file)
	now, err := readFile(path)
	if err != nil {
		return fmt.Errorf("read %s: %w", file, err)
	}
	text, ok := Unedit(before, after, now)
	if !ok {
		return ErrNoMatch
	}
	return write(path, text)
}

// lines are the lines of s, each with its ending.
func lines(s string) []string {
	all := strings.SplitAfter(s, "\n")
	if all[len(all)-1] == "" {
		all = all[:len(all)-1]
	}
	return all
}

// sameLine ignores the ending: a last line that had none gets one when a line is added under it.
func sameLine(a, b string) bool {
	return strings.TrimRight(a, "\r\n") == strings.TrimRight(b, "\r\n")
}

// common is how many lines b and a share at their start and, after those, at their end.
func common(b, a []string) (head, tail int) {
	for head < len(b) && head < len(a) && sameLine(b[head], a[head]) {
		head++
	}
	for tail < len(b)-head && tail < len(a)-head && sameLine(b[len(b)-1-tail], a[len(a)-1-tail]) {
		tail++
	}
	return head, tail
}
