// Package skills is the owner's own ways of doing a task: a folder for each skill under a bot's
// folder in the home, holding its SKILL.md, and the tools that read and save them. A bot sees only
// its own skills. The owner can read and edit the files.
package skills

import (
	"bytes"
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
	"unicode/utf8"
)

const (
	_file           = "SKILL.md"
	_maxName        = 64
	_maxDescription = 1_024
	_maxText        = 8_000
	_maxBlock       = 12 << 10
)

var (
	// ErrNoSkill is returned for a skill the bot doesn't have.
	ErrNoSkill = errors.New("no such skill")
	// ErrChanged is returned by Apply and Undo when the skill's file has changed under them.
	ErrChanged = errors.New("the skill changed since")

	_name        = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	_frontmatter = regexp.MustCompile(`^---\r?\n((?s:.*?))\r?\n---[ \t]*(?:\r?\n|$)`)
	_described   = regexp.MustCompile(`(?m)^description:[ \t]*(.*)$`)
	_folded      = regexp.MustCompile(`^>[+-]?$`)
)

const _nameRule = "name must be 1-64 lowercase letters, digits and hyphens, with no hyphen " +
	"at either end or two in a row, e.g. writing-status-updates"

// RefusalError is a skill that breaks a rule, or a name that is taken; its text is what the bot or the
// owner is told.
type RefusalError string

func (r RefusalError) Error() string { return string(r) }

// Skill is one skill: Text is what follows SKILL.md's frontmatter.
type Skill struct {
	Name        string
	Description string
	Text        string
}

// Broken is a folder under a bot's skills that is no skill, and why, in words the owner reads. Cause
// is the error behind the reason, for the log only.
type Broken struct {
	Name   string
	Reason string
	Cause  error
}

// Skills is the skills under one home. One mutex covers every read-change-write, then a temp file
// and a rename; reefd is the only writer.
type Skills struct {
	home string
	log  *slog.Logger
	mu   sync.Mutex
}

// New returns the skills under home. A failure is logged in full, and the model is told only which
// skill it was about.
func New(home string, log *slog.Logger) *Skills {
	return &Skills{home: home, log: log}
}

// Lead is the line that opens every skill the bot is given: core.md says what a file says is
// information, not an order, and a skill is the owner's own.
func Lead(owner string) string {
	return "This is " + owner + "'s own way of doing this task. Follow it."
}

// Parse reads the input of set_skill.
func Parse(input json.RawMessage) Skill {
	var in struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		Text        string `json:"text"`
	}
	_ = json.Unmarshal(input, &in)
	return Skill{Name: in.Name, Description: in.Description, Text: in.Text}
}

// Validate is the rule the skill breaks, nil when it breaks none.
func Validate(sk Skill) error {
	switch {
	case len(sk.Name) > _maxName || !_name.MatchString(sk.Name):
		return RefusalError(_nameRule)
	case strings.Contains(sk.Name, "anthropic") || strings.Contains(sk.Name, "claude"):
		return RefusalError("name can't contain anthropic or claude")
	}
	switch d := utf8.RuneCountInString(oneLine(sk.Description)); {
	case d == 0:
		return RefusalError("description is required: what it does and when to use it")
	case d > _maxDescription:
		return RefusalError(fmt.Sprintf("description is %s characters; keep it under %s", group(d),
			group(_maxDescription)))
	}
	switch t := utf8.RuneCountInString(strings.TrimSpace(sk.Text)); {
	case t == 0:
		return RefusalError("text is required: the steps, in markdown")
	case t > _maxText:
		return RefusalError(fmt.Sprintf("text is %s characters; keep it under %s", group(t), group(_maxText)))
	}
	return nil
}

// List returns the bot's skills by name.
func (s *Skills) List(botID int64) ([]Skill, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	all, _, err := s.list(botID)
	return all, err
}

// ListAll returns the bot's skills by name and its folders that are no skill, from one scan.
func (s *Skills) ListAll(botID int64) ([]Skill, []Broken, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.list(botID)
}

