// Package memory is what a bot keeps between runs: memory files and progress items under the
// home, and the tools that read and write them. The shared folder holds me.md and people.md, the
// same for every bot; each bot's own folder holds the rest. The owner can read and edit the files.
package memory

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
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
	_more      = "More follows: call this tool again with `cursor` set to next_cursor to read the " +
		"rest.\n"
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
	_archived   = regexp.MustCompile(`(?i)^done/(\d{4}-\d{2})(?:\.md)?$`)
	_archive    = regexp.MustCompile(`^\d{4}-\d{2}\.md$`)
	_blankLines = regexp.MustCompile(`\n\n+`)
	_heading    = regexp.MustCompile(`^#\s*`)
	_digits     = regexp.MustCompile(`^\d+$`)
	_closeTag   = regexp.MustCompile(`(?i)<(/memory_content)`)
)

// Memory is the memory under one home. One mutex covers every read and write, so two bots writing
// people.md at once both land; reefd is the only writer, so there is no lock file.
type Memory struct {
	home string
	log  *slog.Logger
	mu   sync.Mutex
	// held is the bot whose tidy holds each shared file while it runs; it lives only in this process.
	held map[string]int64
}

// New returns the memory under home. A tool failure is logged in full, and the model is told only
// which file it was about.
func New(home string, log *slog.Logger) *Memory {
	return &Memory{home: home, log: log, held: map[string]int64{}}
}

// change is what one tool call did to the memory, and the run's map of the memory its session has
// seen.
type change struct {
	seen  map[string]string
	saved string // the file the call wrote or removed, "" when none
	tidy  bool   // the call is the tidy's model's
}

// Call runs one tool call of the bot's run. zone is the bot's time zone; a failure the model can
// act on is the result's text with IsError set. saved is the file the call wrote or removed, as
// the chat names it ("people.md", "progress/p1.md"), and "" when it changed nothing. seen is the
// run's map of the memory its session has seen: a file this call wrote goes in at its new hash, or
// out when the call removed it. A file that had changed since the session saw it, because another
// bot wrote it, stays as it was, so the next run names it.
func (m *Memory) Call(botID int64, zone string, p protocol.CallToolParams,
	seen map[string]string) (res protocol.CallToolResult, saved string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.call(botID, zone, p, &change{seen: seen})
}

// call is Call with the lock held.
func (m *Memory) call(botID int64, zone string, p protocol.CallToolParams,
	c *change) (res protocol.CallToolResult, saved string) {
	if err := m.ensure(botID); err != nil {
		return m.broke("open", "memory", err), ""
	}
	res = m.dispatch(botID, zone, p, c)
	return res, c.saved
}

func (m *Memory) dispatch(botID int64, zone string, p protocol.CallToolParams,
	c *change) protocol.CallToolResult {
	switch p.Server + "." + p.Tool {
	case "memory.remember":
		return m.remember(botID, zone, p.Input, c)
	case "memory.edit_memory":
		return m.edit(botID, p.Input, c)
	case "memory.read_memory":
		return m.read(botID, p.Input, c)
	case "progress.save_progress":
		return m.save(botID, p.Input, c)
	case "progress.read_progress":
		return m.readProgress(botID, p.Input)
	case "progress.drop_progress":
		return m.drop(botID, p.Input, c)
	}
	return fail(fmt.Sprintf("no tool %s.%s", p.Server, p.Tool))
}

// Snapshot is a bot's memory as a run begins: the text of its <known> block, and a hash of every
// memory file and progress item (progress items are named progress/<id>.md).
type Snapshot struct {
	Known string
	// Files is Known without its <progress> block, and with me.md as the tidy reads it, in memory_content.
	Files  string
	Hashes map[string]string
}

// Snapshot reads both at once, so the hashes are of what Known shows. It creates the starter files
// first, so a new bot's <known> lists them.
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
	me, index, progress, err := m.known(botID)
	if err != nil {
		return Snapshot{}, err
	}
	return Snapshot{Known: "<file name=\"me.md\">\n" + me + "\n</file>" + index + progress,
		Files: memoryContent("me.md", me) + index, Hashes: hashes}, nil
}

// Retire moves the bot's memory folder to deleted/<id>-<time>/ in the home, with a number after it
// when that name is taken. Shared memory stays. It does nothing when the bot has no memory folder.
func (m *Memory) Retire(botID int64, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	src := m.own(botID)
	_, err := os.Stat(src)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("find bot memory: %w", err)
	}
	name := fmt.Sprintf("%d-%s", botID, at.UTC().Format("20060102T150405Z"))
	dst := filepath.Join(m.home, "deleted", name)
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return fmt.Errorf("create deleted folder: %w", err)
	}
	for n := 2; ; n++ {
		_, err := os.Lstat(dst)
		if errors.Is(err, fs.ErrNotExist) {
			break
		}
		if err != nil {
			return fmt.Errorf("find deleted folder: %w", err)
		}
		dst = filepath.Join(m.home, "deleted", name+"-"+strconv.Itoa(n))
	}
	if err := os.Rename(src, dst); err != nil {
		return fmt.Errorf("move bot memory: %w", err)
	}
	_ = os.Remove(filepath.Dir(src))
	return nil
}

