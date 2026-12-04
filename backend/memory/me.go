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

// MeMatches is how many times old is in me.md now. Nothing matches the empty text.
func (m *Memory) MeMatches(botID int64, old string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.ensure(botID); err != nil {
		return 0, err
	}
	body, err := readFile(filepath.Join(m.shared(), "me.md"))
	if err != nil {
		return 0, fmt.Errorf("read me.md: %w", err)
	}
	if old == "" {
		return 0, nil
	}
	return strings.Count(body, old), nil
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