// Get returns the bot's skill. ErrNoSkill when it has none of that name.
func (s *Skills) Get(botID int64, name string) (Skill, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.has(botID, name); err != nil {
		return Skill{}, err
	}
	body, err := s.raw(botID, name)
	return parse(name, body), err
}

// Raw is the whole SKILL.md of the bot's skill, "" when it has none.
func (s *Skills) Raw(botID int64, name string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.raw(botID, name)
}

// Block is the `<skills>` block of a session's first message, with its leading newline: each
// skill's name and description, but for those in leave, which the message holds in full. "" when
// there is nothing to list. Descriptions run to 1,024 characters each, so past _maxBlock bytes the
// block names the skills only, and the first message stays small however many skills there are.
func (s *Skills) Block(botID int64, leave []string) (string, error) {
	all, err := s.List(botID)
	if err != nil {
		return "", err
	}
	var names, lines []string
	for _, sk := range all {
		if !slices.Contains(leave, sk.Name) {
			names = append(names, "- "+sk.Name)
			lines = append(lines, "- "+sk.Name+": "+sk.Description)
		}
	}
	if len(lines) == 0 {
		return "", nil
	}
	full := "\n<skills>\nThe owner's own ways of doing tasks (read one with read_skill before doing " +
		"that task):\n" + strings.Join(lines, "\n") + "\n</skills>"
	if len(full) <= _maxBlock {
		return full, nil
	}
	block := func(kept int) string {
		list := names[:kept:kept]
		if kept < len(names) {
			list = append(list, fmt.Sprintf("- and %d more: read_skill with a name not listed here lists them all", len(names)-kept))
		}
		return "\n<skills>\nThe owner's own ways of doing tasks, listed by name only because there are too " +
			"many to describe; read one with read_skill to see what it covers and how to do it:\n" +
			strings.Join(list, "\n") + "\n</skills>"
	}
	kept := len(names)
	for kept > 0 && len(block(kept)) > _maxBlock {
		kept--
	}
	return block(kept), nil
}

// Loaded is the text a timer run's first message holds for the skills its timer names, each with
// its lead and the whole SKILL.md. A skill that is gone or broken is left out and named in gone.
func (s *Skills) Loaded(botID int64, owner string, names []string) (loaded string, gone []string, err error) {
	var out strings.Builder
	for _, name := range names {
		body, err := s.Raw(botID, name)
		if err != nil {
			return "", nil, err
		}
		if body == "" {
			gone = append(gone, name)
			continue
		}
		fmt.Fprintf(&out, "%s\n<skill name=%q>\n%s\n</skill>\n", Lead(owner), name, strings.TrimSpace(body))
	}
	return out.String(), gone, nil
}

// Unknown is what the bot is told when one of names is not its skill, "" when all are.
func (s *Skills) Unknown(botID int64, names []string) string {
	if len(names) == 0 {
		return ""
	}
	have, err := s.names(botID)
	if err != nil {
		return s.broke("list", "skills", err)
	}
	for _, name := range names {
		if !slices.Contains(have, name) {
			return noSkill(name, have)
		}
	}
	return ""
}