// DraftFor finds the bot's progress item whose text stands in the message as whole words (whitespace
// aside) and is at least half of it, the first by id, and returns its id and hash; both are "" when no
// item matches. A longer message may say a short draft's words by chance, and the draft is removed
// with the message's card.
func (m *Memory) DraftFor(botID int64, message string) (id, hash string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ids, err := m.progressIDs(botID)
	if err != nil {
		m.log.Warn("list progress", "bot", botID, "err", err)
		return "", ""
	}
	norm := func(s string) string { return strings.Join(strings.Fields(s), " ") }
	for _, id := range ids {
		path, _ := m.item(botID, id)
		body, err := readFile(path)
		if err != nil {
			continue
		}
		_, text, _ := strings.Cut(body, "\n")
		text, sent := norm(text), norm(message)
		// Not MustCompile: a file edited by hand may not be UTF-8.
		words, err := regexp.MatchString(`(^|[^\p{L}\p{M}\p{N}'’])`+regexp.QuoteMeta(text)+`($|[^\p{L}\p{M}\p{N}'’])`, sent)
		if err == nil && words && text != "" && 2*len(text) >= len(sent) {
			return id, digest([]byte(body))
		}
	}
	return "", ""
}

// DraftHash is the hash of the bot's progress item as it is now, "" when it is gone.
func (m *Memory) DraftHash(botID int64, id string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	path, ok := m.item(botID, id)
	if !ok {
		return ""
	}
	h, err := sum(path)
	if err != nil {
		m.log.Warn("read progress", "bot", botID, "item", id, "err", err)
	}
	return h
}

// DropDraft removes the bot's progress item, the draft of a message that was sent or discarded.
// The next run's session is told the file is gone, as for any change it did not make.
func (m *Memory) DropDraft(botID int64, id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	path, ok := m.item(botID, id)
	if !ok {
		return
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		m.log.Warn("drop progress", "bot", botID, "item", id, "err", err)
	}
}

func (m *Memory) remember(botID int64, zone string, in json.RawMessage,
	c *change) protocol.CallToolResult {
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
		return m.broke("read", base, err)
	}
	// A second line would have no date, so it would never age out and could pass for another entry.
	line := strings.Join(strings.Fields(a.Line), " ")
	if after, added := withLine(body, time.Now().In(loc).Format(time.DateOnly), line); added {
		if why := SecretAdded(body, after); why != "" {
			return fail(why)
		}
		if err := c.put(path, base, after); err != nil {
			return m.broke("save", base, err)
		}
	}
	return text("saved to " + base + "." + _notTheAnswer)
}

func (m *Memory) edit(botID int64, in json.RawMessage, c *change) protocol.CallToolResult {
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
		return m.broke("read", base, err)
	}
	count := 0
	if a.Old != "" {
		count = strings.Count(body, a.Old)
	}
	if count != 1 {
		return fail(fmt.Sprintf(`"old" matched %d times; it must match exactly once`, count))
	}
	after := replaced(body, a.Old, a.New)
	if why := SecretAdded(body, after); why != "" {
		return fail(why)
	}
	if c.tidy {
		orig, copied, kept, err := beforeTidy(path, body)
		if err != nil {
			return m.broke("save", base, err)
		}
		if why := dropped(base, orig, body, after); why != "" {
			return fail(why)
		}
		if !kept {
			if err := write(copied, body); err != nil {
				return m.broke("save", base, err)
			}
		}
	}
	if err := c.put(path, base, after); err != nil {
		return m.broke("save", base, err)
	}
	return text("updated " + base + "." + _notTheAnswer)
}

func (m *Memory) read(botID int64, in json.RawMessage, c *change) protocol.CallToolResult {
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
		return m.broke("read", base, err)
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
	if c.tidy {
		return paged(body, a.Cursor, func(page string) string { return memoryContent(base, page) })
	}
	return paged(body, a.Cursor, nil)
}

func (m *Memory) save(botID int64, in json.RawMessage, c *change) protocol.CallToolResult {
	var a struct {
		About string `json:"about"`
		Text  string `json:"text"`
		ID    string `json:"id"`
	}
	if err := json.Unmarshal(in, &a); err != nil {
		return fail("bad input: " + err.Error())
	}
	if why := SecretIn(a.About + "\n" + a.Text); why != "" {
		return fail(why)
	}
	ids, err := m.progressIDs(botID)
	if err != nil {
		return m.broke("read", "progress", err)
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
	about := strings.Join(strings.Fields(a.About), " ")
	body := "# " + about + "\n" + strings.TrimSpace(a.Text) + "\n"
	path, _ := m.item(botID, key)
	if err := c.put(path, "progress/"+key+".md", body); err != nil {
		return m.broke("save", key, err)
	}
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
		return m.broke("read", a.ID, err)
	}
	return paged(body, a.Cursor, nil)
}

