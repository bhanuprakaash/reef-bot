// Package memory is what a bot keeps between runs: memory files and progress items under the home,
// and the tools that read and write them. The shared folder holds me.md and people.md, the same for
// every bot; each bot's own folder holds the rest. The owner can read and edit the files.
package memory

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"reefbot/protocol"
)

const (
	_pageChars = 16_000
	_unseen    = " The owner hasn't seen anything from this turn yet: the answer to what they asked " +
		"still goes in your final message, in full."
	_more = "More follows: call this tool again with `cursor` set to next_cursor to read the rest.\n"
)

var (
	_shared = []string{"me.md", "people.md"}
	// _starter is each file a bot's memory starts with, and its first line.
	_starter = []struct{ file, first string }{
		{"me.md", "# Me: who the owner is and how they like things\n"},
		{"people.md", "# People: who's who and how to reach them\n"},
		{"loops.md", "# Loops: open promises and people waiting\n"},
		{"done.md", "# Done: closed loops and how they closed\n"},
	}
	_blankLines = regexp.MustCompile(`\n\n+`)
	_heading    = regexp.MustCompile(`^#\s*`)
	_digits     = regexp.MustCompile(`^\d+$`)
)

// Memory is the memory under one home. One mutex covers every read and write, so two bots writing
// people.md at once both land; reefd is the only writer, so there is no lock file.
type Memory struct {
	home string
	mu   sync.Mutex
}

// Entry is one memory file or progress item and its first line without the leading "#".
type Entry struct {
	Name  string
	About string
}

// New returns the memory under home.
func New(home string) *Memory {
	return &Memory{home: home}
}

// Call runs one tool call of the bot's run. zone is the bot's time zone; a failure the model can
// act on is the result's text with IsError set. saved is the file the call wrote or removed, as the
// chat names it ("people.md", "progress/p1.md"), and "" when it changed nothing. seen is the run's
// map of the memory its session has seen: the files this call changed go in at their new hash, or
// out when it removed them.
func (m *Memory) Call(botID int64, zone string, p protocol.CallToolParams,
	seen map[string]string) (res protocol.CallToolResult, saved string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.ensure(botID); err != nil {
		return fail(err.Error()), ""
	}
	before, err := m.hashes(botID)
	if err != nil {
		return fail(err.Error()), ""
	}
	res, saved = m.dispatch(botID, zone, p)
	after, err := m.hashes(botID)
	if err != nil {
		return fail(err.Error()), ""
	}
	for name, hash := range after {
		if before[name] != hash {
			seen[name] = hash
		}
	}
	for name := range before {
		if _, ok := after[name]; !ok {
			delete(seen, name)
		}
	}
	return res, saved
}

func (m *Memory) dispatch(botID int64, zone string, p protocol.CallToolParams) (res protocol.CallToolResult, saved string) {
	switch p.Server + "." + p.Tool {
	case "memory.remember":
		res = m.remember(botID, zone, p.Input, &saved)
	case "memory.edit_memory":
		res = m.edit(botID, p.Input, &saved)
	case "memory.read_memory":
		res = m.read(botID, p.Input)
	case "progress.save_progress":
		res = m.save(botID, p.Input, &saved)
	case "progress.read_progress":
		res = m.readProgress(botID, p.Input)
	case "progress.drop_progress":
		res = m.drop(botID, p.Input, &saved)
	default:
		res = fail(fmt.Sprintf("no tool %s.%s", p.Server, p.Tool))
	}
	return res, saved
}

// Index lists the bot's memory files and progress items, each with its first line, sorted by name.
// It creates the starter files first, so a new bot's index lists them.
func (m *Memory) Index(botID int64) (files, progress []Entry, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.ensure(botID); err != nil {
		return nil, nil, err
	}
	names, err := m.fileNames(botID)
	if err != nil {
		return nil, nil, err
	}
	for _, name := range names {
		path, _, _ := m.file(botID, name)
		about, err := firstLine(path)
		if err != nil {
			return nil, nil, err
		}
		files = append(files, Entry{Name: name, About: about})
	}
	ids, err := m.progressIDs(botID)
	if err != nil {
		return nil, nil, err
	}
	for _, id := range ids {
		path, _ := m.item(botID, id)
		about, err := firstLine(path)
		if err != nil {
			return nil, nil, err
		}
		progress = append(progress, Entry{Name: id, About: about})
	}
	return files, progress, nil
}

