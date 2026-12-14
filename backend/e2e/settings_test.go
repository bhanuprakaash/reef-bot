package e2e

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"reefbot/api"
	"reefbot/internal/fakeapi"
)

func TestRename(t *testing.T) {
	t.Parallel()
	const before = "You help Sam plan their week. Sam's calendar first, Sam. Not Samantha's, not Sam2."
	// named is a reefd whose owner is Sam, with two personas that name him and a me.md that does.
	named := func(t *testing.T) (r *reefd, fake *fakeapi.Server, home string, other int64, me string) {
		fake, home = fakeapi.New(t), t.TempDir()
		r = start(t, home, fake)
		if res := request(t, r.client, http.MethodPut, r.url+"/api/owner", `{"name":"Sam"}`); res.StatusCode != http.StatusNoContent {
			t.Fatalf("set owner: %d", res.StatusCode)
		}
		r.patch(t, r.bot, fmt.Sprintf(`{"persona":%q}`, before))
		other = r.create(t, "Scout")
		r.patch(t, other, `{"persona":"You keep {owner} posted."}`)
		me = filepath.Join(home, "memory", "me.md")
		writeFile(t, me, _meHead+"- Sam likes short replies\n")
		return r, fake, home, other, me
	}
	// renamed is named, then renamed to Alex.
	renamed := func(t *testing.T) (r *reefd, fake *fakeapi.Server, home string) {
		r, fake, home, _, _ = named(t)
		if res := request(t, r.client, http.MethodPut, r.url+"/api/owner", `{"name":"Alex","from":"Sam"}`); res.StatusCode != http.StatusNoContent {
			t.Fatalf("rename: %d", res.StatusCode)
		}
		return r, fake, home
	}

	t.Run("settings.6 a blank name is a 400 and changes nothing", func(t *testing.T) {
		t.Parallel()
		r, _, _, _, _ := named(t)
		for _, body := range []string{`{"name":""}`, `{"name":"  "}`} {
			if res := request(t, r.client, http.MethodPut, r.url+"/api/owner", body); res.StatusCode != http.StatusBadRequest {
				t.Errorf("%s: %d, want 400", body, res.StatusCode)
			}
		}
		if got := r.owner(t); got != "Sam" {
			t.Errorf("owner %q", got)
		}
		if got := r.persona(t, r.bot); got != before {
			t.Errorf("persona %q", got)
		}
	})

	t.Run("settings.4 a rename replaces the old name as a whole word in every persona, and memory stays", func(t *testing.T) {
		t.Parallel()
		r, _, _, other, me := named(t)
		if res := request(t, r.client, http.MethodPut, r.url+"/api/owner", `{"name":"Alex","from":"Sam"}`); res.StatusCode != http.StatusNoContent {
			t.Fatalf("rename: %d", res.StatusCode)
		}
		if got := r.owner(t); got != "Alex" {
			t.Errorf("owner %q", got)
		}
		want := "You help Alex plan their week. Alex's calendar first, Alex. Not Samantha's, not Sam2."
		if got := r.persona(t, r.bot); got != want {
			t.Errorf("persona %q, want %q", got, want)
		}
		if got := r.persona(t, other); got != "You keep {owner} posted." {
			t.Errorf("the other persona %q", got)
		}
		if got := readFile(t, me); got != _meHead+"- Sam likes short replies\n" {
			t.Errorf("me.md changed: %q", got)
		}
	})

	t.Run("settings.3 the new name survives a restart", func(t *testing.T) {
		t.Parallel()
		r, fake, home := renamed(t)
		r.quit(t)
		bot := r.bot
		r = start(t, home, fake).as(bot)
		if got := r.owner(t); got != "Alex" {
			t.Errorf("after a restart the owner is %q", got)
		}
	})

	t.Run("settings.5 the next run's prompt has the new name, in {owner} and the persona", func(t *testing.T) {
		t.Parallel()
		r, fake, _ := renamed(t)
		feed := r.watch(t)
		fake.Queue(fakeapi.Reply{Text: "Hi Alex."})
		r.send(t, "m1", "Hello")
		feed.until(t, "the run commits", committed(2))
		var req struct {
			System []block `json:"system"`
		}
		if err := json.Unmarshal(fake.Requests()[0], &req); err != nil {
			t.Fatal(err)
		}
		sys := req.System[len(req.System)-1].Text
		for _, want := range []string{
			"You are a personal bot for Alex,",
			"<persona>\nYou help Alex plan their week. Alex's calendar first, Alex.",
		} {
			if !strings.Contains(sys, want) {
				t.Errorf("system prompt lacks %q:\n%s", want, sys)
			}
		}
		if strings.Contains(strings.ReplaceAll(sys, "Samantha", ""), "Sam ") {
			t.Errorf("system prompt still names Sam:\n%s", sys)
		}
	})
}