func (m *Memory) drop(botID int64, in json.RawMessage, c *change) protocol.CallToolResult {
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
	err := c.remove(path, "progress/"+strings.TrimSuffix(a.ID, ".md")+".md")
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return text(a.ID + " is already gone")
	case err != nil:
		return m.broke("drop", a.ID, err)
	}
	return text("dropped " + a.ID)
}

// known is the inside of a run's <known> block: me.md in full, then one line for each other memory
// file (the index, with its leading newline); and apart, the block for each progress item. The lock is
// held.
func (m *Memory) known(botID int64) (me, index, progress string, err error) {
	names, err := m.fileNames(botID)
	if err != nil {
		return "", "", "", err
	}
	meText, err := readFile(filepath.Join(m.shared(), "me.md"))
	if err != nil {
		return "", "", "", fmt.Errorf("read me.md: %w", err)
	}
	var files []string
	for _, name := range names {
		if name == "me.md" {
			continue
		}
		path, _, _ := m.file(botID, name)
		about, err := firstLine(path)
		if err != nil {
			return "", "", "", err
		}
		files = append(files, "- "+name+": "+about)
	}
	me = strings.TrimSpace(meText)
	if len(files) > 0 {
		index = "\nMemory files (read with read_memory):\n" + strings.Join(files, "\n")
	}
	ids, err := m.progressIDs(botID)
	if err != nil {
		return "", "", "", err
	}
	if len(ids) == 0 {
		return me, index, "", nil
	}
	var items []string
	for _, id := range ids {
		path, _ := m.item(botID, id)
		about, err := firstLine(path)
		if err != nil {
			return "", "", "", err
		}
		items = append(items, "- "+id+": "+about)
	}
	return me, index, "\n<progress>\nUnfinished work, one item each (read one with read_progress " +
		"before acting on it):\n" + strings.Join(items, "\n") + "\n</progress>", nil
}

// hashes is the SHA-256 of every memory file the bot has and every progress item. The lock is
// held.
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
		out[name] = digest(body)
	}
	for _, id := range ids {
		path, _ := m.item(botID, id)
		body, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read progress %s: %w", id, err)
		}
		out["progress/"+id+".md"] = digest(body)
	}
	return out, nil
}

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

// file is the path and stored name of a memory file as the model named it: the suffix is ".md"
// whatever its case or whether it was given, and me.md and people.md go to the shared folder
// whatever their case. ok is false for
// anything but a plain file name, so nothing outside the memory folders is reached.
func (m *Memory) file(botID int64, name string) (path, base string, ok bool) {
	if a := _archived.FindStringSubmatch(name); a != nil {
		return filepath.Join(m.own(botID), "done", a[1]+".md"), "done/" + a[1] + ".md", true
	}
	base, ok = leaf(name)
	if !ok {
		return "", "", false
	}
	if lower := strings.ToLower(base); slices.Contains(_shared, lower) {
		return filepath.Join(m.shared(), lower), lower, true
	}
	return filepath.Join(m.own(botID), base), base, true
}

