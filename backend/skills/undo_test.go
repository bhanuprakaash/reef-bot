package skills_test

import (
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"reefbot/memory"
	"reefbot/skills"
)

const (
	_before = "---\nname: standup\ndescription: Mine\n---\n\nSay what moved."
	_after  = "---\nname: standup\ndescription: Mine\n---\n\nSay what is stuck."
)

// standup is a home whose bot 1 has the standup skill with the text now, none when now is "". The
// Skills it returns is a new one, as after a restart.
func standup(t *testing.T, now string) (s *skills.Skills, dir string) {
	t.Helper()
	home := t.TempDir()
	dir = filepath.Join(home, "bots", "1", "skills", "standup")
	if now != "" {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(now), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return skills.New(home, slog.New(slog.DiscardHandler)), dir
}

// filesIn is the text of each file under dir by its path there, the kept ones as ".old/<n>".
func filesIn(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		body, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		name := d.Name()
		if filepath.Base(filepath.Dir(path)) == ".old" {
			name = ".old"
		}
		out = append(out, name+": "+string(body))
		return nil
	})
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	return out
}

func TestUndo(t *testing.T) {
	t.Parallel()
	const later = "\n\nKeep it short."
	for _, tt := range []struct {
		name, now, want string
	}{
		{"the file as it was to the byte", _after, _before},
		{"the changed line alone when another was added since", _after + later, _before + later},
	} {
		t.Run("skills.41 undoing a change puts back "+tt.name, func(t *testing.T) {
			t.Parallel()
			s, dir := standup(t, tt.now)
			if err := s.Undo(1, "standup", _before, _after, memory.Unedit); err != nil {
				t.Fatal(err)
			}
			want := []string{".old: " + tt.now, "SKILL.md: " + tt.want}
			if got := filesIn(t, dir); !slices.Equal(got, want) {
				t.Errorf("files %q, want %q", got, want)
			}
		})
	}

	t.Run("skills.42 undoing a new skill removes it and its folder of old versions", func(t *testing.T) {
		t.Parallel()
		s, dir := standup(t, _after)
		if err := os.MkdirAll(filepath.Join(dir, ".old"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, ".old", "1.md"), []byte(_before), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := s.Undo(1, "standup", "", _after, memory.Unedit); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(dir); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("the folder is still there: %v", err)
		}
		// A crash can remove it and lose the record, and then the owner clicks Undo again.
		if err := s.Undo(1, "standup", "", _after, memory.Unedit); err != nil {
			t.Errorf("a second undo = %v, want it to pass", err)
		}
	})

	t.Run("skills.42 undoing a new skill keeps a folder that holds another file", func(t *testing.T) {
		t.Parallel()
		s, dir := standup(t, _after)
		if err := os.WriteFile(filepath.Join(dir, "example.md"), []byte("Mine."), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := s.Undo(1, "standup", "", _after, memory.Unedit); err != nil {
			t.Fatal(err)
		}
		if got := filesIn(t, dir); !slices.Equal(got, []string{"example.md: Mine."}) {
			t.Errorf("files %q, want the other file alone", got)
		}
	})

	const edited = "---\nname: standup\ndescription: Mine\n---\n\nSay what I did."
	for _, tt := range []struct {
		name, now, before string
	}{
		{"a change whose line was edited since", edited, _before},
		{"a change to a skill deleted since", "", _before},
		{"a new skill edited since", _after + later, ""},
	} {
		t.Run("skills.43 undoing "+tt.name+" is refused and writes nothing", func(t *testing.T) {
			t.Parallel()
			s, dir := standup(t, tt.now)
			want := filesIn(t, dir)
			if err := s.Undo(1, "standup", tt.before, _after, memory.Unedit); !errors.Is(err, skills.ErrChanged) {
				t.Errorf("Undo = %v, want ErrChanged", err)
			}
			if got := filesIn(t, dir); !slices.Equal(got, want) {
				t.Errorf("files %q, want %q", got, want)
			}
		})
	}
}