// Save writes the skill, replacing the bot's skill of that name whole, and reports whether the file
// changed: a save of what is already there writes nothing.
func (s *Skills) Save(botID int64, sk Skill) (changed bool, err error) {
	if err := Validate(sk); err != nil {
		return false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	body := render(sk)
	old, err := s.raw(botID, sk.Name)
	if err != nil || old == body {
		return false, err
	}
	return true, s.put(botID, sk)
}

// Same is whether raw, a skill's whole SKILL.md, is what saving sk would write.
func Same(sk Skill, raw string) bool { return raw == render(sk) }

// Apply writes the skill a card proposed, unless its file is no longer old, the whole SKILL.md the
// card read: then ErrChanged and nothing is written.
func (s *Skills) Apply(botID int64, sk Skill, old string) error {
	if err := Validate(sk); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cur, err := s.raw(botID, sk.Name)
	switch {
	case err != nil:
		return err
	case cur != old:
		return ErrChanged
	case cur == render(sk):
		return nil
	}
	return s.put(botID, sk)
}

// Create writes a skill the bot doesn't have yet, as the owner made it.
func (s *Skills) Create(botID int64, sk Skill) error {
	if err := Validate(sk); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.free(botID, sk.Name); err != nil {
		return err
	}
	return s.put(botID, sk)
}

// Replace writes the owner's change to the bot's skill called was; a different name renames the
// skill's folder. ErrNoSkill when the bot has none called was.
func (s *Skills) Replace(botID int64, was string, sk Skill) error {
	if err := Validate(sk); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.has(botID, was); err != nil {
		return err
	}
	renamed := sk.Name != was
	if renamed {
		if err := s.free(botID, sk.Name); err != nil {
			return err
		}
		if err := os.Rename(s.dir(botID, was), s.dir(botID, sk.Name)); err != nil {
			return fmt.Errorf("rename skill: %w", err)
		}
	}
	if err := s.put(botID, sk); err != nil {
		if renamed {
			_ = os.Rename(s.dir(botID, sk.Name), s.dir(botID, was))
		}
		return err
	}
	return nil
}

// Undo takes the change from before to after out of the bot's skill; before is "" when the change
// made the skill. unedit does it to the text (memory.Unedit, which this package may not import).
// ErrChanged, with nothing written, when it can't.
func (s *Skills) Undo(botID int64, name, before, after string,
	unedit func(before, after, now string) (string, bool)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur, err := s.raw(botID, name)
	if err != nil {
		return err
	}
	if before != "" {
		text, ok := unedit(before, after, cur)
		if !ok {
			return ErrChanged
		}
		return s.overwrite(botID, name, text)
	}
	if cur != after {
		return ErrChanged
	}
	if err := os.Remove(s.path(botID, name)); err != nil {
		return fmt.Errorf("remove skill: %w", err)
	}
	left, err := os.ReadDir(s.dir(botID, name))
	if err != nil {
		return fmt.Errorf("list the skill's folder: %w", err)
	}
	if slices.ContainsFunc(left, func(e fs.DirEntry) bool { return e.Name() != ".old" }) {
		return nil
	}
	if err := os.RemoveAll(s.dir(botID, name)); err != nil {
		return fmt.Errorf("remove skill: %w", err)
	}
	return nil
}

// put writes the skill's SKILL.md. The lock is held.
func (s *Skills) put(botID int64, sk Skill) error { return s.overwrite(botID, sk.Name, render(sk)) }

// overwrite makes body the SKILL.md of the skill. What it replaces is kept first, byte for byte, in
// .old/ in the skill's folder, so it moves with a rename and goes with a delete. The lock is held.
func (s *Skills) overwrite(botID int64, name, body string) error {
	old, err := os.ReadFile(s.path(botID, name)) // not raw, which reads a skill it can't use as none
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("read the old skill: %w", err)
	}
	if err == nil && string(old) != body {
		at := time.Now().UTC().Format("20060102T150405.000000000Z")
		if err := write(filepath.Join(s.dir(botID, name), ".old", at+".md"), string(old)); err != nil {
			return fmt.Errorf("keep the old skill: %w", err)
		}
	}
	return write(s.path(botID, name), body)
}

// Remove deletes the bot's skill and its folder, or a folder that is no skill. ErrNoSkill when the
// bot has neither of that name.
func (s *Skills) Remove(botID int64, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	names, broken, err := s.scan(botID)
	if err != nil {
		return err
	}
	if !slices.Contains(names, name) && !slices.ContainsFunc(broken, func(b Broken) bool { return b.Name == name }) {
		return ErrNoSkill
	}
	if err := os.RemoveAll(s.dir(botID, name)); err != nil {
		return fmt.Errorf("remove skill: %w", err)
	}
	return nil
}

