package skills

import (
	"cmp"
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

	"reefbot/protocol"
)

// Server is the in-process server of the skill tools and SetSkill the tool the gate treats apart:
// after an outside read it makes a card.
const (
	Server   = "skills"
	SetSkill = "mcp__skills__set_skill"
)

const (
	_pageChars = 16_000
	_more      = "More follows: call this tool again with `cursor` set to next_cursor to read the " +
		"rest.\n"
)

var _digits = regexp.MustCompile(`^\d+$`)

// Servers is the tools of every run. read_skill is the mock-up's, word for word, and its schema
// stays literal JSON so its key order reaches the model unchanged. The tools never change with the
// skills there are: a skill is listed in `<skills>`, which is in the first message, not here.
func Servers(owner string) []protocol.Server {
	return []protocol.Server{{Name: Server, Tools: []protocol.Tool{{
		Name: "read_skill",
		Description: "Read one of the owner's skills listed in <skills>: its SKILL.md, or with `file` " +
			"another file in the skill's folder. Read it before doing the task it covers.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"name":{"type":"string"},` +
			`"file":{"description":"a file in the skill's folder that SKILL.md names; default SKILL.md",` +
			`"type":"string"},"cursor":{"description":"next_cursor from the previous page, to read the rest",` +
			`"type":"string"}},"required":["name"],"$schema":"http://json-schema.org/draft-07/schema#"}`),
	}, {
		Name: "set_skill",
		Description: "Save one of " + owner + "'s skills: their own way of doing a task, which you read " +
			"before doing it. Only when " + owner + " asks for a skill or a change to one. First ask what " +
			"you need, one question at a time and at most four, skipping what they already said: what the " +
			"task is, when it applies, the steps or format they want, and an example of a good result. If " +
			"they already told you everything, draft straight away. Then show the draft and end your turn: " +
			"call this only in a later turn, after they agree to that draft. Give the whole skill each call; an existing name (<skills> lists " +
			"them) changes that skill. Write the text as short steps for yourself, with an example. After " +
			"you have read outside content in this session, it shows " + owner + " a card and returns " +
			`"not saved yet": the skill is saved only if they approve it, after your turn. They see the ` +
			`card, so don't describe it. Don't retry, and don't say it is saved. Otherwise it returns ` +
			`"Saved.": the skill is saved and there is no card, so say ` +
			"it is saved.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"name":{"type":"string",` +
			`"description":"1-64 lowercase letters, digits and hyphens, no hyphen at either end or two ` +
			`in a row, e.g. writing-status-updates; an existing name changes that skill"},` +
			`"description":{"type":"string","description":"in the third person: what it does and when ` +
			`to use it, e.g. Writes the owner's weekly status update. Use when asked for a status or ` +
			`weekly update."},"text":{"type":"string","description":"the steps, in markdown, under ` +
			`8,000 characters"}},"required":["name","description","text"],` +
			`"$schema":"http://json-schema.org/draft-07/schema#"}`),
	}}}}
}

// Call runs one call of the skills server's tools for the bot. saved is the skill the call wrote,
// "" when it wrote none.
func (s *Skills) Call(botID int64, owner string, p protocol.CallToolParams) (res protocol.CallToolResult,
	saved string) {
	switch p.Tool {
	case "read_skill":
		return s.read(botID, owner, p.Input), ""
	case "set_skill":
		return s.set(botID, p.Input)
	}
	return fail("no tool " + p.Server + "." + p.Tool), ""
}

func (s *Skills) read(botID int64, owner string, input json.RawMessage) protocol.CallToolResult {
	var a struct {
		Name   string  `json:"name"`
		File   string  `json:"file"`
		Cursor *string `json:"cursor"`
	}
	if err := json.Unmarshal(input, &a); err != nil {
		return fail("bad input: " + err.Error())
	}
	have, err := s.names(botID)
	if err != nil {
		return fail(s.broke("list", "skills", err))
	}
	if !slices.Contains(have, a.Name) {
		return fail(noSkill(a.Name, have))
	}
	file := cmp.Or(a.File, _file)
	dir, err := filepath.EvalSymlinks(s.dir(botID, a.Name))
	if err != nil {
		return fail(s.broke("open", a.Name, err))
	}
	path := file
	if !filepath.IsAbs(path) {
		path = filepath.Join(dir, file)
	}
	resolved := path
	if r, err := filepath.EvalSymlinks(path); err == nil {
		resolved = r
	}
	if rel, err := filepath.Rel(dir, resolved); err != nil || rel == ".." ||
		strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return fail(file + " is outside the folder of skill " + a.Name)
	}
	if info, err := os.Stat(resolved); err != nil || !info.Mode().IsRegular() {
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fail(s.broke("read", a.Name, err))
		}
		return fail("no file " + file + " in skill " + a.Name)
	}
	body, err := os.ReadFile(resolved)
	if err != nil {
		return fail(s.broke("read", a.Name, err))
	}
	return paged(Lead(owner)+"\n\n"+string(body), a.Cursor)
}

func (s *Skills) set(botID int64, input json.RawMessage) (protocol.CallToolResult, string) {
	sk := Parse(input)
	changed, err := s.Save(botID, sk)
	var refusal Refusal
	switch {
	case errors.As(err, &refusal):
		return fail(string(refusal)), ""
	case err != nil:
		return fail(s.broke("save", sk.Name, err)), ""
	case changed:
		return text("Saved."), sk.Name
	}
	return text("Saved."), ""
}

// paged is body as the result of a read: one page, cut on a line end (a line longer than a page is
// cut at the page size), with a paging line after it. A body that fits one page is returned as it
// is. The cursor is a character offset as a string.
func paged(body string, cursor *string) protocol.CallToolResult {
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
		return text(body)
	}
	var b strings.Builder
	b.WriteString(page)
	if !strings.HasSuffix(page, "\n") {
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

func text(s string) protocol.CallToolResult {
	return protocol.CallToolResult{Content: []protocol.TextContent{{Type: "text", Text: s}}}
}

func fail(s string) protocol.CallToolResult {
	r := text(s)
	r.IsError = true
	return r
}