func TestRename_Typing(t *testing.T) {
	t.Parallel()
	r := start(t, t.TempDir(), fakeapi.New(t))
	put := func(body string) {
		t.Helper()
		if res := request(t, r.client, http.MethodPut, r.url+"/api/owner", body); res.StatusCode != http.StatusNoContent {
			t.Fatalf("%s: %d", body, res.StatusCode)
		}
	}
	put(`{"name":"Sam"}`)
	const persona = "You help Sam. I mean it. SamSam stays."
	r.patch(t, r.bot, fmt.Sprintf(`{"persona":%q}`, persona))

	t.Run("settings.11 saving a name while typing leaves the personas, and the name is stored trimmed", func(t *testing.T) {
		put(`{"name":"I"}`)
		put(`{"name":"  Ian  "}`)
		if got := r.owner(t); got != "Ian" {
			t.Errorf("owner %q, want Ian", got)
		}
		if got := r.persona(t, r.bot); got != persona {
			t.Errorf("persona %q, want it as it was", got)
		}
	})

	t.Run("settings.12 the rename from the name editing began, after half-typed saves, changes the personas once", func(t *testing.T) {
		put(`{"name":"I"}`)
		put(`{"name":"  Ian  "}`)
		put(`{"name":" Ian ","from":" Sam "}`)
		if got := r.owner(t); got != "Ian" {
			t.Errorf("owner %q", got)
		}
		if want := "You help Ian. I mean it. SamSam stays."; r.persona(t, r.bot) != want {
			t.Errorf("persona %q, want %q", r.persona(t, r.bot), want)
		}
	})
}

func TestShowHome(t *testing.T) {
	t.Parallel()
	bin := t.TempDir()
	opened := filepath.Join(bin, "opened")
	writeFile(t, filepath.Join(bin, "open"), "#!/bin/sh\necho \"$@\" > "+opened+"\n")
	if err := os.Chmod(filepath.Join(bin, "open"), 0o755); err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	r := start(t, home, fakeapi.New(t), "PATH="+bin+":"+os.Getenv("PATH"))

	t.Run("settings.7 Show in Finder opens the home folder", func(t *testing.T) {
		var h api.Home
		decode(t, r.get(t, "/api/home"), &h)
		if h.Path != home {
			t.Errorf("home %q, want %q", h.Path, home)
		}
		if res := request(t, r.client, http.MethodPost, r.url+"/api/home/show", ""); res.StatusCode != http.StatusNoContent {
			t.Fatalf("show: %d", res.StatusCode)
		}
		if got := readFile(t, opened); got != home+"\n" {
			t.Errorf("open was given %q, want %q", got, home)
		}
	})
}

