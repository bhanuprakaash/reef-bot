package run

import (
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"reefbot/artifacts"
	"reefbot/jobs"
	"reefbot/prompt"
	"reefbot/protocol"
	"reefbot/store"
)

// read runs the hook of a run of bot id for the PostToolUse of tool called with input, as claude
// does: only when a PostToolUse matcher of the run matches tool. It returns what the run has read
// from outside once it is done.
func read(t *testing.T, wk *Worker, id int64, tool string, input any) store.Reads {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"tool_name": tool, "tool_input": input})
	if err != nil {
		t.Fatal(err)
	}
	var outside store.Reads
	spec := wk.spec(t.Context(), &bot{id: id}, store.Claim{}, prompt.Plan{}, toolset{}, &outside, nil)
	for _, h := range spec.Hooks {
		if h.Event != "PostToolUse" {
			continue
		}
		re, err := regexp.Compile(h.Matcher)
		if err != nil {
			t.Fatal(err)
		}
		if re.MatchString(tool) {
			spec.Hook(protocol.HookParams{Event: "PostToolUse", Input: raw})
			break
		}
	}
	return outside
}

func worker(t *testing.T) (*Worker, int64) {
	t.Helper()
	home := t.TempDir()
	st, err := store.Open(t.Context(), home)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	bots, err := st.Bots(t.Context())
	if err != nil || len(bots) != 1 {
		t.Fatalf("Bots = %v, %v", bots, err)
	}
	return &Worker{store: st, art: artifacts.New(home), log: slog.New(slog.DiscardHandler)}, bots[0].ID
}

func TestSpec_outsideReads(t *testing.T) {
	t.Parallel()

	t.Run("web.9 reading a research job with jobs sets the outside-read flag", func(t *testing.T) {
		t.Parallel()
		wk, bot := worker(t)
		for _, j := range []store.NewJob{
			{ID: "r1", Key: "r1", Bot: bot, Kind: jobs.KindResearch, Brief: "{}"},
			{ID: "c1", Key: "c1", Bot: bot, Kind: jobs.KindCode, Brief: "{}", Repo: "/work/a", RepoName: "a"},
		} {
			if err := wk.store.AddJob(t.Context(), j); err != nil {
				t.Fatal(err)
			}
		}
		tests := []struct {
			name string
			give string
			want store.Reads
		}{
			{"a research job", "r1", store.Reads{store.ReadResearch}},
			{"a code job", "c1", nil},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				got := read(t, wk, bot, jobs.ReadTool, map[string]string{"id": tt.give})
				if !slices.Equal(got, tt.want) {
					t.Errorf("reads %v, want %v", got, tt.want)
				}
			})
		}
	})

	t.Run("art.6 reading an artifact a job made sets the outside-read flag; reading one the bot made does not", func(t *testing.T) {
		t.Parallel()
		wk, bot := worker(t)
		if _, err := wk.art.Add(bot, "r1", "fares.md", strings.NewReader("Fares.\n")); err != nil {
			t.Fatal(err)
		}
		own := filepath.Join(wk.art.Dir(bot), "own.md")
		if err := os.WriteFile(own, []byte("# Own\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := wk.art.Commit(bot, own); err != nil {
			t.Fatal(err)
		}
		tests := []struct {
			name string
			give string
			want store.Reads
		}{
			{"made by a job", "fares.md", store.Reads{store.ReadArtifact}},
			{"made by the bot", "own.md", nil},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				got := read(t, wk, bot, "Read", map[string]string{"file_path": filepath.Join(wk.art.Dir(bot), tt.give)})
				if !slices.Equal(got, tt.want) {
					t.Errorf("reads %v, want %v", got, tt.want)
				}
			})
		}
	})
}