// Snapshot is a bot's memory as a run begins: the text of its <known> block, and a hash of every
// memory file and progress item (progress items are named progress/<id>.md).
type Snapshot struct {
	Known  string
	Hashes map[string]string
}

// Snapshot reads both at once, so the hashes are of what Known shows. Like Index, it creates the
// starter files first.
func (m *Memory) Snapshot(botID int64) (Snapshot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.ensure(botID); err != nil {
		return Snapshot{}, err
	}
	hashes, err := m.hashes(botID)
	if err != nil {
		return Snapshot{}, err
	}
	known, err := m.known(botID)
	if err != nil {
		return Snapshot{}, err
	}
	return Snapshot{Known: known, Hashes: hashes}, nil
}

// Retire moves the bot's memory folder to deleted/<id>-<time>/ in the home. Shared memory stays.
// It does nothing when the bot has no memory folder.
func (m *Memory) Retire(botID int64, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	src := m.own(botID)
	if _, err := os.Stat(src); errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return fmt.Errorf("find bot memory: %w", err)
	}
	dst := filepath.Join(m.home, "deleted", fmt.Sprintf("%d-%s", botID, at.UTC().Format("20060102T150405Z")))
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return fmt.Errorf("create deleted folder: %w", err)
	}
	if err := os.Rename(src, dst); err != nil {
		return fmt.Errorf("move bot memory: %w", err)
	}
	// The bot's folder is empty now; a failure leaves it empty, which nothing minds.
	_ = os.Remove(filepath.Dir(src))
	return nil
}

func (m *Memory) remember(botID int64, zone string, in json.RawMessage, saved *string) protocol.CallToolResult {
	var a struct {
		File string `json:"file"`
		Line string `json:"line"`
	}
	if err := json.Unmarshal(in, &a); err != nil {
		return fail("bad input: " + err.Error())
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return fail("time zone: " + err.Error())
	}
	path, base, ok := m.file(botID, a.File)
	if !ok {
		return refused(a.File)
	}
	body, err := readFile(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		body = "# " + strings.TrimSuffix(base, ".md") + "\n"
	case err != nil:
		return fail(err.Error())
	}
	entry := "- " + time.Now().In(loc).Format(time.DateOnly) + ": " + strings.TrimPrefix(a.Line, "- ")
	// A line already there is a retried run's: nothing is added.
	if !strings.Contains("\n"+body, "\n"+entry+"\n") {
		if !strings.HasSuffix(body, "\n") {
			body += "\n"
		}
		if err := write(path, body+entry+"\n"); err != nil {
			return fail(err.Error())
		}
		*saved = base
	}
	return text("saved to " + base + "." + _unseen)
}

func (m *Memory) edit(botID int64, in json.RawMessage, saved *string) protocol.CallToolResult {
	var a struct {
		File string `json:"file"`
		Old  string `json:"old"`
		New  string `json:"new"`
	}
	if err := json.Unmarshal(in, &a); err != nil {
		return fail("bad input: " + err.Error())
	}
	path, base, ok := m.file(botID, a.File)
	if !ok {
		return refused(a.File)
	}
	body, err := readFile(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return fail("no memory file " + base)
	case err != nil:
		return fail(err.Error())
	}
	count := 0
	if a.Old != "" {
		count = strings.Count(body, a.Old)
	}
	if count != 1 {
		return fail(fmt.Sprintf(`"old" matched %d times; it must match exactly once`, count))
	}
	body = _blankLines.ReplaceAllString(strings.Replace(body, a.Old, a.New, 1), "\n")
	if err := write(path, body); err != nil {
		return fail(err.Error())
	}
	*saved = base
	return text("updated " + base + "." + _unseen)
}

