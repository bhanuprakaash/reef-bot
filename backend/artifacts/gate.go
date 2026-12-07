package artifacts

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"reefbot/protocol"
)

// _maxWrite is the most a Write's content or an Edit's new_string may hold, in bytes: about 2k tokens
// of a 40k session.
const _maxWrite = 8 * 1024

// Tools are the built-in tools a bot gets for its artifacts.
func Tools() []string { return []string{"Read", "Edit", "Write", "Glob"} }

// Gate answers a call of one of Tools: allowed only for a file directly in the bot's folder, or for
// Glob in the folder itself, and a Write or Edit of more than 8 KB is denied. ok is false for any
// other tool.
func (a *Artifacts) Gate(botID int64, p protocol.CanUseToolParams) (res protocol.CanUseToolResult, ok bool) {
	if !slices.Contains(Tools(), p.ToolName) {
		return protocol.CanUseToolResult{}, false
	}
	var in struct {
		FilePath  string `json:"file_path"`
		Path      string `json:"path"`
		Pattern   string `json:"pattern"`
		Content   string `json:"content"`
		NewString string `json:"new_string"`
	}
	_ = json.Unmarshal(p.Input, &in) // an input that doesn't decode names no path, which is denied
	deny := protocol.CanUseToolResult{Behavior: "deny", Message: "Only your artifacts folder: " + a.Dir(botID)}
	if err := a.Ensure(botID); err != nil {
		return deny, true
	}
	if p.ToolName == "Glob" {
		name, inside := a.target(botID, in.Path)
		if !inside || name != "" || filepath.IsAbs(in.Pattern) || slices.Contains(strings.Split(in.Pattern, "/"), "..") {
			return deny, true
		}
		return protocol.CanUseToolResult{Behavior: "allow"}, true
	}
	if name, inside := a.target(botID, in.FilePath); !inside || name == "" {
		return deny, true
	}
	if len(in.Content) > _maxWrite || len(in.NewString) > _maxWrite {
		return protocol.CanUseToolResult{Behavior: "deny", Message: "Too big for chat: start a job to make it."}, true
	}
	return protocol.CanUseToolResult{Behavior: "allow"}, true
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
	resolved, err := resolve(filepath.Clean(path))
	switch {
	case err != nil:
		return "", false
	case resolved == folder:
		return "", true
	case filepath.Dir(resolved) == folder && !hidden(filepath.Base(resolved)):
		return filepath.Base(resolved), true
	}
	return "", false
}

// resolve is path with its symlinks followed. What doesn't exist yet is kept as it is, under its
// nearest parent that does; a symlink pointing at nothing is an error, since writing to it would
// make the file where it points.
func resolve(path string) (string, error) {
	resolved, err := filepath.EvalSymlinks(path)
	if err == nil || !errors.Is(err, fs.ErrNotExist) {
		return resolved, err
	}
	if _, lerr := os.Lstat(path); lerr == nil {
		return "", err
	}
	parent, err := resolve(filepath.Dir(path))
	if err != nil {
		return "", err
	}
	return filepath.Join(parent, filepath.Base(path)), nil
}