func TestCodingAgent(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	r := start(t, home, fakeapi.New(t))
	coding := func() api.CodingSettings {
		var c api.CodingSettings
		decode(t, r.get(t, "/api/coding"), &c)
		return c
	}
	put := func(body string) int {
		return request(t, r.client, http.MethodPut, r.url+"/api/coding", body).StatusCode
	}

	t.Run("settings.18 the job and verifier models are refused when the same, and Remove forgets a repo", func(t *testing.T) {
		if got, want := coding(), (api.CodingSettings{JobModel: "sonnet", VerifierModel: "opus", CodeUSD: 5, ExploreUSD: 2, ResearchUSD: 1, VerifierUSD: 2}); got != want {
			t.Fatalf("the models at first %+v, want %+v", got, want)
		}
		if got := put(`{"jobModel":"opus","verifierModel":"opus"}`); got != http.StatusBadRequest {
			t.Errorf("the same model for both: %d, want 400", got)
		}
		if got, want := coding(), (api.CodingSettings{JobModel: "sonnet", VerifierModel: "opus", CodeUSD: 5, ExploreUSD: 2, ResearchUSD: 1, VerifierUSD: 2}); got != want {
			t.Errorf("after the refusal the models are %+v, want %+v", got, want)
		}
		if got := put(`{"jobModel":"opus","verifierModel":"haiku"}`); got != http.StatusOK {
			t.Errorf("two different models: %d, want 200", got)
		}
		if got, want := coding(), (api.CodingSettings{JobModel: "opus", VerifierModel: "haiku", CodeUSD: 5, ExploreUSD: 2, ResearchUSD: 1, VerifierUSD: 2}); got != want {
			t.Errorf("after the change the models are %+v, want %+v", got, want)
		}

		seedRepo(t, home, "payments-api", newRepo(t))
		seedRepo(t, home, "billing", newRepo(t))
		repos := repoList(t, r)
		if len(repos) != 2 {
			t.Fatalf("repos %+v, want the two saved", repos)
		}
		for _, repo := range repos {
			res := request(t, r.client, http.MethodDelete, fmt.Sprintf("%s/api/repos/%d", r.url, repo.ID), "")
			if res.StatusCode != http.StatusNoContent {
				t.Errorf("DELETE %s: %d, want 204", repo.Name, res.StatusCode)
			}
			for _, left := range repoList(t, r) {
				if left.ID == repo.ID {
					t.Errorf("%s is still listed after Remove", repo.Name)
				}
			}
		}
		if got := repoList(t, r); len(got) != 0 {
			t.Errorf("repos after both Removes: %+v, want none", got)
		}
	})
}

func TestCodingLimits(t *testing.T) {
	t.Parallel()
	r := start(t, t.TempDir(), fakeapi.New(t))
	coding := func() api.CodingSettings {
		var c api.CodingSettings
		decode(t, r.get(t, "/api/coding"), &c)
		return c
	}
	put := func(body string) int {
		return request(t, r.client, http.MethodPut, r.url+"/api/coding", body).StatusCode
	}

	t.Run("settings.25 the cost limits are $5 for code, $2 for explore, $1 for research and $2 for the verifier until set, and a PUT of the four shows in the next GET", func(t *testing.T) {
		if got, want := coding(), (api.CodingSettings{JobModel: "sonnet", VerifierModel: "opus", CodeUSD: 5, ExploreUSD: 2, ResearchUSD: 1, VerifierUSD: 2}); got != want {
			t.Fatalf("the settings at first %+v, want %+v", got, want)
		}
		set := `{"jobModel":"sonnet","verifierModel":"opus","codeUSD":7.5,"exploreUSD":3,"researchUSD":0.5,"verifierUSD":4}`
		if got := put(set); got != http.StatusOK {
			t.Fatalf("PUT: %d, want 200", got)
		}
		if got, want := coding(), (api.CodingSettings{JobModel: "sonnet", VerifierModel: "opus", CodeUSD: 7.5, ExploreUSD: 3, ResearchUSD: 0.5, VerifierUSD: 4}); got != want {
			t.Errorf("after the PUT the settings are %+v, want %+v", got, want)
		}
	})

	t.Run("settings.26 a PUT with a zero cost limit keeps the stored one", func(t *testing.T) {
		if got := put(`{"jobModel":"sonnet","verifierModel":"opus","codeUSD":7.5,"exploreUSD":3,"researchUSD":0.5,"verifierUSD":4}`); got != http.StatusOK {
			t.Fatalf("first PUT: %d, want 200", got)
		}
		if got := put(`{"jobModel":"opus","verifierModel":"haiku","exploreUSD":9}`); got != http.StatusOK {
			t.Fatalf("PUT: %d, want 200", got)
		}
		if got, want := coding(), (api.CodingSettings{JobModel: "opus", VerifierModel: "haiku", CodeUSD: 7.5, ExploreUSD: 9, ResearchUSD: 0.5, VerifierUSD: 4}); got != want {
			t.Errorf("after a PUT of one limit the settings are %+v, want %+v", got, want)
		}
		if got := put(`{"jobModel":"sonnet","verifierModel":"opus"}`); got != http.StatusOK {
			t.Fatalf("two-field PUT: %d, want 200", got)
		}
		if got, want := coding(), (api.CodingSettings{JobModel: "sonnet", VerifierModel: "opus", CodeUSD: 7.5, ExploreUSD: 9, ResearchUSD: 0.5, VerifierUSD: 4}); got != want {
			t.Errorf("after a PUT of the models only the settings are %+v, want %+v", got, want)
		}
	})
}