func (m *Memory) read(botID int64, in json.RawMessage) protocol.CallToolResult {
	var a struct {
		File   string  `json:"file"`
		Query  string  `json:"query"`
		Cursor *string `json:"cursor"`
	}
	if err := json.Unmarshal(in, &a); err != nil {
		return fail("bad input: " + err.Error())
	}
	path, base, ok := m.file(botID, a.File)
	if !ok {
		return refused(a.File)
	}
	body, err := readFile(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return fail("no memory file " + base)
	case err != nil:
		return fail(err.Error())
	}
	if a.Query != "" {
		head, rest, _ := strings.Cut(strings.TrimRightFunc(body, unicode.IsSpace), "\n")
		lines := []string{head}
		for _, l := range strings.Split(rest, "\n") {
			if strings.Contains(strings.ToLower(l), strings.ToLower(a.Query)) {
				lines = append(lines, l)
			}
		}
		body = strings.Join(lines, "\n")
	}
	return paged(body, a.Cursor)
}

func (m *Memory) save(botID int64, in json.RawMessage, saved *string) protocol.CallToolResult {
	var a struct {
		About string `json:"about"`
		Text  string `json:"text"`
		ID    string `json:"id"`
	}
	if err := json.Unmarshal(in, &a); err != nil {
		return fail("bad input: " + err.Error())
	}
	ids, err := m.progressIDs(botID)
	if err != nil {
		return fail(err.Error())
	}
	key := a.ID
	switch {
	case key != "" && !slices.Contains(ids, key):
		return fail("no item " + key)
	case key == "":
		top := 0
		for _, id := range ids {
			n, _ := strconv.Atoi(strings.TrimPrefix(id, "p"))
			top = max(top, n)
		}
		key = "p" + strconv.Itoa(top+1)
	}
	body := "# " + strings.Join(strings.Fields(a.About), " ") + "\n" + strings.TrimSpace(a.Text) + "\n"
	path, _ := m.item(botID, key)
	if err := write(path, body); err != nil {
		return fail(err.Error())
	}
	*saved = "progress/" + key + ".md"
	return text("saved as " + key)
}

func (m *Memory) readProgress(botID int64, in json.RawMessage) protocol.CallToolResult {
	var a struct {
		ID     string  `json:"id"`
		Cursor *string `json:"cursor"`
	}
	if err := json.Unmarshal(in, &a); err != nil {
		return fail("bad input: " + err.Error())
	}
	path, ok := m.item(botID, a.ID)
	if !ok {
		return fail("no item " + a.ID)
	}
	body, err := readFile(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return fail("no item " + a.ID)
	case err != nil:
		return fail(err.Error())
	}
	return paged(body, a.Cursor)
}

func (m *Memory) drop(botID int64, in json.RawMessage, saved *string) protocol.CallToolResult {
	var a struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(in, &a); err != nil {
		return fail("bad input: " + err.Error())
	}
	path, ok := m.item(botID, a.ID)
	if !ok {
		return text(a.ID + " is already gone")
	}
	err := os.Remove(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return text(a.ID + " is already gone")
	case err != nil:
		return fail(err.Error())
	}
	*saved = "progress/" + strings.TrimSuffix(a.ID, ".md") + ".md"
	return text("dropped " + a.ID)
}

// known is the inside of a run's <known> block: me.md in full, then one line for each other memory
// file and for each progress item, as the mock-up writes it. The lock is held.
func (m *Memory) known(botID int64) (string, error) {
	names, err := m.fileNames(botID)
	if err != nil {
		return "", err
	}
	me, err := readFile(filepath.Join(m.shared(), "me.md"))
	if err != nil {
		return "", fmt.Errorf("read me.md: %w", err)
	}
	var files []string
	for _, name := range names {
		if name == "me.md" {
			continue
		}
		path, _, _ := m.file(botID, name)
		about, err := firstLine(path)
		if err != nil {
			return "", err
		}
		files = append(files, "- "+name+": "+about)
	}
	known := "<file name=\"me.md\">\n" + strings.TrimSpace(me) + "\n</file>"
	if len(files) > 0 {
		known += "\nMemory files (read with read_memory):\n" + strings.Join(files, "\n")
	}
	ids, err := m.progressIDs(botID)
	if err != nil {
		return "", err
	}
	if len(ids) == 0 {
		return known, nil
	}
	var items []string
	for _, id := range ids {
		path, _ := m.item(botID, id)
		about, err := firstLine(path)
		if err != nil {
			return "", err
		}
		items = append(items, "- "+id+": "+about)
	}
	return known + "\n<progress>\nUnfinished work, one item each (read one with read_progress before " +
		"acting on it):\n" + strings.Join(items, "\n") + "\n</progress>", nil
}

