package memory

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

// ErrNoMatch is returned for a change of me.md whose old text no longer matches exactly once.
var ErrNoMatch = errors.New("old text does not match exactly once")

// IsMe is true when name, as the model gave it, is me.md: the owner's own file, which a card
// changes and the memory tools never write.
func IsMe(name string) bool {
	base, ok := leaf(name)
	return ok && strings.EqualFold(base, "me.md")
}

// MeMatches is how many times old is in me.md now, and, when that is once, why the edit may not put
// with in its place, "" when it may (SecretIn). Nothing matches the empty text: with is then a line
// to add.
func (m *Memory) MeMatches(botID int64, old, with string) (n int, secret string, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.ensure(botID); err != nil {
		return 0, "", err
	}
	body, err := readFile(filepath.Join(m.shared(), "me.md"))
	if err != nil {
		return 0, "", fmt.Errorf("read me.md: %w", err)
	}
	if old == "" {
		return 0, secretAdded(body, body+"\n- "+with), nil
	}
	if n = strings.Count(body, old); n == 1 {
		secret = secretAdded(body, replaced(body, old, with))
	}
	return n, secret, nil
}

// ApplyMe writes a change of me.md the owner approved. Without old, text is added as a line dated
// day; with it, text replaces old, which must still match exactly once (ErrNoMatch).
func (m *Memory) ApplyMe(botID int64, day, old, text string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.ensure(botID); err != nil {
		return err
	}
	path := filepath.Join(m.shared(), "me.md")
	body, err := readFile(path)
	if err != nil {
		return fmt.Errorf("read me.md: %w", err)
	}
	switch {
	case old == "":
		body, _ = withLine(body, day, text)
	case strings.Count(body, old) != 1:
		return ErrNoMatch
	default:
		body = replaced(body, old, text)
	}
	return write(path, body)
}
