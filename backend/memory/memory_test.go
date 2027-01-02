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

	t.Run("memory.1 a line holding line breaks is saved as one dated line, once", func(t *testing.T) {
		t.Parallel()
		m, home := newMemory(t)
		day := time.Now().UTC().Format(time.DateOnly)
		for range 2 {
			call(m, 7, "memory", "remember",
				`{"file":"notes","line":"- Ravi Kumar:\n  prefers DMs\r\n\n- Lena\towns billing\n"}`)
		}

		same(t, "notes.md", text(t, filepath.Join(home, "bots", "7", "memory", "notes.md")),
			"# notes\n- "+day+": Ravi Kumar: prefers DMs - Lena owns billing\n")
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

func TestSaveProgress(t *testing.T) {
	t.Parallel()

	t.Run("memory.6 a new item's id comes after the highest one, not the last in folder order", func(t *testing.T) {
		t.Parallel()
		m, home := newMemory(t)
		progress := filepath.Join(home, "bots", "7", "memory", "progress")
		put(t, filepath.Join(progress, "p2.md"), "# Draft DM to Sam\nHi Sam\n")
		put(t, filepath.Join(progress, "p10.md"), "# Finish the report\nHalf done\n")

		got := call(m, 7, "progress", "save_progress", `{"about":"Reply to Dana","text":"Hi Dana"}`)
		if got != "saved as p11" {
			t.Errorf("result %q, want %q", got, "saved as p11")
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

func TestSecrets(t *testing.T) {
	t.Parallel()
	// Built here so no key-shaped text sits in the repo for a secret scanner to stop.
	ghToken := "ghp_" + strings.Repeat("a1B2", 9)
	antKey := "sk-ant-" + strings.Repeat("a1B2", 9)

	refused := []struct{ name, text, secret string }{
		{"a labelled password", "Staging box password: Tr0ub4dor-stg-77", "Tr0ub4dor"},
		{"a password in a sentence", "The password for the staging box is `Tr0ub4dor-stg-77`.", "Tr0ub4dor"},
		{"a password with its place in brackets", "**Password (staging):** Tr0ub4dor-stg-77", "Tr0ub4dor"},
		{"an environment line", "DB_PASSWORD=hunter22", "hunter22"},
		{"a password after is:", "The staging password is: Tr0ub4dor-stg-77", "Tr0ub4dor"},
		{"a password under a plural label", "Staging passwords: Tr0ub4dor-stg-77", "Tr0ub4dor"},
		{"an environment line with a suffix", "PASSWORD_PROD=hunter22", "hunter22"},
		{"a passcode of digits", "Door passcode: 482913", "482913"},
		{"a password in a URL", "postgres://omar:hunter22@db/app", "hunter22"},
		{"an AWS secret", "aws_secret_access_key = wJalrXUtnFEMI7MDENG", "wJalrXUtnFEMI7MDENG"},
		{"a GitHub token with no label", "Use " + ghToken + " for the bot", ghToken},
		{"an Anthropic key with no label", antKey, antKey},
		{"a password that starts as a variable does", "Staging password: $ecret-stg-77", "$ecret-stg-77"},
		{"a password that looks like a path", "Staging password: hunter22/stg", "hunter22"},
		{"a password that looks like a variable", "Staging password: $HUNTER22", "HUNTER22"},
		{"a password that opens as a template does", "Staging password: {{hunter22", "hunter22"},
		{"a password that opens as a call does", "Staging password: hunter22.stg(77", "hunter22"},
		{"a key with slashes in it", "secret key: wJalr7Ut/K7MDENG/bPxRfi", "wJalr7Ut"},
		{"a password beside a Zoom link", "https://acme.zoom.us/j/812?pwd=abc123XYZ.1 password: hunter22", "hunter22"},
		{"a password in another site's link", "https://admin.example.com/login?user=omar&pwd=hunter22", "hunter22"},
		{"a password in a link that only names Zoom", "https://acme.zoom.us.example.com/j/812?pwd=hunter22", "hunter22"},
		{"a password in the link after a Zoom link", "https://acme.zoom.us/j/812,https://admin.example.com/login?pwd=hunter22", "hunter22"},
		{"a password in a table's next cell", "|https://acme.zoom.us/j/812?pwd=abc123XYZ.1|https://admin.example.com/login?user=omar&pwd=hunter22|", "hunter22"},
		{"a password in JSON after a Zoom link", `{"a":"https://acme.zoom.us/j/812?x=1","b":"https://admin.example.com/?pwd=hunter22"}`, "hunter22"},
		{"a password in a link that holds a Zoom link", "https://admin.example.com/go?next=https://zoom.us/j/1?pwd=hunter22", "hunter22"},
		{"a private key", "-----BEGIN OPENSSH PRIVATE KEY-----", "OPENSSH"},
	}
	for _, tt := range refused {
		t.Run("memory.38 "+tt.name+" is refused by every save, and nothing is written", func(t *testing.T) {
			t.Parallel()
			m, home := newMemory(t)
			call(m, 7, "memory", "remember", `{"file":"notes","line":"Omar covers billing"}`)
			notes := filepath.Join(home, "bots", "7", "memory", "notes.md")
			before, err := os.ReadFile(notes)
			if err != nil {
				t.Fatal(err)
			}

			for _, c := range []struct{ server, tool, input string }{
				{"memory", "remember", fmt.Sprintf(`{"file":"notes","line":%q}`, tt.text)},
				{"memory", "edit_memory", fmt.Sprintf(`{"file":"notes","old":"Omar covers billing","new":%q}`, tt.text)},
				{"progress", "save_progress", fmt.Sprintf(`{"about":"Setup","text":%q}`, tt.text)},
				{"progress", "save_progress", fmt.Sprintf(`{"about":%q,"text":"Half done"}`, tt.text)},
			} {
				p := protocol.CallToolParams{Server: c.server, Tool: c.tool, Input: json.RawMessage(c.input)}
				res, saved := m.Call(7, "UTC", p, map[string]string{})
				got := res.Content[0].Text
				if !res.IsError || saved != "" || !strings.HasPrefix(got, "Not saved: this looks like a password or key") {
					t.Errorf("%s: result %+v, saved %q, want it refused", c.tool, res, saved)
				}
				if strings.Contains(got, tt.secret) {
					t.Errorf("%s: the refusal repeats the secret: %q", c.tool, got)
				}
			}
			if after, err := os.ReadFile(notes); err != nil || string(after) != string(before) {
				t.Errorf("notes.md = %q, %v, want it unchanged: %q", after, err, before)
			}
			if _, err := os.Stat(filepath.Join(home, "bots", "7", "memory", "progress", "p1.md")); err == nil {
				t.Error("progress/p1.md was written")
			}
		})
	}

	for _, line := range []string{
		"Password resets go to Priya",
		"The staging password is in 1Password",
		"API key: 1Password, vault Infra",
		"Password: ask Priya",
		"The password policy is 12-character minimum",
		"API key rotation is due 2026-12-14",
		"The API key ticket is OPS-4412",
		"The token docs are at https://example.com/token?v=2",
		"Token: https://example.com/docs/v2",
		"Secret Santa is 10:30am on Friday",
		"Token: OPS-4412",
		"The access token is OAuth2",
		"The password is 12-character minimum",
		"SSH private key is ~/.ssh/id_ed25519",
		"The design token is blue-500",
		"Passwords are SHA256-hashed at rest.",
		"The token is base64-encoded.",
		"Tokens are RS256-signed JWTs",
		"export API_TOKEN=$STAGING_TOKEN_2",
		"password: ${DB_PASSWORD_1}",
		"password: <your-password-1>",
		"token = resp.json().access_token2",
		"secret: k8s/staging-db",
		"password: {{db_password_1}}",
		"password=$DB_PASSWORD",
	} {
		t.Run("memory.1 a line that only talks about a secret is saved: "+line, func(t *testing.T) {
			t.Parallel()
			m, _ := newMemory(t)
			call(m, 7, "memory", "remember", fmt.Sprintf(`{"file":"notes","line":%q}`, line))
			if got := call(m, 7, "memory", "read_memory", `{"file":"notes"}`); !strings.Contains(got, ": "+line+"\n") {
				t.Errorf("notes.md = %q, want the line %q", got, line)
			}
		})
	}

	t.Run("memory.38 an edit that puts a bare password after a label already there is refused", func(t *testing.T) {
		t.Parallel()
		m, _ := newMemory(t)
		call(m, 7, "memory", "remember", `{"file":"notes","line":"Staging password: TBD"}`)
		got := call(m, 7, "memory", "edit_memory", `{"file":"notes","old":"TBD","new":"Tr0ub4dor-stg-77"}`)
		if !strings.HasPrefix(got, "Not saved: this looks like a password or key") {
			t.Errorf("result %q, want it refused", got)
		}
		if body := call(m, 7, "memory", "read_memory", `{"file":"notes"}`); !strings.Contains(body, "password: TBD\n") {
			t.Errorf("notes.md = %q, want it unchanged", body)
		}
	})

	for _, tt := range []struct{ name, tool, input string }{
		{"a saved line", "remember", `{"file":"notes","line":"Tr0ub4dor-stg-77"}`},
		{"an edit that adds a line", "edit_memory", `{"file":"notes","old":"Staging box password:","new":"Staging box password:\n  - Tr0ub4dor-stg-77"}`},
	} {
		t.Run("memory.38 "+tt.name+" that holds the password for a label on the line before is refused", func(t *testing.T) {
			t.Parallel()
			m, _ := newMemory(t)
			call(m, 7, "memory", "remember", `{"file":"notes","line":"Staging box password:"}`)
			if got := call(m, 7, "memory", tt.tool, tt.input); !strings.HasPrefix(got, "Not saved: this looks like a password or key") {
				t.Errorf("result %q, want it refused", got)
			}
		})
	}

	t.Run("memory.38 an edit that puts a password on a line of its own under a label already there is refused", func(t *testing.T) {
		t.Parallel()
		m, _ := newMemory(t)
		call(m, 7, "memory", "remember", `{"file":"notes","line":"Staging box password:"}`)
		got := call(m, 7, "memory", "edit_memory",
			`{"file":"notes","old":"Staging box password:","new":"Staging box password:\n  Tr0ub4dor-stg-77"}`)
		if !strings.HasPrefix(got, "Not saved: this looks like a password or key") {
			t.Errorf("result %q, want it refused", got)
		}
		if body := call(m, 7, "memory", "read_memory", `{"file":"notes"}`); strings.Contains(body, "Tr0ub4dor") {
			t.Errorf("notes.md = %q, want it unchanged", body)
		}
	})

	t.Run("memory.2 an edit elsewhere in a file that already holds a secret is saved", func(t *testing.T) {
		t.Parallel()
		m, home := newMemory(t)
		notes := filepath.Join(home, "bots", "7", "memory", "notes.md")
		if err := os.MkdirAll(filepath.Dir(notes), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(notes, []byte("# notes\n- password: hunter22\n- tea\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		call(m, 7, "memory", "edit_memory", `{"file":"notes","old":"tea","new":"coffee"}`)
		if body, err := os.ReadFile(notes); err != nil || string(body) != "# notes\n- password: hunter22\n- coffee\n" {
			t.Errorf("notes.md = %q, %v, want coffee", body, err)
		}
	})

	t.Run("memory.2 an edit can take out a secret that is already there", func(t *testing.T) {
		t.Parallel()
		m, home := newMemory(t)
		notes := filepath.Join(home, "bots", "7", "memory", "notes.md")
		if err := os.MkdirAll(filepath.Dir(notes), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(notes, []byte("# notes\n- password: hunter22\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		call(m, 7, "memory", "edit_memory", `{"file":"notes","old":"- password: hunter22\n","new":""}`)
		if body, err := os.ReadFile(notes); err != nil || string(body) != "# notes\n" {
			t.Errorf("notes.md = %q, %v, want the password gone", body, err)
		}
	})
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

func TestDraftFor(t *testing.T) {
	t.Parallel()

	t.Run("cards.7 a message comes from a saved draft only when it holds the draft as whole words, half of it or more", func(t *testing.T) {
		t.Parallel()
		for _, tt := range []struct {
			name, draft, message string
			want                 bool
		}{
			{"one word inside another", "Yes", "Yesterday's deploy went fine", false},
			{"one word in a longer message", "Yes", "Yes, go ahead", false},
			{"two words that start a longer message", "Sounds good", "Sounds good, let's do Tuesday at 3 then", false},
			{"one word alone", "Yes", " Yes\n", true},
			{"ends inside a word", "on call", "Ask the on callers", false},
			{"starts inside a word", "on call", "Ask Sharon call it off", false},
			{"ends before an apostrophe", "Yes we can", "Yes we can't", false},
			{"a greeting before the draft", "Shipping 4.2 today.", "Hi Sam, Shipping 4.2 today.", true},
			{"other line breaks", "Shipping 4.2 today.\nNotes follow.", "Shipping 4.2\ntoday. Notes follow.", true},
		} {
			t.Run(tt.name, func(t *testing.T) {
				m, _ := newMemory(t)
				input, _ := json.Marshal(map[string]string{"about": "a draft", "text": tt.draft})
				call(m, 7, "progress", "save_progress", string(input))
				if id, _ := m.DraftFor(7, tt.message); (id != "") != tt.want {
					t.Errorf("draft %q, message %q: found %q, want a match: %v", tt.draft, tt.message, id, tt.want)
				}
			})
		}
	})
}
