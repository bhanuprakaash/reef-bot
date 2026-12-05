package memory

// tab.go is what the Memory tab shows of a bot's own memory: the files that hold what the bot
// keeps for itself, read-only. me.md and people.md are shared, and stay out.

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// ErrNoFile is returned for a name that is not one of the files Files lists.
var ErrNoFile = errors.New("no such memory file")

var _archive = regexp.MustCompile(`^\d{4}-\d{2}\.md$`)

// File is one of the bot's own files as the Memory tab lists it. Name is "loops.md", "done.md",
// "progress/p1.md" or "done/2026-10.md".
type File struct {
	Name  string
	About string // the first line without its heading mark
	Lines int
}

// Files lists loops.md, done.md, each progress item and each month of the done archive.
func (m *Memory) Files(botID int64) ([]File, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.ensure(botID); err != nil {
		return nil, err
	}
	names, err := m.tabNames(botID)
	if err != nil {
		return nil, err
	}
	out := make([]File, 0, len(names))
	for _, name := range names {
		body, err := readFile(m.tabPath(botID, name))
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", name, err)
		}
		first, _, _ := strings.Cut(body, "\n")
		f := File{Name: name, About: _heading.ReplaceAllString(first, "")}
		if body != "" {
			f.Lines = strings.Count(strings.TrimRight(body, "\n"), "\n") + 1
		}
		out = append(out, f)
	}
	return out, nil
}

// Text is the whole text of one of the files Files lists; ErrNoFile for any other name.
func (m *Memory) Text(botID int64, name string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.ensure(botID); err != nil {
		return "", err
	}
	names, err := m.tabNames(botID)
	if err != nil {
		return "", err
	}
	if !slices.Contains(names, name) {
		return "", ErrNoFile
	}
	return readFile(m.tabPath(botID, name))
}

// tabNames are the files the tab lists. The lock is held.
func (m *Memory) tabNames(botID int64) ([]string, error) {
	names := []string{"loops.md", "done.md"}
	ids, err := m.progressIDs(botID)
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		names = append(names, "progress/"+id+".md")
	}
	entries, err := os.ReadDir(filepath.Join(m.own(botID), "done"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("list done archive: %w", err)
	}
	for _, e := range entries {
		if !e.IsDir() && _archive.MatchString(e.Name()) {
			names = append(names, "done/"+e.Name())
		}
	}
	return names, nil
}

func (m *Memory) tabPath(botID int64, name string) string {
	return filepath.Join(m.own(botID), filepath.FromSlash(name))
}