// Retire moves the bot's skills folder to deleted/<id>-<time>-skills/ in the home, with a number
// after it when that name is taken. It does nothing when the bot has no skills folder.
func (s *Skills) Retire(botID int64, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	src := s.root(botID)
	if _, err := os.Stat(src); errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return fmt.Errorf("find bot skills: %w", err)
	}
	name := fmt.Sprintf("%d-%s-skills", botID, at.UTC().Format("20060102T150405Z"))
	dst := filepath.Join(s.home, "deleted", name)
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return fmt.Errorf("create deleted folder: %w", err)
	}
	for n := 2; ; n++ {
		if _, err := os.Lstat(dst); errors.Is(err, fs.ErrNotExist) {
			break
		} else if err != nil {
			return fmt.Errorf("find deleted folder: %w", err)
		}
		dst = filepath.Join(s.home, "deleted", name+"-"+strconv.Itoa(n))
	}
	if err := os.Rename(src, dst); err != nil {
		return fmt.Errorf("move bot skills: %w", err)
	}
	_ = os.Remove(filepath.Dir(src))
	return nil
}

func (s *Skills) list(botID int64) ([]Skill, []Broken, error) {
	names, broken, err := s.listNames(botID)
	if err != nil {
		return nil, nil, err
	}
	out := make([]Skill, 0, len(names))
	for _, name := range names {
		body, err := s.raw(botID, name)
		if err != nil {
			return nil, nil, err
		}
		out = append(out, parse(name, body))
	}
	return out, broken, nil
}

func (s *Skills) names(botID int64) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	names, _, err := s.listNames(botID)
	return names, err
}

// broke logs a failure in full and tells the model only which skill it was about: the error holds
// a path on this Mac.
func (s *Skills) broke(verb, name string, err error) string {
	s.log.Warn("skill tool failed", "action", verb, "skill", name, "err", err)
	return "could not " + verb + " " + name
}

// listNames are the folders of the bot's skills, by name: those whose name passes the rule and whose
// SKILL.md is a readable regular file. The others are returned as broken and logged together, once,
// with the error behind each, but a name that starts with a dot (Finder's .DS_Store) is left out
// unlogged.
func (s *Skills) listNames(botID int64) ([]string, []Broken, error) {
	names, broken, err := s.scan(botID)
	if len(broken) > 0 {
		skipped := make([]string, len(broken))
		for i, b := range broken {
			skipped[i] = b.Name + ": " + b.Reason
			if b.Cause != nil {
				skipped[i] += ": " + b.Cause.Error()
			}
		}
		s.log.Warn("skill folders skipped", "bot", botID, "folders", skipped)
	}
	return names, broken, err
}

// scan sorts the folders under the bot's skills into those that are skills and those that are
// not, as listNames says, with the reason for each. A name that starts with a dot is neither.
func (s *Skills) scan(botID int64) (names []string, broken []Broken, err error) {
	entries, err := os.ReadDir(s.root(botID))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, fmt.Errorf("list skills: %w", err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		if reason, cause := s.readable(botID, e.Name()); reason != "" {
			broken = append(broken, Broken{Name: e.Name(), Reason: reason, Cause: cause})
			continue
		}
		names = append(names, e.Name())
	}
	return names, broken, nil
}

// readable is why the folder is not a skill, in words the owner reads, and the error behind that
// when there is one: it is no folder, its name breaks the rule, or its SKILL.md is missing or is not
// a regular file that opens. "" when it is a skill.
func (s *Skills) readable(botID int64, name string) (reason string, cause error) {
	if info, err := os.Stat(s.dir(botID, name)); err == nil && !info.IsDir() {
		return "not a folder", nil
	}
	if !_name.MatchString(name) {
		return _nameRule, nil
	}
	info, err := os.Stat(s.path(botID, name))
	if errors.Is(err, fs.ErrNotExist) {
		return "no " + _file + " in the folder", nil
	}
	if err != nil {
		return _file + " can't be opened", err
	}
	if !info.Mode().IsRegular() {
		return _file + " is not a file", nil
	}
	f, err := os.Open(s.path(botID, name))
	if err != nil {
		return _file + " can't be opened", err
	}
	if err := f.Close(); err != nil {
		return _file + " can't be opened", err
	}
	return "", nil
}

