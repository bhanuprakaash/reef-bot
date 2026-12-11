package skills_test

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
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

func TestListAll_whyAFolderIsNoSkill(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	root := filepath.Join(home, "bots", "1", "skills")
	for _, name := range []string{"my--skill", "no-file"} {
		if err := os.MkdirAll(filepath.Join(root, name), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "notes.md"), []byte("not a skill"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := skills.New(home, slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)))
	all, broken, err := s.ListAll(1)
	if err != nil {
		t.Fatal(err)
	}
	rule := "name must be 1-64 lowercase letters, digits and hyphens, with no hyphen at either end or two in a row, e.g. writing-status-updates"
	want := []skills.Broken{
		{Name: "my--skill", Reason: rule},
		{Name: "no-file", Reason: "no SKILL.md in the folder"},
		{Name: "notes.md", Reason: "not a folder"},
	}
	if len(all) != 0 || !slices.Equal(broken, want) {
		t.Errorf("skills %+v and broken %+v, want none and %+v", all, broken, want)
	}
}
