package memory_test

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"reefbot/memory"
	"reefbot/protocol"
)

func newMemory(t *testing.T) (*memory.Memory, string) {
	t.Helper()
	home := t.TempDir()
	return memory.New(home, slog.New(slog.DiscardHandler)), home
}

func call(m *memory.Memory, bot int64, server, tool, input string) string {
	p := protocol.CallToolParams{Server: server, Tool: tool, Input: json.RawMessage(input)}
	res, _ := m.Call(bot, "UTC", p, map[string]string{})
	return res.Content[0].Text
}

func TestRemember(t *testing.T) {
	t.Parallel()

	t.Run("memory.7 bots writing people.md at once all land", func(t *testing.T) {
		t.Parallel()
		m, _ := newMemory(t)
		var wg sync.WaitGroup
		for i := range 40 {
			wg.Go(func() {
				line := fmt.Sprintf(`{"file":"people.md","line":"person %d"}`, i)
				call(m, int64(i%4), "memory", "remember", line)
			})
		}
		wg.Wait()

		got := call(m, 0, "memory", "read_memory", `{"file":"people.md"}`)
		for i := range 40 {
			if !strings.Contains(got, fmt.Sprintf(": person %d\n", i)) {
				t.Errorf("person %d is missing:\n%s", i, got)
			}
		}
	})

	t.Run("memory.27 a line that starts with today's date is saved with one date", func(t *testing.T) {
		t.Parallel()
		m, _ := newMemory(t)
		day := time.Now().UTC().Format(time.DateOnly)
		for _, line := range []string{
			day + ": Omar Haddad covers billing",
			"- " + day + " | Dana Li is on call",
			day + " Tomas Ruiz leads infra",
			day + "T09:00 standup",
			"2026-11-30: Netflix renewed",
		} {
			call(m, 7, "memory", "remember", `{"file":"notes","line":"`+line+`"}`)
		}

		got := call(m, 7, "memory", "read_memory", `{"file":"notes"}`)
		want := "# notes\n- " + day + ": Omar Haddad covers billing\n- " + day + ": Dana Li is on call\n- " +
			day + ": Tomas Ruiz leads infra\n- " + day + ": " + day + "T09:00 standup\n- " + day +
			": 2026-11-30: Netflix renewed\n"
		if !strings.HasPrefix(got, want) {
			t.Errorf("notes.md:\n%s\nwant:\n%s", got, want)
		}
	})

	t.Run("memory.13 a file name's .md suffix is lowercase whatever the model wrote", func(t *testing.T) {
		t.Parallel()
		m, home := newMemory(t)
		call(m, 7, "memory", "remember", `{"file":"Notes.MD","line":"x"}`)

		if _, err := os.Stat(filepath.Join(home, "bots", "7", "memory", "Notes.md")); err != nil {
			t.Errorf("Notes.md was not written: %v", err)
		}
		if got := call(m, 7, "memory", "read_memory", `{"file":"Notes"}`); !strings.Contains(got, ": x\n") {
			t.Errorf("read_memory Notes = %q", got)
		}
	})
}

func TestCall_failure(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		block string // a folder made where the tool needs a file
		tool  string
		input string
		want  string
	}{
		{"read", "bots/7/memory/notes.md", "read_memory", `{"file":"notes"}`, "could not read notes.md"},
		{"save", "bots/7/memory/notes.md.tmp", "remember", `{"file":"notes","line":"x"}`,
			"could not save notes.md"},
	}
	for _, tt := range tests {
		t.Run("memory.12 a "+tt.name+" that fails names the file, not a path", func(t *testing.T) {
			t.Parallel()
			m, home := newMemory(t)
			if err := os.MkdirAll(filepath.Join(home, tt.block), 0o700); err != nil {
				t.Fatal(err)
			}

			if got := call(m, 7, "memory", tt.tool, tt.input); got != tt.want {
				t.Errorf("result %q, want %q", got, tt.want)
			}
		})
	}
}

func TestCall_failureSavesNothing(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		block  string // a folder made where the tool needs a file
		server string
		tool   string
		input  string
		want   string
	}{
		{"edit_memory whose old text is not there", "", "memory", "edit_memory",
			`{"file":"people.md","old":"zzz","new":"y"}`, `"old" matched 0 times; it must match exactly once`},
		{"edit_memory of a file that is not there", "", "memory", "edit_memory",
			`{"file":"nothere","old":"a","new":"b"}`, "no memory file nothere.md"},
		{"save_progress of an item that is not there", "", "progress", "save_progress",
			`{"about":"Draft","text":"Hi","id":"p9"}`, "no item p9"},
		{"save_progress that can't write", "bots/7/memory/progress/p1.md.tmp", "progress", "save_progress",
			`{"about":"Draft","text":"Hi"}`, "could not save p1"},
		{"drop_progress that can't remove", "bots/7/memory/progress/p1.md", "progress", "drop_progress",
			`{"id":"p1"}`, "could not drop p1"},
	}
	for _, tt := range tests {
		t.Run("memory.9 a "+tt.name+" is an error and shows no notice", func(t *testing.T) {
			t.Parallel()
			m, home := newMemory(t)
			if tt.block != "" {
				if err := os.MkdirAll(filepath.Join(home, tt.block), 0o700); err != nil {
					t.Fatal(err)
				}
			}

			p := protocol.CallToolParams{Server: tt.server, Tool: tt.tool, Input: json.RawMessage(tt.input)}
			res, saved := m.Call(7, "UTC", p, map[string]string{})
			if !res.IsError || res.Content[0].Text != tt.want {
				t.Errorf("result %+v, want the error %q", res, tt.want)
			}
			if saved != "" {
				t.Errorf("saved %q, want none: a notice follows a save", saved)
			}
		})
	}
}

func TestRetire(t *testing.T) {
	t.Parallel()

	t.Run("memory.11 a bot deleted three times in one second keeps all three folders", func(t *testing.T) {
		t.Parallel()
		m, home := newMemory(t)
		at := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
		for _, line := range []string{"first bot", "second bot", "third bot"} {
			call(m, 7, "memory", "remember", fmt.Sprintf(`{"file":"loops.md","line":%q}`, line))
			if err := m.Retire(7, at); err != nil {
				t.Fatalf("Retire: %v", err)
			}
		}

		for dir, want := range map[string]string{
			"7-20261204T100000Z": "first bot", "7-20261204T100000Z-2": "second bot", "7-20261204T100000Z-3": "third bot",
		} {
			body, err := os.ReadFile(filepath.Join(home, "deleted", dir, "loops.md"))
			if err != nil || !strings.Contains(string(body), ": "+want+"\n") {
				t.Errorf("%s/loops.md = %q, %v, want a line %q", dir, body, err, want)
			}
		}
	})
}
