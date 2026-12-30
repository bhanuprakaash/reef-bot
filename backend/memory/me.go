package memory

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
)

// ErrNoMatch is returned for a change of a shared file whose old text no longer matches exactly once.
var ErrNoMatch = errors.New("old text does not match exactly once")

// SharedName is the stored name, "me.md" or "people.md", of the shared file that name, as the model
// gave it, stands for. ok is false for any other file.
func SharedName(name string) (file string, ok bool) {
	base, ok := leaf(name)
	file = strings.ToLower(base)
	return file, ok && slices.Contains(_shared, file)
}

// SharedMatches is how many times old is in the shared file now, and, when that is once, why the edit
// may not put with in its place, "" when it may (SecretIn). Nothing matches the empty text: with is
// then a line to add.
func (m *Memory) SharedMatches(botID int64, file, old, with string) (n int, secret string, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.ensure(botID); err != nil {
		return 0, "", err
	}
	body, err := readFile(filepath.Join(m.shared(), file))
	if err != nil {
		return 0, "", fmt.Errorf("read %s: %w", file, err)
	}
	if old == "" {
		return 0, SecretAdded(body, body+"\n- "+with), nil
	}
	if n = strings.Count(body, old); n == 1 {
		secret = SecretAdded(body, replaced(body, old, with))
	}
	return n, secret, nil
}

// ApplyShared writes a change of a shared file the owner asked for or approved, and returns the file
// before and after it. Without old, text is added as a line dated day; with it, text replaces old,
// which must still match exactly once (ErrNoMatch).
func (m *Memory) ApplyShared(botID int64, file, day, old, text string) (before, after string, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.ensure(botID); err != nil {
		return "", "", err
	}
	path := filepath.Join(m.shared(), file)
	before, err = readFile(path)
	if err != nil {
		return "", "", fmt.Errorf("read %s: %w", file, err)
	}
	switch {
	case old == "":
		after, _ = withLine(before, day, text)
	case strings.Count(before, old) != 1:
		return "", "", ErrNoMatch
	default:
		after = replaced(before, old, text)
	}
	return before, after, write(path, after)
}
