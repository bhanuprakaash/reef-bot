package memory

// shared.go is what Settings › Shared memory shows: me.md and people.md, which the owner reads and
// edits there. An edit writes the file at once, with no card: the owner is the one who decides.

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
)

// Shared lists me.md and people.md, each with its first line and how many lines it has.
func (m *Memory) Shared() ([]File, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]File, 0, len(_shared))
	for _, name := range _shared {
		body, err := m.sharedText(name)
		if err != nil {
			return nil, err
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

// ErrChanged is returned by SetShared for a file that is not the one the edit started from.
var ErrChanged = errors.New("changed since you opened it")

// SharedText is the whole text of me.md or people.md and its hash; ErrNoFile for any other name.
func (m *Memory) SharedText(name string) (text, hash string, err error) {
	if !slices.Contains(_shared, name) {
		return "", "", ErrNoFile
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	text, err = m.sharedText(name)
	return text, digest([]byte(text)), err
}

// SetShared replaces me.md or people.md with text, when the file still has the text whose hash the
// edit started from; ErrChanged, with nothing written, when a bot wrote it since. ErrNoFile for any
// other name. A bot's next run names the file as changed, as it does after another bot's write.
func (m *Memory) SetShared(name, text, hash string) error {
	if !slices.Contains(_shared, name) {
		return ErrNoFile
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	now, err := m.sharedText(name)
	if err != nil {
		return err
	}
	if digest([]byte(now)) != hash {
		return fmt.Errorf("%s %w", name, ErrChanged)
	}
	return write(filepath.Join(m.shared(), name), text)
}

// sharedText is the file's text, its starter line when it doesn't exist yet. The lock is held.
func (m *Memory) sharedText(name string) (string, error) {
	body, err := readFile(filepath.Join(m.shared(), name))
	if errors.Is(err, fs.ErrNotExist) {
		i := slices.IndexFunc(_starter, func(s struct{ file, first string }) bool { return s.file == name })
		return _starter[i].first, nil
	}
	if err != nil {
		return "", fmt.Errorf("read %s: %w", name, err)
	}
	return body, nil
}
