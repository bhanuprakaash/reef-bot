package artifacts

import (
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