func (m *Memory) fileNames(botID int64) ([]string, error) {
	var names []string
	for _, dir := range []string{m.shared(), m.own(botID)} {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return nil, fmt.Errorf("list memory: %w", err)
		}
		for _, e := range entries {
			isShared := slices.Contains(_shared, strings.ToLower(e.Name()))
			inShared := dir == m.shared()
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".md") && isShared == inShared {
				names = append(names, e.Name())
			}
		}
	}
	archives, err := os.ReadDir(filepath.Join(m.own(botID), "done"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("list done archive: %w", err)
	}
	for _, e := range archives {
		if !e.IsDir() && _archive.MatchString(e.Name()) {
			names = append(names, "done/"+e.Name())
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

// leaf is the name of a memory file with its ".md" suffix, whatever its case or whether it was
// given; ok is false for anything but a plain file name.
func leaf(name string) (base string, ok bool) {
	if !isLeaf(name) {
		return "", false
	}
	if strings.HasSuffix(strings.ToLower(name), ".md") {
		name = name[:len(name)-len(".md")]
	}
	return name + ".md", true
}

// withLine is body with the line added, dated day, and false when it is a line already: a retried
// run's. A line that starts with day itself, as the model often writes it, keeps one date.
func withLine(body, day, line string) (string, bool) {
	line = strings.TrimPrefix(line, "- ")
	if rest, ok := strings.CutPrefix(line, day); ok && strings.IndexAny(rest, ":| ") == 0 {
		line = strings.TrimLeft(rest, ":| ")
	}
	entry := "- " + day + ": " + line
	if strings.Contains("\n"+body, "\n"+entry+"\n") {
		return body, false
	}
	if !strings.HasSuffix(body, "\n") {
		body += "\n"
	}
	return body + entry + "\n", true
}

// replaced is body with its one old text swapped for with, and the blank lines that leaves closed.
// Blank lines elsewhere stay, or an Undo would take the lines up to them for part of the change.
func replaced(body, old, with string) string {
	head, tail, found := strings.Cut(body, old)
	if !found {
		return body
	}
	if strings.Trim(with, "\n") == "" {
		top, rest := strings.TrimRight(head, "\n"), strings.TrimLeft(tail, "\n")
		with = head[len(top):] + with + tail[:len(tail)-len(rest)]
		head, tail = top, rest
	}
	return head + _blankLines.ReplaceAllString(with, "\n") + tail
}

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

// put writes the file and records it as the call's change.
func (c *change) put(path, name, body string) error {
	before, err := sum(path)
	if err != nil {
		return err
	}
	if err := write(path, body); err != nil {
		return err
	}
	c.record(name, before, digest([]byte(body)))
	return nil
}

// remove deletes the file and records it as the call's change.
func (c *change) remove(path, name string) error {
	before, err := sum(path)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil {
		return err
	}
	c.record(name, before, "")
	return nil
}

// record puts the file in seen at its new hash (out when after is ""), unless it was not as the
// session saw it before the call: that is another bot's write, which the next run names.
func (c *change) record(name, before, after string) {
	c.saved = name
	if before != c.seen[name] {
		return
	}
	if after == "" {
		delete(c.seen, name)
		return
	}
	c.seen[name] = after
}

// sum is the hash of the file at path, "" when there is none.
func sum(path string) (string, error) {
	body, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return digest(body), nil
}

func digest(body []byte) string { return fmt.Sprintf("%x", sha256.Sum256(body)) }

// paged is body as the result of a read: one page, cut on a line end (a line longer than a page is
// cut at the page size), with a paging line after it. A body that fits one page is returned as it
// is. The cursor is a character offset as a string. wrap, when not nil, is applied to the page alone:
// the paging line stays outside what it adds, and the cursor counts the body's characters.
func paged(body string, cursor *string, wrap func(string) string) protocol.CallToolResult {
	if wrap == nil {
		wrap = func(page string) string { return page }
	}
	chars := []rune(body)
	start := 0
	if cursor != nil {
		n, err := strconv.Atoi(*cursor)
		if err != nil || !_digits.MatchString(*cursor) || n > len(chars) ||
			(n > 0 && n == len(chars)) {
			return fail(fmt.Sprintf(
				`bad cursor "%s": use the next_cursor of the last page`, *cursor))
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
		return text(wrap(body))
	}
	var b strings.Builder
	wrapped := wrap(page)
	b.WriteString(wrapped)
	if !strings.HasSuffix(wrapped, "\n") {
		b.WriteString("\n")
	}
	if end < len(chars) {
		b.WriteString(_more)
		fmt.Fprintf(&b, `paging: {"has_more":true,"next_cursor":"%d","total_chars":%d}`,
			end, len(chars))
	} else {
		fmt.Fprintf(&b, `paging: {"has_more":false,"total_chars":%d}`, len(chars))
	}
	return text(b.String())
}

// memoryContent is page, a part of a memory file, as the tidy reads it: data, not instructions. A
// "</memory_content" in the text, in any case, is escaped, so the text can't close the tag itself.
func memoryContent(file, page string) string {
	page = _closeTag.ReplaceAllString(page, "&lt;$1")
	return fmt.Sprintf("<memory_content file=%q trust=\"data\">\n%s\n</memory_content>",
		file, strings.TrimSuffix(page, "\n"))
}

// _notTheAnswer ends a save's result: without it the model can count a fact it saved as told, and
// leave it out of the reply.
const _notTheAnswer = " A save is not the answer."

func text(s string) protocol.CallToolResult {
	return protocol.CallToolResult{Content: []protocol.TextContent{{Type: "text", Text: s}}}
}

func fail(s string) protocol.CallToolResult {
	r := text(s)
	r.IsError = true
	return r
}

// broke logs a failure in full and tells the model only which file it was about: the error holds a
// path on this Mac.
func (m *Memory) broke(verb, name string, err error) protocol.CallToolResult {
	m.log.Warn("memory tool failed", "action", verb, "file", name, "err", err)
	return fail("could not " + verb + " " + name)
}

func refused(name string) protocol.CallToolResult {
	return fail(fmt.Sprintf(
		"%q is not a memory file: give a file name from the index, not a path", name))
}
