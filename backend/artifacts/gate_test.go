package artifacts

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTarget(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	a := New(home)
	if err := a.Ensure(1); err != nil {
		t.Fatal(err)
	}
	dir := a.Dir(1)
	outside := filepath.Join(home, "memory", "me.md")
	if err := os.MkdirAll(filepath.Dir(outside), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{outside, filepath.Join(dir, "real.md")} {
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for path, target := range map[string]string{
		"link.md":     outside,
		"dangling.md": filepath.Join(home, "memory", "planted.md"),
		"inside.md":   filepath.Join(dir, "real.md"),
	} {
		if err := os.Symlink(target, filepath.Join(dir, path)); err != nil {
			t.Fatal(err)
		}
	}

	tests := []struct {
		name     string
		give     string
		wantName string
		wantOK   bool
	}{
		{"a file", dir + "/a.md", "a.md", true},
		{"the folder", dir, "", true},
		{"a symlink to a file in the folder", dir + "/inside.md", "real.md", true},
		{"a file out of the folder", outside, "", false},
		{"a path that climbs out", dir + "/../x.md", "", false},
		{"a symlink to a file outside", dir + "/link.md", "", false},
		{"a symlink to nothing outside", dir + "/dangling.md", "", false},
		{"a file in a subfolder", dir + "/sub/a.md", "", false},
		{"a dotfile", dir + "/.git/config", "", false},
		{"a relative path", "a.md", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			name, ok := a.target(1, tt.give)
			if name != tt.wantName || ok != tt.wantOK {
				t.Errorf("target(%q) = %q, %v; want %q, %v", tt.give, name, ok, tt.wantName, tt.wantOK)
			}
		})
	}
}

func TestSafeName(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		give string
		want string
	}{
		{"a safe name", "Job hunt_2.v1-é.md", "Job hunt_2.v1-é.md"},
		{"a newline and a control character", "a\nb\x01c.md", "a-b-c.md"},
		{"pathspec characters", "[j]ob*?.md", "j-ob--.md"},
		{"a slash and a leading dot", "../.git", "git"},
		{"a leading colon and dash", ":-x.md", "x.md"},
		{"nothing left", "...", "file"},
		{"too long keeps its extension", strings.Repeat("a", 150) + ".md", strings.Repeat("a", 97) + ".md"},
		{"too long keeps .view.json", strings.Repeat("a", 150) + ".view.json", strings.Repeat("a", 90) + ".view.json"},
		{"too long keeps an extension of 16 bytes", strings.Repeat("a", 120) + ".123456789012345", strings.Repeat("a", 84) + ".123456789012345"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := SafeName(tt.give); got != tt.want {
				t.Errorf("SafeName(%q) = %q, want %q", tt.give, got, tt.want)
			}
		})
	}
}

func TestCheck_view(t *testing.T) {
	t.Parallel()
	a := New(t.TempDir())
	if err := a.Ensure(1); err != nil {
		t.Fatal(err)
	}
	const (
		good    = `{"title":"T","blocks":[{"type":"text","text":"a"},{"type":"text","text":"b"}]}`
		refused = "Reef can't draw this page, so it was not saved:\n"
		noText  = "Block 1 (text): text must be a string."
		gauge   = `Block 2, part 1: Reef has no block "gauge".`

		notThere = "old_string is not in the file exactly as written: Read it and copy the text."
	)
	if err := os.WriteFile(filepath.Join(a.Dir(1), "page.view.json"), []byte(good), 0o600); err != nil {
		t.Fatal(err)
	}
	write := func(name, content string) map[string]any {
		return map[string]any{"file_path": filepath.Join(a.Dir(1), name), "content": content}
	}
	edit := func(name, from, to string, all bool) map[string]any {
		return map[string]any{"file_path": filepath.Join(a.Dir(1), name), "old_string": from, "new_string": to,
			"replace_all": all}
	}
	for _, tt := range []struct {
		name, tool string
		input      map[string]any
		want       string
	}{
		{"art.43 a Write of a page Reef can draw", "Write", write("new.view.json", good), ""},
		{"art.43 a Write names every fault, those in rows too", "Write", write("new.VIEW.json",
			`{"title":"T","blocks":[{"type":"text"},{"type":"row","blocks":[{"type":"gauge"}]}]}`),
			refused + noText + "\n" + gauge},
		{"art.43 a Write of a file that is no view", "Write", write("new.view.json", `{"blocks":[]}`),
			refused + "This file needs a title and a list of blocks."},
		{"a .json that is no view is not read", "Write", write("data.json", "{"), ""},
		{"art.43 an Edit that breaks the page", "Edit", edit("page.view.json", `"text":"a"`, `"tex":"a"`, false),
			refused + noText},
		{"art.43 an Edit that keeps it whole", "Edit", edit("page.view.json", `"text":"a"`, `"text":"c"`, false), ""},
		{"art.43 an Edit of every match", "Edit", edit("page.view.json", `"text":`, `"tex":`, true),
			refused + noText + "\nBlock 2 (text): text must be a string."},
		{"an Edit of two matches without replace_all is Claude Code's to refuse", "Edit",
			edit("page.view.json", `"text":`, `"tex":`, false), ""},
		{"art.43 an Edit of text that isn't there as written", "Edit",
			edit("page.view.json", "nowhere", "{", false), notThere},
		{"art.43 an Edit that makes the file", "Edit", edit("made.view.json", "", "{}", false),
			refused + "This file needs a title and a list of blocks."},
		{"art.43 an Edit of a file that isn't there", "Edit", edit("gone.view.json", "a", "b", false), notThere},
	} {
		input, err := json.Marshal(tt.input)
		if err != nil {
			t.Fatal(err)
		}
		if got := a.Check(1, tt.tool, input); got != tt.want {
			t.Errorf("%s: %q, want %q", tt.name, got, tt.want)
		}
	}
}