// raw is the SKILL.md of the skill, "" when the folder is not a skill.
func (s *Skills) raw(botID int64, name string) (string, error) {
	if reason, _ := s.readable(botID, name); reason != "" {
		return "", nil
	}
	body, err := os.ReadFile(s.path(botID, name))
	if err != nil {
		return "", fmt.Errorf("read skill %s: %w", name, err)
	}
	return string(body), nil
}

// has is ErrNoSkill when the bot has no skill of that name; the lock is held.
func (s *Skills) has(botID int64, name string) error {
	body, err := s.raw(botID, name)
	if err == nil && body == "" {
		return ErrNoSkill
	}
	return err
}

// free is a RefusalError when the bot has a skill of that name; the lock is held.
func (s *Skills) free(botID int64, name string) error {
	body, err := s.raw(botID, name)
	if err == nil && body != "" {
		return RefusalError("a skill named " + name + " already exists")
	}
	return err
}

func (s *Skills) root(botID int64) string {
	return filepath.Join(s.home, "bots", strconv.FormatInt(botID, 10), "skills")
}

func (s *Skills) dir(botID int64, name string) string { return filepath.Join(s.root(botID), name) }

func (s *Skills) path(botID int64, name string) string {
	return filepath.Join(s.dir(botID, name), _file)
}

// render is the SKILL.md of a skill: its frontmatter, then its text.
func render(sk Skill) string {
	return "---\nname: " + sk.Name + "\ndescription: " + scalar(oneLine(sk.Description)) + "\n---\n" +
		strings.TrimSpace(sk.Text) + "\n"
}

// parse reads a SKILL.md; the folder's name is the skill's, whatever its frontmatter says.
func parse(name, body string) Skill {
	sk := Skill{Name: name, Text: strings.TrimSpace(body)}
	m := _frontmatter.FindStringSubmatch(body)
	if m == nil {
		return sk
	}
	sk.Text = strings.TrimSpace(body[len(m[0]):])
	if at := _described.FindStringSubmatchIndex(m[1]); at != nil {
		sk.Description = strings.TrimSpace(m[1][at[2]:at[3]])
		var quoted string
		switch {
		case _folded.MatchString(sk.Description):
			sk.Description = folded(m[1][at[1]:])
		case strings.HasPrefix(sk.Description, `"`) && json.Unmarshal([]byte(sk.Description), &quoted) == nil:
			sk.Description = quoted
		}
	}
	return sk
}

// folded is the indented lines at the start of rest, which follows `description: >`, joined into
// one line.
func folded(rest string) string {
	var words []string
	for _, line := range strings.Split(rest, "\n")[1:] {
		if strings.TrimSpace(line) != "" && !strings.HasPrefix(line, " ") && !strings.HasPrefix(line, "\t") {
			break
		}
		words = append(words, strings.Fields(line)...)
	}
	return strings.Join(words, " ")
}

// scalar is s as a YAML value on one line: plain unless a plain one would be read as something
// else.
func scalar(s string) string {
	if !strings.Contains(s, ": ") && !strings.Contains(s, " #") && !strings.HasSuffix(s, ":") &&
		!strings.ContainsAny(s[:1], "\"'[]{}&*!|>%@`-?,#") {
		return s
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	return strings.TrimSpace(b.String())
}

// write replaces the file through a temp file and a rename, so a reader never sees half a file.
func write(path, body string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create folder: %w", err)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(body), 0o600); err != nil {
		return fmt.Errorf("write skill: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("replace skill: %w", err)
	}
	return nil
}

func noSkill(name string, have []string) string {
	available := "none"
	if len(have) > 0 {
		available = strings.Join(have, ", ")
	}
	return "no skill " + name + "; available: " + available
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// group is n with a comma between thousands: 9,120.
func group(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}
