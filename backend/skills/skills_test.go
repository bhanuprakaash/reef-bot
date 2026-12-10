package skills_test

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"reefbot/skills"
)

func TestList_nothingSkippedLogsNothing(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, "bots", "1", "skills", ".DS_Store"), 0o700); err != nil {
		t.Fatal(err)
	}
	var logged bytes.Buffer
	s := skills.New(home, slog.New(slog.NewTextHandler(&logged, nil)))
	if _, err := s.List(1); err != nil {
		t.Fatal(err)
	}
	if got := logged.String(); got != "" {
		t.Errorf("log %q, want nothing", got)
	}
}

func TestList_dotfilesAreNotLogged(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	root := filepath.Join(home, "bots", "1", "skills")
	for _, name := range []string{".DS_Store", "Bad_Name"} {
		if err := os.MkdirAll(filepath.Join(root, name), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	var logged bytes.Buffer
	s := skills.New(home, slog.New(slog.NewTextHandler(&logged, nil)))
	if _, err := s.List(1); err != nil {
		t.Fatal(err)
	}
	if got := logged.String(); !strings.Contains(got, "Bad_Name") || strings.Contains(got, ".DS_Store") {
		t.Errorf("log %q, want Bad_Name and not .DS_Store", got)
	}
}
