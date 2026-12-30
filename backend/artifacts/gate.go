package artifacts

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"reefbot/api"
	"reefbot/protocol"
)

// _maxWrite is the most a Write's content or an Edit's new_string may hold, in bytes: about 2k tokens,
// a small part of the 35,000-token growth a session may reach.
const _maxWrite = 8 * 1024

// Tools are the built-in tools a bot gets for its artifacts.
func Tools() []string { return []string{"Read", "Edit", "Write", "Glob"} }

// Gate answers a call of one of Tools with Check. ok is false for any other tool.
func (a *Artifacts) Gate(botID int64, p protocol.CanUseToolParams) (res protocol.CanUseToolResult, ok bool) {
	if !slices.Contains(Tools(), p.ToolName) {
		return protocol.CanUseToolResult{}, false
	}
	if why := a.Check(botID, p.ToolName, p.Input); why != "" {
		return protocol.CanUseToolResult{Behavior: "deny", Message: why}, true
	}
	return protocol.CanUseToolResult{Behavior: "allow"}, true
}

// Check is "" when a call of one of Tools is allowed, else what the model is told. Allowed is a file
// directly in the bot's folder, or Glob given the folder itself as its path; a .view.json there is
// written only as a page Reef can draw in full. Claude Code allows some calls on its own, so the gate
// never sees them (a Read or Glob in its working folder, any call in its project folder): a hook asks
// Check for those too.
func (a *Artifacts) Check(botID int64, tool string, input json.RawMessage) string {
	var in struct {
		FilePath   string `json:"file_path"`
		Path       string `json:"path"`
		Pattern    string `json:"pattern"`
		Content    string `json:"content"`
		NewString  string `json:"new_string"`
		OldString  string `json:"old_string"`
		ReplaceAll bool   `json:"replace_all"`
	}
	_ = json.Unmarshal(input, &in) // an input that doesn't decode names no path, which is denied
	deny := "Only your artifacts folder: " + a.Dir(botID)
	if err := a.Ensure(botID); err != nil {
		return deny
	}
	if tool == "Glob" {
		name, inside := a.target(botID, in.Path)
		if !inside || name != "" || filepath.IsAbs(in.Pattern) || slices.Contains(strings.Split(in.Pattern, "/"), "..") {
			return deny + ". Pass it as path."
		}
		return ""
	}
	name, inside := a.target(botID, in.FilePath)
	switch {
	case !inside || name == "":
		return deny
	case tool == "Read":
		return ""
	case (len(in.Content) > _maxWrite || len(in.NewString) > _maxWrite) && Kind(name) == "view":
		return "Too big for one go: write a smaller page, then add to it with Edit." // a research job can't make one
	case len(in.Content) > _maxWrite || len(in.NewString) > _maxWrite:
		return "Too big for chat: start a job to make it."
	case Kind(name) == "html" || Kind(name) == "svg":
		return "You can't write .html or .svg. Write <name>.view.json for Reef to draw; a page that needs its " +
			"own code comes from a coding job."
	case SafeName(name) != name:
		return "A file name may hold only letters, digits, - _ . and spaces, and not start with . : or -, up to " +
			strconv.Itoa(_maxName) + " bytes."
	case Kind(name) != "view":
		return ""
	}
	page := in.Content
	if tool == "Edit" {
		old, _ := a.Content(botID, name, "") // no file yet is an empty one
		n := strings.Count(string(old), in.OldString)
		switch {
		case n == 0: // Claude Code matches quotes and CRLF loosely, so its Edit could still go ahead unchecked
			return "old_string is not in the file exactly as written: Read it and copy the text."
		case n > 1 && !in.ReplaceAll: // its Edit refuses this
			return ""
		}
		page = strings.ReplaceAll(string(old), in.OldString, in.NewString)
	}
	view := ParseView([]byte(page))
	faults := badBlocks(view.Blocks)
	if view.Why != "" {
		faults = []string{view.Why}
	}
	if len(faults) == 0 {
		return ""
	}
	return "Reef can't draw this page, so it was not saved:\n" + strings.Join(faults, "\n")
}

// badBlocks is why of each block that can't be drawn, those in rows too.
func badBlocks(blocks []api.ViewBlock) []string {
	var out []string
	for _, b := range blocks {
		if b.Why != "" {
			out = append(out, b.Why)
		}
		out = append(out, badBlocks(b.Blocks)...)
	}
	return out
}

// target is where path points once symlinks are followed: the bot's folder itself (name "") or a file
// directly in it. ok is false for anywhere else, for a path that is not absolute, a file whose name
// starts with a dot (so no .git), and a symlink that leaves the folder, whether it points at
// something or nothing yet.
func (a *Artifacts) target(botID int64, path string) (name string, ok bool) {
	if !filepath.IsAbs(path) {
		return "", false
	}
	folder, err := filepath.EvalSymlinks(a.Dir(botID))
	if err != nil {
		return "", false
	}
	resolved, err := Resolve(filepath.Clean(path))
	switch {
	case err != nil:
		return "", false
	case resolved == folder:
		return "", true
	case filepath.Dir(resolved) == folder && !hidden(filepath.Base(resolved)):
		return realName(folder, filepath.Base(resolved)), true
	}
	return "", false
}

// realName is the name the folder has for the file name names: name itself when it is an entry, else
// the entry that is the same file (REPORT.md for report.md on a volume that ignores case), as git
// reads paths literally. name when no such file exists.
func realName(dir, name string) string {
	want, err := os.Lstat(filepath.Join(dir, name))
	if err != nil {
		return name
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return name
	}
	if slices.ContainsFunc(entries, func(e os.DirEntry) bool { return e.Name() == name }) {
		return name
	}
	for _, e := range entries {
		if info, err := e.Info(); err == nil && os.SameFile(want, info) {
			return e.Name()
		}
	}
	return name
}

// _maxName is the longest file name of an artifact, in bytes.
const _maxName = 100

// SafeName is name with each character other than a letter, a digit, - _ . or a space made a dash,
// none of . : - at its start, cut to _maxName bytes with its extension kept, and "file" for nothing
// else. A safe name comes back as it was.
func SafeName(name string) string {
	name = strings.TrimLeft(strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune("-_. ", r) {
			return r
		}
		return '-'
	}, name), ".:-")
	if len(name) > _maxName {
		ext := filepath.Ext(name)
		switch {
		case Kind(name) == "view":
			ext = name[len(name)-len(".view.json"):]
		case len(ext) > 16:
			ext = ""
		}
		name = strings.ToValidUTF8(strings.TrimSuffix(name, ext)[:_maxName-len(ext)], "") + ext
	}
	if name == "" {
		return "file"
	}
	return name
}

// Resolve is path with its symlinks followed. What doesn't exist yet is kept as it is, under its
// nearest parent that does; a symlink pointing at nothing is an error, since writing to it would
// make the file where it points.
func Resolve(path string) (string, error) {
	resolved, err := filepath.EvalSymlinks(path)
	if err == nil || !errors.Is(err, fs.ErrNotExist) {
		return resolved, err
	}
	if _, lerr := os.Lstat(path); lerr == nil {
		return "", err
	}
	parent, err := Resolve(filepath.Dir(path))
	if err != nil {
		return "", err
	}
	return filepath.Join(parent, filepath.Base(path)), nil
}
