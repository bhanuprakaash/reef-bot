package memory_test

import (
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"reefbot/memory"
)

func TestHunk(t *testing.T) {
	t.Parallel()
	t.Run("memory.43 the texts of a change are the lines it replaced and the lines it wrote", func(t *testing.T) {
		t.Parallel()
		for _, tt := range []struct {
			name, before, after, was, is string
		}{
			{"a changed line", "# Me\n- tea\n- cats\n", "# Me\n- coffee\n- cats\n", "- tea\n", "- coffee\n"},
			{"an added line", "# Me\n- tea\n", "# Me\n- tea\n- cats\n", "", "- cats\n"},
			{"a removed line", "# Me\n- tea\n- cats\n", "# Me\n- cats\n", "- tea\n", ""},
			{"a line added under one with no ending", "# Me\n- tea", "# Me\n- tea\n- cats\n", "", "- cats\n"},
		} {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()
				was, is := memory.Hunk(tt.before, tt.after)
				if was != tt.was || is != tt.is {
					t.Errorf("Hunk = %q, %q, want %q, %q", was, is, tt.was, tt.is)
				}
			})
		}
	})
}

func TestUnedit(t *testing.T) {
	t.Parallel()
	t.Run("memory.42 an undo puts the changed lines back to the byte, and is refused when they changed since", func(t *testing.T) {
		t.Parallel()
		for _, tt := range []struct {
			name, before, after, now string
			want                     string // "" when refused
		}{
			{"CRLF comes back to the byte", "# Me\r\n- tea\r\n", "# Me\r\n- coffee\r\n", "# Me\r\n- coffee\r\n",
				"# Me\r\n- tea\r\n"},
			{"blank lines come back to the byte", "# Me\n\n\n- tea\n\n- cats\n", "# Me\n- coffee\n- cats\n",
				"# Me\n- coffee\n- cats\n", "# Me\n\n\n- tea\n\n- cats\n"},
			{"no last newline comes back to the byte", "# Me\n- tea", "# Me\n- tea\n- cats\n",
				"# Me\n- tea\n- cats\n", "# Me\n- tea"},

			{"a later line stays after a change", "# Me\n- tea\n- cats\n", "# Me\n- coffee\n- cats\n",
				"# Me\n- coffee\n- cats\n- runs\n", "# Me\n- tea\n- cats\n- runs\n"},
			{"a later line stays after an addition", "# Me\n- tea\n", "# Me\n- tea\n- cats\n",
				"# Me\n- tea\n- cats\n- runs\n", "# Me\n- tea\n- runs\n"},
			{"a later line stays with CRLF", "# Me\r\n- tea\r\n", "# Me\r\n- coffee\r\n",
				"# Me\r\n- coffee\r\n- runs\r\n", "# Me\r\n- tea\r\n- runs\r\n"},
			{"a later line stays under a line added to a file with no last newline", "# Me\n- tea",
				"# Me\n- tea\n- cats\n", "# Me\n- tea\n- cats\n- runs\n", "# Me\n- tea\n- runs\n"},
			{"a line that had no ending gets one above a later line", "# Me\n- tea", "# Me\n- coffee",
				"# Me\n- coffee\n- runs\n", "# Me\n- tea\n- runs\n"},
			{"a line that had no ending gets a CRLF one in a CRLF file", "# Me\r\n- tea", "# Me\r\n- coffee",
				"# Me\r\n- coffee\r\n- runs", "# Me\r\n- tea\r\n- runs"},

			{"a line removed from the middle goes back", "a\nb\nc\n", "a\nc\n", "a\nc\nd\n", "a\nb\nc\nd\n"},
			{"a line removed from the start goes back", "a\nb\n", "b\n", "b\nc\n", "a\nb\nc\n"},
			{"a line removed from the end goes back", "a\nb\n", "a\n", "a\nc\n", "a\nb\nc\n"},
			{"a removed last line with no ending gets one", "a\nb", "a\n", "a\nc\n", "a\nb\nc\n"},
			{"a removal whose neighbours were parted", "a\nb\nc\n", "a\nc\n", "a\nx\nc\n", ""},

			{"it is back already", "# Me\n- tea\n", "# Me\n- coffee\n", "# Me\n- tea\n", "# Me\n- tea\n"},

			{"the same line edited since", "# Me\n- tea\n", "# Me\n- coffee\n", "# Me\n- cocoa\n", ""},
			{"the line added to since", "# Me\n", "# Me\n- tea\n", "# Me\n- tea, black\n", ""},
			{"the added line equals one already there", "# Me\n- tea\n", "# Me\n- tea\n- tea\n",
				"# Me\n- tea\n- tea\n", "# Me\n- tea\n"},
			{"the added line equals one already there, and a later line", "# Me\n- tea\n",
				"# Me\n- tea\n- tea\n", "# Me\n- tea\n- tea\n- runs\n", ""},
		} {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()
				got, ok := memory.Unedit(tt.before, tt.after, tt.now)
				if got != tt.want || ok != (tt.want != "") {
					t.Errorf("Unedit = %q, %t, want %q", got, ok, tt.want)
				}
			})
		}
	})
}

func TestUndoShared(t *testing.T) {
	t.Parallel()
	const before, after = "# Me\r\n\r\n- tea", "# Me\r\n\r\n- coffee"
	seed := func(t *testing.T, now string) (m *memory.Memory, path string) {
		t.Helper()
		home := t.TempDir()
		path = filepath.Join(home, "memory", "me.md")
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(now), 0o600); err != nil {
			t.Fatal(err)
		}
		return memory.New(home, slog.New(slog.DiscardHandler)), path
	}
	t.Run("memory.42 an undo of a shared file writes only when its lines still stand", func(t *testing.T) {
		t.Parallel()
		for _, tt := range []struct {
			name, now, want string
			err             error
		}{
			{"puts the file back to the byte after a restart", after, before, nil},
			{"writes nothing when the line was edited since", "# Me\r\n\r\n- cocoa", "# Me\r\n\r\n- cocoa",
				memory.ErrNoMatch},
		} {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()
				m, path := seed(t, tt.now)
				if err := m.UndoShared("me.md", before, after); !errors.Is(err, tt.err) {
					t.Errorf("UndoShared = %v, want %v", err, tt.err)
				}
				if got := text(t, path); got != tt.want {
					t.Errorf("me.md %q, want %q", got, tt.want)
				}
			})
		}
	})
}

func TestUndoShared_blankLines(t *testing.T) {
	t.Parallel()
	t.Run("memory.42 an undo after a later change to another line, in a file with blank lines", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		m := memory.New(root, slog.New(slog.DiscardHandler))
		me := filepath.Join(root, "memory", "me.md")
		if err := os.MkdirAll(filepath.Dir(me), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(me, []byte("# Me\n\n- a\n\n- b\n- c\n- d\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		edit := func(old, text string) (before, after string) {
			before, after, err := m.ApplyShared(1, "me.md", "2026-12-30", old, text)
			if err != nil {
				t.Fatal(err)
			}
			return before, after
		}
		b1, a1 := edit("- c", "- C")
		b2, a2 := edit("- d\n", "")
		edit("- a", "- A")
		for _, undo := range [][2]string{{b2, a2}, {b1, a1}} {
			if err := m.UndoShared("me.md", undo[0], undo[1]); err != nil {
				t.Fatal(err)
			}
		}
		got, err := os.ReadFile(me)
		if want := "# Me\n\n- A\n\n- b\n- c\n- d\n"; err != nil || string(got) != want {
			t.Errorf("me.md %q, %v, want %q", got, err, want)
		}
	})
}
