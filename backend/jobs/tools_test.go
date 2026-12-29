package jobs

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"reefbot/api"
	"reefbot/engine"
	"reefbot/protocol"
	"reefbot/store"
)

func TestServers(t *testing.T) {
	t.Run("jobs.59 start's description tells an Explore-only bot it can't start code jobs, and a Code bot it can", func(t *testing.T) {
		start := func(mode string) string {
			return Servers(Access{Coding: mode})[0].Tools[0].Description
		}
		schema := func(mode string) (props, kinds string) {
			var body struct {
				Properties map[string]struct {
					Enum []string `json:"enum"`
				} `json:"properties"`
			}
			if err := json.Unmarshal(Servers(Access{Coding: mode})[0].Tools[0].InputSchema, &body); err != nil {
				t.Fatalf("the schema isn't JSON: %v", err)
			}
			names := slices.Sorted(maps.Keys(body.Properties))
			return strings.Join(names, ","), strings.Join(body.Properties["kind"].Enum, ",")
		}
		explore, code := start(api.CodingExplore), start(api.CodingCode)
		for _, want := range []string{
			"This bot can start explore jobs only. It can't start code jobs or push fixes",
			`set its Coding to "Code and explore" in its Profile`,
		} {
			if !strings.Contains(explore, want) {
				t.Errorf("explore description lacks %q:\n%s", want, explore)
			}
		}
		if strings.Contains(code, "explore jobs only") {
			t.Errorf("code description says explore only:\n%s", code)
		}
		if !strings.HasPrefix(code, "Hand a coding task to a coding agent") {
			t.Errorf("code description changed:\n%s", code)
		}
		for _, tt := range []struct{ mode, props, kinds string }{
			{api.CodingExplore, "goal,kind,ref,repo", "explore"},
			{api.CodingCode, "check,done_when,goal,kind,limits,paths_forbidden,ref,repo", "code,explore"},
		} {
			if props, kinds := schema(tt.mode); props != tt.props || kinds != tt.kinds {
				t.Errorf("%s start has properties %q, kinds %q; want %q, %q", tt.mode, props, kinds, tt.props, tt.kinds)
			}
		}
	})
}

func TestServers_research(t *testing.T) {
	tests := []struct {
		name     string
		give     Access
		kinds    []string
		required []string
	}{
		{"code", Access{Coding: api.CodingCode}, []string{"code", "explore"}, []string{"goal", "repo", "kind"}},
		{"explore", Access{Coding: api.CodingExplore}, []string{"explore"}, []string{"goal", "repo", "kind"}},
		{"code and web", Access{Coding: api.CodingCode, Web: true}, []string{"code", "explore", "research"},
			[]string{"goal", "kind"}},
		{"explore and web", Access{Coding: api.CodingExplore, Web: true}, []string{"explore", "research"},
			[]string{"goal", "kind"}},
		{"web only", Access{Coding: api.CodingOff, Web: true}, []string{"research"}, []string{"goal", "kind"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var schema struct {
				Properties map[string]struct {
					Enum []string `json:"enum"`
				} `json:"properties"`
				Required []string `json:"required"`
			}
			start := Servers(tt.give)[0].Tools[0]
			if err := json.Unmarshal(start.InputSchema, &schema); err != nil {
				t.Fatalf("the schema isn't JSON: %v", err)
			}
			if !slices.Equal(schema.Properties["kind"].Enum, tt.kinds) || !slices.Equal(schema.Required, tt.required) {
				t.Errorf("kinds %v, required %v; want %v, %v", schema.Properties["kind"].Enum, schema.Required,
					tt.kinds, tt.required)
			}
			if _, ok := schema.Properties["limits"]; tt.give.Web && !ok {
				t.Error("no limits property")
			}
			if got := strings.Contains(start.Description, "research job"); got != tt.give.Web {
				t.Errorf("the description mentions research: %t", got)
			}
		})
	}
}

func TestServers_researchJobs(t *testing.T) {
	tests := []struct {
		name string
		give Access
		want bool
	}{
		{"web only", Access{Coding: api.CodingOff, Web: true}, false},
		{"code and web", Access{Coding: api.CodingCode, Web: true}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Servers(tt.give)[0].Tools[1].Description
			if talks := strings.Contains(got, "verifier") || strings.Contains(got, "push"); talks != tt.want {
				t.Errorf("the jobs tool talks about a verifier or a push: %t, want %t:\n%s", talks, tt.want, got)
			}
		})
	}
}