// hashes is the SHA-256 of every memory file the bot has and every progress item. The lock is held.
func (m *Memory) hashes(botID int64) (map[string]string, error) {
	names, err := m.fileNames(botID)
	if err != nil {
		return nil, err
	}
	ids, err := m.progressIDs(botID)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(names)+len(ids))
	for _, name := range names {
		path, _, _ := m.file(botID, name)
		body, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", name, err)
		}
		out[name] = fmt.Sprintf("%x", sha256.Sum256(body))
	}
	for _, id := range ids {
		path, _ := m.item(botID, id)
		body, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read progress %s: %w", id, err)
		}
		out["progress/"+id+".md"] = fmt.Sprintf("%x", sha256.Sum256(body))
	}
	return out, nil
}

// ensure makes the bot's folders and any starter file that is missing.
func (m *Memory) ensure(botID int64) error {
	for _, s := range _starter {
		path, _, _ := m.file(botID, s.file)
		if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
			if err := write(path, s.first); err != nil {
				return err
			}
		} else if err != nil {
			return fmt.Errorf("find %s: %w", s.file, err)
		}
	}
	return nil
}

// file is the path and stored name of a memory file as the model named it: ".md" is added when it
// is missing, and me.md and people.md go to the shared folder whatever their case. ok is false for
// anything but a plain file name, so nothing outside the memory folders is reached.
func (m *Memory) file(botID int64, name string) (path, base string, ok bool) {
	if !isLeaf(name) {
		return "", "", false
	}
	base = name
	if !strings.HasSuffix(strings.ToLower(base), ".md") {
		base += ".md"
	}
	if lower := strings.ToLower(base); slices.Contains(_shared, lower) {
		return filepath.Join(m.shared(), lower), lower, true
	}
	return filepath.Join(m.own(botID), base), base, true
}

// fileNames lists the memory files the bot has, shared ones too, sorted.
func (m *Memory) fileNames(botID int64) ([]string, error) {
	var names []string
	for _, dir := range []string{m.shared(), m.own(botID)} {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return nil, fmt.Errorf("list memory: %w", err)
		}
		for _, e := range entries {
			isShared := slices.Contains(_shared, strings.ToLower(e.Name()))
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".md") && isShared == (dir == m.shared()) {
				names = append(names, e.Name())
			}
		}
	}
	slices.Sort(names)
	return names, nil
}

func (m *Memory) progressIDs(botID int64) ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(m.own(botID), "progress"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("list progress: %w", err)
	}
	var ids []string
	for _, e := range entries {
		if id, ok := strings.CutSuffix(e.Name(), ".md"); ok && !e.IsDir() {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

// item is the path of a progress item. ok is false for an id that isn't a plain name.
func (m *Memory) item(botID int64, id string) (path string, ok bool) {
	if !isLeaf(id) {
		return "", false
	}
	return filepath.Join(m.own(botID), "progress", strings.TrimSuffix(id, ".md")+".md"), true
}

func (m *Memory) shared() string { return filepath.Join(m.home, "memory") }

func (m *Memory) own(botID int64) string {
	return filepath.Join(m.home, "bots", strconv.FormatInt(botID, 10), "memory")
}

// isLeaf is true for a plain file name: no folders, no "..".
func isLeaf(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, `/\`)
}

func firstLine(path string) (string, error) {
	body, err := readFile(path)
	if err != nil {
		return "", err
	}
	first, _, _ := strings.Cut(body, "\n")
	return _heading.ReplaceAllString(first, ""), nil
}

func readFile(path string) (string, error) {
	b, err := os.ReadFile(path)
	return string(b), err
}

// write replaces the file through a temp file and a rename, so a reader never sees half a file.
func write(path, body string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create folder: %w", err)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(body), 0o600); err != nil {
		return fmt.Errorf("write %s: %w", filepath.Base(path), err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("replace %s: %w", filepath.Base(path), err)
	}
	return nil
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

func refused(name string) protocol.CallToolResult {
	return fail(fmt.Sprintf("%q is not a memory file: give a file name from the index, not a path", name))
}
