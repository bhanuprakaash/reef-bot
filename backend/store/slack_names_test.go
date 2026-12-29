package store

import (
	"testing"
)

func TestSlackNames(t *testing.T) {
	t.Parallel()

	t.Run("cards.50 the latest name Slack gave for an id is kept, and an id never seen has none", func(t *testing.T) {
		t.Parallel()
		s, err := Open(t.Context(), t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = s.Close() })
		for _, names := range []map[string]string{{"U0SAM": "Sam", "C0ENG": "#eng"}, {"U0SAM": "Sam Lee"}, {}} {
			if err := s.SetSlackNames(t.Context(), names); err != nil {
				t.Fatal(err)
			}
		}
		for id, want := range map[string]string{"U0SAM": "Sam Lee", "C0ENG": "#eng", "U0NEW": ""} {
			if got, err := s.SlackName(t.Context(), id); err != nil || got != want {
				t.Errorf("SlackName(%s) = %q, %v, want %q", id, got, err, want)
			}
		}
	})
}