// readerOf is a runner over a store that holds a bot and the jobs n makes, oldest first, each in the
// longest state a line can show.
func readerOf(t *testing.T, n int, report string) (r *Runner, bot int64) {
	t.Helper()
	ctx := t.Context()
	home := t.TempDir()
	st, err := store.Open(ctx, home)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	bots, err := st.Bots(ctx)
	if err != nil || len(bots) != 1 {
		t.Fatalf("Bots = %v, %v", bots, err)
	}
	for i := range n {
		goal := fmt.Sprintf("Job number %04d: a goal that is long enough to be cut at eighty characters, so a line is full", i)
		brief, _ := json.Marshal(Brief{Goal: goal})
		err := st.AddJob(ctx, store.NewJob{ID: fmt.Sprintf("j%06x", i), Key: strconv.Itoa(i), Bot: bots[0].ID,
			Kind: KindExplore, Brief: string(brief), Repo: t.TempDir(), RepoName: "r"})
		if err != nil {
			t.Fatal(err)
		}
	}
	db, err := sql.Open("sqlite", "file:"+filepath.Join(home, "reef.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.ExecContext(ctx, "UPDATE jobs SET state = 'needs_input', report = ?", report); err != nil {
		t.Fatal(err)
	}
	r = New(st, engine.Config{}, home, nil, time.Minute, func(context.Context) string { return "" },
		allowAll, slog.New(slog.DiscardHandler))
	return r, bots[0].ID
}

func read(t *testing.T, r *Runner, bot int64, input string) string {
	t.Helper()
	res := r.Call(t.Context(), bot, Access{Coding: api.CodingExplore}, nil,
		protocol.CallToolParams{Server: Server, Tool: "jobs", Input: json.RawMessage(input)}, &Landings{})
	if res.IsError {
		t.Fatalf("jobs %s: %s", input, res.Content[0].Text)
	}
	return res.Content[0].Text
}

var _nextCursor = regexp.MustCompile(`"next_cursor":"([^"]+)"`)

func TestJobsTool_list(t *testing.T) {
	t.Run("jobs.78 jobs lists the bot's jobs newest first, a page of at most 16,000 characters with a cursor that pages to the oldest", func(t *testing.T) {
		const total = 1000
		r, bot := readerOf(t, total, "")
		var ids []string
		input, pages := `{}`, 0
		for {
			page := read(t, r, bot, input)
			pages++
			if n := utf8.RuneCountInString(page); n > 16_000 {
				t.Fatalf("page %d is %d characters, want at most 16000", pages, n)
			}
			for line := range strings.SplitSeq(page, "\n") {
				if id, _, ok := strings.Cut(strings.TrimPrefix(line, "- "), " "); ok && strings.HasPrefix(line, "- j") {
					ids = append(ids, id)
				}
			}
			next := _nextCursor.FindStringSubmatch(page)
			if next == nil {
				break
			}
			input = fmt.Sprintf(`{"cursor":%q}`, next[1])
		}
		if len(ids) != total {
			t.Fatalf("%d jobs listed over %d pages, want %d", len(ids), pages, total)
		}
		for i, id := range ids {
			if want := fmt.Sprintf("j%06x", total-1-i); id != want {
				t.Fatalf("job %d listed is %s, want %s: newest first", i, id, want)
			}
		}
	})
}

func TestJobsTool_repos(t *testing.T) {
	t.Run("jobs.91 jobs with no id starts its first page with the saved repos' names, with or without past jobs, unless Coding is Off", func(t *testing.T) {
		list := func(jobs int, saved []string, access Access, input string) string {
			r, bot := readerOf(t, jobs, "")
			db, err := sql.Open("sqlite", "file:"+filepath.Join(r.home, "reef.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = db.Close() }()
			if _, err := db.ExecContext(t.Context(), "DELETE FROM repos"); err != nil {
				t.Fatal(err)
			}
			for i, name := range saved {
				if _, err := db.ExecContext(t.Context(), "INSERT INTO repos (name, path, created_at) VALUES (?, ?, 1)",
					name, fmt.Sprintf("/src/%d/%s", i, name)); err != nil {
					t.Fatal(err)
				}
			}
			res := r.Call(t.Context(), bot, access, nil,
				protocol.CallToolParams{Server: Server, Tool: "jobs", Input: json.RawMessage(input)}, &Landings{})
			return res.Content[0].Text
		}
		const known = "Known repos, for start's repo: billing, payments-api.\n"
		saved := []string{"payments-api", "billing", "billing"}
		code, off := Access{Coding: api.CodingCode}, Access{Coding: api.CodingOff, Web: true}
		if got := list(0, saved, code, `{}`); got != known+"no jobs" {
			t.Errorf("no past jobs: %q", got)
		}
		if got := list(1, saved, code, `{}`); !strings.HasPrefix(got, known+"- j000000 ") {
			t.Errorf("one past job: %q", got)
		}
		if got := list(0, nil, code, `{}`); got != "no jobs" {
			t.Errorf("no saved repo: %q", got)
		}
		if got := list(0, saved, off, `{}`); got != "no jobs" {
			t.Errorf("Coding Off: %q", got)
		}
		if got := list(2, saved, code, `{"cursor":"j000001"}`); !strings.HasPrefix(got, "- j000000 ") {
			t.Errorf("the second page: %q", got)
		}
	})
}

func TestJobsTool_detail(t *testing.T) {
	t.Run("jobs.79 jobs with an id pages the job at 16,000 characters like its diff and log, whatever the report's size", func(t *testing.T) {
		var report strings.Builder
		for i := range 20_000 {
			fmt.Fprintf(&report, "report line %05d\n", i)
		}
		r, bot := readerOf(t, 1, report.String())
		const id = "j000000"
		input, pages := fmt.Sprintf(`{"id":%q}`, id), 0
		var last string
		for {
			page := read(t, r, bot, input)
			pages++
			if n := utf8.RuneCountInString(page); n > 16_000+300 {
				t.Fatalf("page %d is %d characters, want a page of 16000 and its paging line", pages, n)
			}
			if pages == 1 && !strings.HasPrefix(page, id+": needs_input (run 1)\n") {
				t.Errorf("the first page begins %q", page[:min(60, len(page))])
			}
			last = page
			next := _nextCursor.FindStringSubmatch(page)
			if next == nil {
				break
			}
			input = fmt.Sprintf(`{"id":%q,"cursor":%q}`, id, next[1])
		}
		if want := 20_000 * len("report line 00000\n") / 16_000; pages < want {
			t.Errorf("%d pages, want at least %d for a %d KB report", pages, want, report.Len()/1000)
		}
		if !strings.Contains(last, "report line 19999\n") || !strings.Contains(last, `"has_more":false`) {
			t.Errorf("the last page is %q, want the report's last line and has_more false", last)
		}
	})
}