func TestSharedMemory(t *testing.T) {
	t.Parallel()

	t.Run("settings.9 me.md and people.md are listed, and an edit writes the file with no card", func(t *testing.T) {
		t.Parallel()
		fake, home := fakeapi.New(t), t.TempDir()
		r := start(t, home, fake)
		var m api.SharedMemory
		decode(t, r.get(t, "/api/shared-memory"), &m)
		want := []api.MemoryFile{
			{Name: "me.md", About: "Me: who the owner is and how they like things", Lines: 1},
			{Name: "people.md", About: "People: who's who and how to reach them", Lines: 1},
		}
		if len(m.Files) != 2 || m.Files[0] != want[0] || m.Files[1] != want[1] {
			t.Errorf("files %+v, want %+v", m.Files, want)
		}
		text := _meHead + "- Prefers Slack DMs over email\n"
		var read api.SharedFile
		decode(t, r.get(t, "/api/shared-memory/me.md"), &read)
		body, _ := json.Marshal(api.SharedFile{Name: "me.md", Text: text, Hash: read.Hash})
		if res := request(t, r.client, http.MethodPut, r.url+"/api/shared-memory/me.md", string(body)); res.StatusCode != http.StatusNoContent {
			t.Fatalf("save: %d", res.StatusCode)
		}
		if got := readFile(t, filepath.Join(home, "memory", "me.md")); got != text {
			t.Errorf("me.md %q", got)
		}
		var f api.SharedFile
		decode(t, r.get(t, "/api/shared-memory/me.md"), &f)
		if f.Text != text || f.Hash == read.Hash {
			t.Errorf("read back %q", f.Text)
		}
		for _, name := range []string{"loops.md", "..%2Freef.db"} {
			if res := request(t, r.client, http.MethodPut, r.url+"/api/shared-memory/"+name, string(body)); res.StatusCode != http.StatusNotFound {
				t.Errorf("save %s: %d, want 404", name, res.StatusCode)
			}
		}

		people := _peopleHead + "- Priya Rao leads infra\n"
		decode(t, r.get(t, "/api/shared-memory/people.md"), &read)
		if read.Text != _peopleHead {
			t.Errorf("people.md opens with %q, want its starter", read.Text)
		}
		body, _ = json.Marshal(api.SharedFile{Name: "people.md", Text: people, Hash: read.Hash})
		if res := request(t, r.client, http.MethodPut, r.url+"/api/shared-memory/people.md", string(body)); res.StatusCode != http.StatusNoContent {
			t.Fatalf("save people.md: %d", res.StatusCode)
		}
		if got := readFile(t, filepath.Join(home, "memory", "people.md")); got != people {
			t.Errorf("people.md %q", got)
		}
		if got := readFile(t, filepath.Join(home, "memory", "me.md")); got != text {
			t.Errorf("me.md %q after saving people.md, want it as it was", got)
		}

		feed := r.watch(t)
		look := fakeapi.ToolUse{ID: "toolu_1", Name: "mcp__memory__read_memory", Input: `{"file":"people.md"}`}
		fake.Queue(fakeapi.Reply{Tool: &look}, fakeapi.Reply{Text: "Noted."})
		r.send(t, "m1", "Hello")
		snap := feed.until(t, "the run commits", committed(2))
		if len(snap.Cards) != 0 || len(snap.Notices) != 0 {
			t.Errorf("cards %+v, notices %+v, want none", snap.Cards, snap.Notices)
		}
		if !strings.Contains(string(fake.Requests()[0]), "Prefers Slack DMs over email") {
			t.Error("the next run's request lacks the edit")
		}
		if !strings.Contains(string(fake.Requests()[1]), "Priya Rao leads infra") {
			t.Error("the run's read of people.md lacks the edit")
		}
	})

	t.Run("settings.13 an edit of a file a bot wrote since it was read is a 409 and writes nothing", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		r := start(t, home, fakeapi.New(t))
		me := filepath.Join(home, "memory", "me.md")
		var read api.SharedFile
		decode(t, r.get(t, "/api/shared-memory/me.md"), &read)

		botText := _meHead + "- A bot wrote this while the editor was open\n"
		writeFile(t, me, botText)
		mine, _ := json.Marshal(api.SharedFile{Name: "me.md", Text: _meHead + "- Mine\n", Hash: read.Hash})
		res := request(t, r.client, http.MethodPut, r.url+"/api/shared-memory/me.md", string(mine))
		var e api.Error
		_ = json.NewDecoder(res.Body).Decode(&e)
		if res.StatusCode != http.StatusConflict || e.Error != "me.md changed since you opened it" {
			t.Errorf("stale save: %d %q, want 409 and the changed message", res.StatusCode, e.Error)
		}
		if got := readFile(t, me); got != botText {
			t.Errorf("me.md %q, want the bot's text kept", got)
		}

		var fresh api.SharedFile
		decode(t, r.get(t, "/api/shared-memory/me.md"), &fresh)
		if fresh.Text != botText || fresh.Hash == read.Hash {
			t.Fatalf("read again: %+v", fresh)
		}
		mine, _ = json.Marshal(api.SharedFile{Name: "me.md", Text: _meHead + "- Mine\n", Hash: fresh.Hash})
		if res := request(t, r.client, http.MethodPut, r.url+"/api/shared-memory/me.md", string(mine)); res.StatusCode != http.StatusNoContent {
			t.Fatalf("save with the new hash: %d", res.StatusCode)
		}
		if got := readFile(t, me); got != _meHead+"- Mine\n" {
			t.Errorf("me.md %q", got)
		}
	})

	t.Run("settings.10 the Daily tidy row says when a tidy last ran", func(t *testing.T) {
		t.Parallel()
		b := newTidyBot(t)
		var m api.SharedMemory
		decode(t, b.r.get(t, "/api/shared-memory"), &m)
		if m.TidyAt != "03:00" || len(m.Tidies) != 0 {
			t.Fatalf("before a tidy: %+v", m)
		}
		before := time.Now()
		for name, head := range map[string]string{"me.md": _meHead, "people.md": _peopleHead} {
			writeFile(t, b.shared(name), head)
		}
		for name, head := range map[string]string{"loops.md": _loopsHead, "done.md": _doneHead} {
			writeFile(t, b.own(name), head)
		}
		b.tidied(t, "me.md", "people.md", "loops.md", "done.md") // nothing to tidy: no model call
		b.night(t)
		decode(t, b.r.get(t, "/api/shared-memory"), &m)
		if len(m.Tidies) != 1 || m.Tidies[0].State != api.TidyOK || time.UnixMilli(m.Tidies[0].At).Before(before.Add(-time.Second)) {
			t.Errorf("after a tidy: %+v", m)
		}
	})

	t.Run("settings.24 the Daily tidy row names a bot whose latest tidy failed, with its error", func(t *testing.T) {
		t.Parallel()
		b := newTidyBot(t, _retryEnv...)
		b.sleep(t)
		b.fake.Queue(fakeapi.Reply{Status: http.StatusInternalServerError})
		b.wake(t)
		var m api.SharedMemory
		decode(t, b.r.get(t, "/api/shared-memory"), &m)
		if len(m.Tidies) != 1 || m.Tidies[0].Bot != "Reef" || m.Tidies[0].State != api.TidyFailed || m.Tidies[0].Error == "" {
			t.Errorf("after a failed tidy: %+v, want Reef's as failed with an error", m.Tidies)
		}
	})
}
