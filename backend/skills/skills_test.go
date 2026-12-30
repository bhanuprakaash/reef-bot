package skills_test

import (
	"bytes"
	"fmt"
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

func TestBlock_capsTheBlockAtTwelveKB(t *testing.T) {
	t.Parallel()
	const head = "\n<skills>\nThe owner's own ways of doing tasks, listed by name only because there are too many to " +
		"describe; read one with read_skill to see what it covers and how to do it:\n"
	block := func(t *testing.T, n int, name func(i int) string, desc string) string {
		t.Helper()
		home := t.TempDir()
		for i := 1; i <= n; i++ {
			dir := filepath.Join(home, "bots", "1", "skills", name(i))
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			body := "---\nname: " + name(i) + "\ndescription: " + desc + "\n---\nSteps."
			if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		got, err := skills.New(home, slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil))).Block(1, nil)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	short := func(i int) string { return fmt.Sprintf("skill-%03d", i) }

	t.Run("skills.37 past 12,288 bytes the block lists names only after a read_skill line", func(t *testing.T) {
		t.Parallel()
		got := block(t, 200, short, strings.Repeat("a", 1_024))
		if len(got) > 12_288 {
			t.Errorf("block is %d bytes, want at most 12288", len(got))
		}
		var want strings.Builder
		want.WriteString(head)
		for i := 1; i <= 200; i++ {
			want.WriteString("- " + short(i) + "\n")
		}
		if got != strings.TrimSuffix(want.String(), "\n")+"\n</skills>" {
			t.Errorf("block:\n%.400s\nwant the head, then one `- skill-NNN` line for each of the 200", got)
		}

		under := block(t, 10, short, "Writes the weekly update.")
		if !strings.HasPrefix(under, "\n<skills>\nThe owner's own ways of doing tasks (read one with read_skill before doing that task):\n- skill-001: Writes the weekly update.\n- skill-002: ") ||
			!strings.HasSuffix(under, "\n- skill-010: Writes the weekly update.\n</skills>") {
			t.Errorf("under the cap the block is %q, want every skill with its description", under)
		}
	})

	t.Run("skills.38 names past 12,288 bytes are cut to those that fit and a line counts the rest", func(t *testing.T) {
		t.Parallel()
		long := func(i int) string { return fmt.Sprintf("%s-%03d", strings.Repeat("a", 60), i) }
		got := block(t, 200, long, "Writes the weekly update.")
		if len(got) > 12_288 {
			t.Errorf("block is %d bytes, want at most 12288", len(got))
		}
		if !strings.HasSuffix(got, "\n- "+long(179)+"\n- and 21 more: read_skill with a name not listed here lists them all\n</skills>") {
			t.Errorf("block ends %q, want the 179th name, then the count of the 21 left out", got[len(got)-200:])
		}
		if strings.Contains(got, long(180)+"\n") {
			t.Errorf("block lists a name past the 179th")
		}
	})

	t.Run("skills.39 the cap counts bytes, not characters", func(t *testing.T) {
		t.Parallel()
		desc := strings.Repeat("é", 1_024)
		if got := block(t, 6, short, desc); !strings.HasPrefix(got, head) || strings.Contains(got, "é") {
			t.Errorf("6 skills of 1,024 two-byte characters (%d bytes of block): %.200q, want names only", len(got), got)
		}
		if got := block(t, 5, short, desc); strings.HasPrefix(got, head) || !strings.Contains(got, "- skill-005: "+desc+"\n</skills>") {
			t.Errorf("5 such skills: block %.200q, want every description", got)
		}
	})
}

func TestSave_keepsWhatItReplaces(t *testing.T) {
	t.Parallel()
	// Frontmatter Reef doesn't write, blank lines and no trailing newline.
	const old = "---\nname: standup\nallowed-tools: Read\ndescription: Mine\n---\n\n\nDo it my way."
	sk := skills.Skill{Name: "standup", Description: "Daily standup", Text: "Say what moved."}
	log := slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil))
	seed := func(t *testing.T) (s *skills.Skills, home, dir string) {
		t.Helper()
		home = t.TempDir()
		dir = filepath.Join(home, "bots", "1", "skills", "standup")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(old), 0o600); err != nil {
			t.Fatal(err)
		}
		return skills.New(home, log), home, dir
	}
	// kept is the text of each file in the folder's .old, oldest first.
	kept := func(t *testing.T, dir string) []string {
		t.Helper()
		files, err := filepath.Glob(filepath.Join(dir, ".old", "*.md"))
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, f := range files {
			body, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, string(body))
		}
		return out
	}

	for name, save := range map[string]func(*skills.Skills) error{
		"Save":  func(s *skills.Skills) error { _, err := s.Save(1, sk); return err },
		"Apply": func(s *skills.Skills) error { return s.Apply(1, sk, old) },
		"Replace": func(s *skills.Skills) error {
			return s.Replace(1, "standup", sk)
		},
	} {
		t.Run("skills.40 "+name+" keeps the old file byte for byte", func(t *testing.T) {
			t.Parallel()
			s, _, dir := seed(t)
			if err := save(s); err != nil {
				t.Fatal(err)
			}
			if got := kept(t, dir); !slices.Equal(got, []string{old}) {
				t.Errorf("kept %q, want %q", got, old)
			}
		})
	}

	t.Run("skills.40 two changes keep two versions, a save of the same text none, and a rename takes them along", func(t *testing.T) {
		t.Parallel()
		s, home, dir := seed(t)
		if _, err := s.Save(1, sk); err != nil {
			t.Fatal(err)
		}
		first, err := s.Raw(1, "standup")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.Save(1, sk); err != nil {
			t.Fatal(err)
		}
		if err := s.Replace(1, "standup", sk); err != nil {
			t.Fatal(err)
		}
		renamed := sk
		renamed.Name = "daily"
		if err := s.Replace(1, "standup", renamed); err != nil {
			t.Fatal(err)
		}
		dir = filepath.Join(filepath.Dir(dir), "daily")
		// The rename's own save changes the name line, so it keeps the file of before it too.
		if got := kept(t, dir); !slices.Equal(got, []string{old, first}) {
			t.Errorf("kept %q, want %q", got, []string{old, first})
		}
		all, err := skills.New(home, log).List(1)
		if err != nil || len(all) != 1 || all[0].Name != "daily" {
			t.Errorf("skills %+v, %v, want daily alone", all, err)
		}
	})

	t.Run("skills.40 the kept file copied back is the old skill after a restart", func(t *testing.T) {
		t.Parallel()
		s, home, dir := seed(t)
		if _, err := s.Save(1, sk); err != nil {
			t.Fatal(err)
		}
		files, err := filepath.Glob(filepath.Join(dir, ".old", "*.md"))
		if err != nil || len(files) != 1 {
			t.Fatalf("kept files %v, %v, want one", files, err)
		}
		body, err := os.ReadFile(files[0])
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), body, 0o600); err != nil {
			t.Fatal(err)
		}
		got, err := skills.New(home, log).Raw(1, "standup")
		if err != nil || got != old {
			t.Errorf("SKILL.md %q, %v, want %q", got, err, old)
		}
	})

	t.Run("skills.40 a save whose old file can't be kept leaves SKILL.md", func(t *testing.T) {
		t.Parallel()
		s, _, dir := seed(t)
		if err := os.WriteFile(filepath.Join(dir, ".old"), []byte("a file where the folder goes"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Save(1, sk); err == nil {
			t.Error("the save passed")
		}
		if got, err := s.Raw(1, "standup"); err != nil || got != old {
			t.Errorf("SKILL.md %q, %v, want %q", got, err, old)
		}
	})

	t.Run("skills.40 a save that can't read the old file leaves it", func(t *testing.T) {
		t.Parallel()
		s, _, dir := seed(t)
		file := filepath.Join(dir, "SKILL.md")
		if err := os.Remove(file); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(t.TempDir(), file); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Save(1, sk); err == nil {
			t.Error("the save passed")
		}
		if info, err := os.Lstat(file); err != nil || info.Mode()&os.ModeSymlink == 0 {
			t.Errorf("SKILL.md is now %v, %v, want it as it was", info, err)
		}
	})
}
