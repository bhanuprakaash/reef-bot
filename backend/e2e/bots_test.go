package e2e

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"reefbot/api"
	"reefbot/internal/fakeapi"
)

func TestBots(t *testing.T) {
	t.Parallel()

	t.Run("bots.1 the owner's name survives a restart", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		fake := fakeapi.New(t)
		r := start(t, home, fake)
		if res := request(t, r.client, http.MethodPut, r.url+"/api/owner", `{"name":"Sam"}`); res.StatusCode != http.StatusNoContent {
			t.Fatalf("set owner: %d", res.StatusCode)
		}
		r.quit(t)

		var owner api.Owner
		decode(t, start(t, home, fake).get(t, "/api/owner"), &owner)
		if owner.Name != "Sam" {
			t.Fatalf("owner after the restart %+v", owner)
		}
	})

	t.Run("bots.4 create with a name makes a bot that answers, with no name it makes nothing", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		fake.Queue(fakeapi.Reply{Text: "Scout here."})
		r := start(t, t.TempDir(), fake)

		res := request(t, r.client, http.MethodPost, r.url+"/api/bots", `{"name":"Scout"}`)
		if res.StatusCode != http.StatusCreated {
			t.Fatalf("create: %d", res.StatusCode)
		}
		var scout api.Bot
		if err := json.NewDecoder(res.Body).Decode(&scout); err != nil {
			t.Fatal(err)
		}
		if scout.Name != "Scout" || scout.Model != "sonnet" || scout.Effort != "medium" || scout.PinnedAt != nil {
			t.Fatalf("created %+v", scout)
		}
		if got := names(r.bots(t)); got != "Scout,Reef" {
			t.Fatalf("bots %s", got)
		}
		if scout.Look != "jellyfish" || scout.Colour != "orange" {
			t.Fatalf("created look %q colour %q", scout.Look, scout.Colour)
		}
		if listed := r.bots(t)[0]; listed.Look != "jellyfish" || listed.Colour != "orange" {
			t.Fatalf("listed look %q colour %q", listed.Look, listed.Colour)
		}

		b := r.as(scout.ID)
		feed := b.watch(t)
		b.send(t, "m1", "hello")
		got := feed.until(t, "the new bot answers", committed(3))
		assertMessages(t, got.Messages, []api.Message{
			{From: api.FromBot, Text: "Hi, I'm Scout. What should I do for you?"},
			{ID: "m1", From: api.FromOwner, Text: "hello", Status: api.StatusDone},
			{From: api.FromBot, Text: "Scout here."},
		})

		for _, body := range []string{`{"name":""}`, `{"name":"   "}`, `{}`} {
			if res := request(t, r.client, http.MethodPost, r.url+"/api/bots", body); res.StatusCode != http.StatusBadRequest {
				t.Errorf("create %s: %d", body, res.StatusCode)
			}
		}
		if got := names(r.bots(t)); got != "Scout,Reef" {
			t.Fatalf("bots after blank names %s", got)
		}
	})

	t.Run("bots.39 a name another bot has is refused in any case; bots that share one already keep it", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		r := start(t, home, fakeapi.New(t))
		scout := r.create(t, "Scout")
		const taken = "Another bot has that name. Choose another name."
		refused(t, request(t, r.client, http.MethodPost, r.url+"/api/bots", `{"name":" SCOUT "}`), taken)
		refused(t, r.patch(t, r.bot, `{"name":"scout"}`), taken)
		if got := names(r.bots(t)); got != "Scout,Reef" {
			t.Fatalf("bots after taken names %s", got)
		}
		if res := r.patch(t, scout, `{"name":"SCOUT"}`); res.StatusCode != http.StatusOK {
			t.Errorf("a bot's own name in another case: %d", res.StatusCode)
		}

		if res := r.patch(t, scout, `{"name":"Zoë"}`); res.StatusCode != http.StatusOK {
			t.Fatalf("rename to Zoë: %d", res.StatusCode)
		}
		refused(t, request(t, r.client, http.MethodPost, r.url+"/api/bots", `{"name":"ZOË"}`), taken)

		if _, err := openDB(t, home).ExecContext(t.Context(), "UPDATE bots SET name = 'Twin'"); err != nil {
			t.Fatal(err)
		}
		if res := r.patch(t, scout, `{"name":"Twin","effort":"low"}`); res.StatusCode != http.StatusOK {
			t.Errorf("saving a bot that shared its name before: %d", res.StatusCode)
		}
	})

	t.Run("bots.5 a model or effort not in the list is a 400 and changes nothing", func(t *testing.T) {
		t.Parallel()
		r := start(t, t.TempDir(), fakeapi.New(t))
		for _, body := range []string{`{"name":"X","model":"gpt-4"}`, `{"name":"X","effort":"max"}`} {
			if res := request(t, r.client, http.MethodPost, r.url+"/api/bots", body); res.StatusCode != http.StatusBadRequest {
				t.Errorf("create %s: %d", body, res.StatusCode)
			}
		}
		for _, body := range []string{`{"name":"X","model":"gpt-4"}`, `{"effort":"max"}`} {
			if res := r.patch(t, r.bot, body); res.StatusCode != http.StatusBadRequest {
				t.Errorf("patch %s: %d", body, res.StatusCode)
			}
		}
		bots := r.bots(t)
		if len(bots) != 1 || bots[0].Name != "Reef" || bots[0].Model != "sonnet" || bots[0].Effort != "medium" {
			t.Fatalf("bots %+v", bots)
		}
	})

	t.Run("bots.6 a change shows in the list and survives a restart", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		fake := fakeapi.New(t)
		r := start(t, home, fake)
		body := `{"name":"Renamed","persona":"Be brief.","model":"haiku","effort":"low","look":"octopus","colour":"teal","pinned":true}`
		if res := r.patch(t, r.bot, body); res.StatusCode != http.StatusOK {
			t.Fatalf("patch: %d", res.StatusCode)
		}

		want := api.Bot{
			ID: r.bot, Name: "Renamed", Persona: "Be brief.", Model: "haiku", Effort: "low",
			Look: "octopus", Colour: "teal", Timezone: _zone,
			Connections: []string{}, Coding: api.CodingOff,
		}
		check := func(when string, bots []api.Bot) {
			t.Helper()
			if len(bots) != 1 || bots[0].PinnedAt == nil {
				t.Fatalf("%s: bots %+v", when, bots)
			}
			got := bots[0]
			got.PinnedAt, got.LastActivity = nil, 0
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("%s: bot %+v, want %+v", when, got, want)
			}
		}
		check("before the restart", r.bots(t))
		r.quit(t)
		check("after the restart", start(t, home, fake).bots(t))
	})

	t.Run("bots.7 the next run uses the bot's current persona, model and effort", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		fake.Queue(fakeapi.Reply{Text: "Arr."})
		r := start(t, t.TempDir(), fake)
		body := `{"persona":"You are a pirate.","model":"opus","effort":"high"}`
		if res := r.patch(t, r.bot, body); res.StatusCode != http.StatusOK {
			t.Fatalf("patch: %d", res.StatusCode)
		}
		feed := r.watch(t)
		r.send(t, "m1", "hello")
		feed.until(t, "the run commits", committed(2))

		reqs := fake.Requests()
		if len(reqs) != 1 {
			t.Fatalf("%d requests", len(reqs))
		}
		var req struct {
			Model  string          `json:"model"`
			System json.RawMessage `json:"system"`
			Output struct {
				Effort string `json:"effort"`
			} `json:"output_config"`
		}
		if err := json.Unmarshal(reqs[0], &req); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(req.Model, "opus") || req.Output.Effort != "high" ||
			!strings.Contains(string(req.System), "You are a pirate.") {
			t.Fatalf("model %q, effort %q, system %s", req.Model, req.Output.Effort, req.System)
		}
	})

	t.Run("bots.20 the time zone defaults to this Mac's, saves, and a bad one is a 400", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		fake := fakeapi.New(t)
		r := start(t, home, fake)
		made := r.as(r.create(t, "Scout"))
		zones := func(r *reefd) string {
			var got []string
			for _, b := range r.bots(t) {
				got = append(got, b.Timezone)
			}
			return strings.Join(got, ",")
		}
		if got := zones(r); got != _zone+","+_zone {
			t.Fatalf("default zones %s, want the seeded and the new bot on %s", got, _zone)
		}

		for _, body := range []string{`{"timezone":"Mars/Olympus"}`, `{"timezone":""}`, `{"timezone":"Local"}`} {
			if res := r.patch(t, made.bot, body); res.StatusCode != http.StatusBadRequest {
				t.Errorf("patch %s: %d", body, res.StatusCode)
			}
		}
		if got := zones(r); got != _zone+","+_zone {
			t.Fatalf("zones after bad patches %s", got)
		}

		if res := r.patch(t, made.bot, `{"timezone":"Pacific/Auckland"}`); res.StatusCode != http.StatusOK {
			t.Fatalf("patch: %d", res.StatusCode)
		}
		want := "Pacific/Auckland," + _zone
		if got := zones(r); got != want {
			t.Fatalf("zones %s, want %s", got, want)
		}
		r.quit(t)
		if got := zones(start(t, home, fake)); got != want {
			t.Fatalf("zones after the restart %s, want %s", got, want)
		}
	})

	t.Run("bots.11 a deleted bot and its messages are gone, also after a restart", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		fake := fakeapi.New(t)
		// The bot is in setup and asks a setup question, so its run has a question row too.
		fake.Queue(
			fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: "toolu_1", Name: "mcp__setup__ask",
				Input: `{"question":"What do you write most?","options":["Emails","Docs"],"n":1,"of":2}`}},
			fakeapi.Reply{Text: "Bye."},
		)
		r := start(t, home, fake)
		gone := r.create(t, "Short-lived")
		b := r.as(gone)
		b.send(t, "m1", "hello")
		// its greeting, the message, the reply
		if got := b.watch(t).until(t, "the bot answers", committed(3)); len(got.Questions) != 1 {
			t.Fatalf("questions %+v, want the one it asked", got.Questions)
		}

		if res := request(t, r.client, http.MethodDelete, fmt.Sprintf("%s/api/bots/%d", r.url, gone), ""); res.StatusCode != http.StatusNoContent {
			t.Fatalf("delete: %d", res.StatusCode)
		}
		check := func(when string, r *reefd) {
			t.Helper()
			if got := names(r.bots(t)); got != "Reef" {
				t.Fatalf("%s: bots %s", when, got)
			}
			if res := r.as(gone).get(t, fmt.Sprintf("/api/bots/%d/stream", gone)); res.StatusCode != http.StatusNotFound {
				t.Errorf("%s: stream %d", when, res.StatusCode)
			}
			body, _ := json.Marshal(api.SendRequest{ID: "m2", Text: "still there?"})
			res := request(t, r.client, http.MethodPost, fmt.Sprintf("%s/api/bots/%d/messages", r.url, gone), string(body))
			if res.StatusCode != http.StatusNotFound {
				t.Errorf("%s: send %d", when, res.StatusCode)
			}
		}
		check("before the restart", r)
		r.quit(t)
		r = start(t, home, fake)
		check("after the restart", r)

		next := r.create(t, "Next")
		if next == gone {
			t.Fatalf("the new bot has the deleted bot's id %d", gone)
		}
		again := r.as(next)
		if got := again.watch(t).until(t, "the first snapshot", first); len(got.Messages) != 1 ||
			got.Messages[0].From != api.FromBot {
			t.Fatalf("a new bot starts with %+v, want its greeting alone", got.Messages)
		}
	})

	t.Run("bots.32 a delete that fails leaves the bot whole, and its stopped message runs again; a delete cut off after the database step moves the bot's folders at the next start", func(t *testing.T) {
		t.Parallel()
		plant := func(t *testing.T, home string, id int64) []string {
			t.Helper()
			dir := filepath.Join(home, "bots", strconv.FormatInt(id, 10))
			files := []string{
				filepath.Join(dir, "memory", "people.md"),
				skillPath(home, id, "status-update"),
				filepath.Join(dir, "artifacts", "plan.md"),
			}
			for _, f := range files {
				writeFile(t, f, "planted")
			}
			return files
		}
		moved := func(home string, id int64) int {
			found, _ := filepath.Glob(filepath.Join(home, "deleted", fmt.Sprintf("%d-*", id)))
			return len(found)
		}

		t.Run("the database step fails", func(t *testing.T) {
			t.Parallel()
			home, fake := t.TempDir(), fakeapi.New(t)
			fake.Queue(fakeapi.Reply{Text: "Long", Pause: make(chan struct{})}, fakeapi.Reply{Text: "Back."})
			r := start(t, home, fake)
			files := plant(t, home, r.bot)
			db := openDB(t, home)
			if _, err := db.Exec(`CREATE TRIGGER keep_bot BEFORE DELETE ON bots
				BEGIN SELECT RAISE(ABORT, 'kept'); END`); err != nil {
				t.Fatal(err)
			}
			feed := r.watch(t)
			r.send(t, "m1", "talk")
			answering(t, fake, 1)

			res := request(t, r.client, http.MethodDelete, fmt.Sprintf("%s/api/bots/%d", r.url, r.bot), "")
			if res.StatusCode != http.StatusInternalServerError {
				t.Fatalf("delete: %d, want 500", res.StatusCode)
			}
			got := feed.until(t, "the message runs again", committed(2))
			assertMessages(t, got.Messages, []api.Message{
				{ID: "m1", From: api.FromOwner, Text: "talk", Status: api.StatusDone},
				{From: api.FromBot, Text: "Back."},
			})
			if got := names(r.bots(t)); got != "Reef" {
				t.Errorf("bots %s, want Reef", got)
			}
			for _, f := range files {
				equal(t, f, readFile(t, f), "planted")
			}
			if n := moved(home, r.bot); n != 0 {
				t.Errorf("%d folders moved to deleted/, want none", n)
			}

			if _, err := db.Exec("DROP TRIGGER keep_bot"); err != nil {
				t.Fatal(err)
			}
			fake.Queue(fakeapi.Reply{Text: "Still here."})
			r.send(t, "m2", "again")
			got = feed.until(t, "a new message gets its reply", committed(4))
			if reply := got.Messages[3].Text; reply != "Still here." {
				t.Errorf("reply %q, want %q", reply, "Still here.")
			}
		})

		t.Run("a folder move that fails, or reefd quitting, leaves the folders for the next start", func(t *testing.T) {
			t.Parallel()
			home, fake := t.TempDir(), fakeapi.New(t)
			r := start(t, home, fake)
			gone := r.create(t, "Cut off")
			files := plant(t, home, gone)
			// A folder move that fails leaves the same state as reefd quitting after the database step,
			// and a file where deleted/ goes makes it fail, even as root.
			blocker := filepath.Join(home, "deleted")
			writeFile(t, blocker, "in the way")

			if res := request(t, r.client, http.MethodDelete, fmt.Sprintf("%s/api/bots/%d", r.url, gone), ""); res.StatusCode != http.StatusNoContent {
				t.Fatalf("delete: %d", res.StatusCode)
			}
			if got := names(r.bots(t)); got != "Reef" {
				t.Fatalf("bots %s, want Reef", got)
			}
			for _, f := range files {
				equal(t, f, readFile(t, f), "planted")
			}
			r.quit(t)
			if err := os.Remove(blocker); err != nil {
				t.Fatal(err)
			}

			r = start(t, home, fake)
			if got := names(r.bots(t)); got != "Reef" {
				t.Fatalf("bots %s, want Reef", got)
			}
			noFile(t, filepath.Join(home, "bots", strconv.FormatInt(gone, 10)))
			for _, suffix := range []string{"*Z", "*-skills", "*-artifacts"} {
				found, _ := filepath.Glob(filepath.Join(home, "deleted", fmt.Sprintf("%d-%s", gone, suffix)))
				if len(found) != 1 {
					t.Errorf("deleted/%d-%s: %v, want one", gone, suffix, found)
				}
			}
		})
	})

	t.Run("bots.14 two bots run at the same time", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		release := make(chan struct{})
		fake.Queue(fakeapi.Reply{Text: "One.", Pause: release}, fakeapi.Reply{Text: "Two.", Pause: release})
		r := start(t, t.TempDir(), fake)
		first, second := r, r.as(r.create(t, "Second"))
		feeds := []*feed{first.watch(t), second.watch(t)}
		first.send(t, "m1", "go")
		second.send(t, "m1", "go")

		answering(t, fake, 1)
		answering(t, fake, 2)
		for _, f := range feeds {
			f.until(t, "both runs show at once", running)
		}
		close(release)
		var replies []string
		for i, f := range feeds {
			got := f.until(t, "both commit", committed(2+i)) // the second has its greeting too
			replies = append(replies, got.Messages[len(got.Messages)-1].Text)
		}
		if got := strings.Join(replies, ","); got != "One.,Two." && got != "Two.,One." {
			t.Fatalf("replies %s", got)
		}
	})

	t.Run("bots.9 rows are ordered newest activity first", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		fake.Queue(fakeapi.Reply{Text: "Ada here."}, fakeapi.Reply{Text: "Reef here."})
		r := start(t, t.TempDir(), fake)
		ada := r.as(r.create(t, "Ada"))
		r.create(t, "Bo")
		if got := names(r.bots(t)); got != "Bo,Ada,Reef" {
			t.Fatalf("bots %s, want Bo,Ada,Reef", got)
		}

		ada.send(t, "m1", "hello Ada")
		ada.watch(t).until(t, "Ada answers", committed(3))
		if got := names(r.bots(t)); got != "Ada,Bo,Reef" {
			t.Fatalf("bots after Ada's reply %s, want Ada,Bo,Reef", got)
		}

		r.send(t, "m1", "hello Reef")
		r.watch(t).until(t, "Reef answers", committed(2))
		if got := names(r.bots(t)); got != "Reef,Ada,Bo" {
			t.Fatalf("bots after Reef's reply %s, want Reef,Ada,Bo", got)
		}
	})

	t.Run("bots.23 pinned bots come first in pin order, then the rest; unpin moves a bot back", func(t *testing.T) {
		t.Parallel()
		r := start(t, t.TempDir(), fakeapi.New(t))
		ada, bo := r.create(t, "Ada"), r.create(t, "Bo")
		r.create(t, "Cy")
		if got := names(r.bots(t)); got != "Cy,Bo,Ada,Reef" {
			t.Fatalf("bots %s, want Cy,Bo,Ada,Reef", got)
		}
		pin := func(id int64, on bool) {
			t.Helper()
			res := r.patch(t, id, fmt.Sprintf(`{"pinned":%t}`, on))
			if res.StatusCode != http.StatusOK {
				t.Fatalf("pin %d %t: %d", id, on, res.StatusCode)
			}
			var b api.Bot
			if err := json.NewDecoder(res.Body).Decode(&b); err != nil {
				t.Fatal(err)
			}
			if on && b.PinnedAt == nil {
				t.Fatalf("pin %d %t: PinnedAt is nil", id, on)
			}
			// Pin order is the pin's millisecond; two pins in one millisecond tie.
			for on && time.Now().UnixMilli() <= *b.PinnedAt {
				runtime.Gosched()
			}
		}

		pin(r.bot, true)
		pin(ada, true)
		pin(bo, true)
		if got := names(r.bots(t)); got != "Reef,Ada,Bo,Cy" {
			t.Fatalf("bots with Reef, Ada, Bo pinned in that order %s, want Reef,Ada,Bo,Cy", got)
		}
		pin(r.bot, false)
		if got := names(r.bots(t)); got != "Ada,Bo,Cy,Reef" {
			t.Fatalf("bots with Reef unpinned %s, want Ada,Bo,Cy,Reef", got)
		}
		pin(ada, false)
		pin(bo, false)
		if got := names(r.bots(t)); got != "Cy,Bo,Ada,Reef" {
			t.Fatalf("bots with none pinned %s, want Cy,Bo,Ada,Reef", got)
		}
	})

	t.Run("bots.42 a pin past 15 is refused, also when two come at once; more from before the limit stay", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		r := start(t, home, fakeapi.New(t))
		ids := []int64{r.bot}
		for i := range 17 {
			ids = append(ids, r.create(t, fmt.Sprintf("Bot %d", i)))
		}
		pin := func(id int64, on bool) int {
			t.Helper()
			return r.patch(t, id, fmt.Sprintf(`{"pinned":%t}`, on)).StatusCode
		}
		pinned := func() int {
			t.Helper()
			n := 0
			for _, b := range r.bots(t) {
				if b.PinnedAt != nil {
					n++
				}
			}
			return n
		}
		for _, id := range ids[:14] {
			if code := pin(id, true); code != http.StatusOK {
				t.Fatalf("pin %d: %d", id, code)
			}
		}

		// One place is left for the four.
		codes := make(chan int, 4)
		for _, id := range ids[14:] {
			go func() {
				req, err := http.NewRequestWithContext(t.Context(), http.MethodPatch,
					fmt.Sprintf("%s/api/bots/%d", r.url, id), strings.NewReader(`{"pinned":true}`))
				if err != nil {
					codes <- 0
					return
				}
				res, err := r.client.Do(req)
				if err != nil {
					codes <- 0
					return
				}
				_ = res.Body.Close()
				codes <- res.StatusCode
			}()
		}
		got := map[int]int{}
		for range 4 {
			got[<-codes]++
		}
		if got[http.StatusOK] != 1 || got[http.StatusBadRequest] != 3 || pinned() != api.MostPinned {
			t.Fatalf("four pins at once with 14 pinned: %v, %d pinned; want one 200, three 400s and 15", got, pinned())
		}

		var refused int64
		for _, b := range r.bots(t) {
			if b.PinnedAt == nil {
				refused = b.ID
			}
		}
		res := r.patch(t, refused, `{"pinned":true,"name":"Renamed"}`)
		var said api.Error
		if err := json.NewDecoder(res.Body).Decode(&said); err != nil {
			t.Fatal(err)
		}
		if res.StatusCode != http.StatusBadRequest || said.Error != "You can pin up to 15 bots. Unpin one first." {
			t.Fatalf("a 16th pin: %d %q", res.StatusCode, said.Error)
		}
		for _, b := range r.bots(t) {
			if b.Name == "Renamed" {
				t.Fatal("the refused pin renamed the bot")
			}
		}
		// Pinning a pinned bot again changes nothing, so it is no new pin.
		if code := pin(ids[0], true); code != http.StatusOK {
			t.Fatalf("pin a pinned bot with 15 pinned: %d", code)
		}

		if _, err := openDB(t, home).ExecContext(t.Context(), "UPDATE bots SET pinned_at = id WHERE id != ?", refused); err != nil {
			t.Fatal(err)
		}
		if got := pinned(); got != 17 {
			t.Fatalf("%d pinned from before the limit, want 17", got)
		}
		on := ids[:0:0]
		for _, id := range ids {
			if id != refused {
				on = append(on, id)
			}
		}
		for i, want := range []int{http.StatusBadRequest, http.StatusBadRequest, http.StatusOK} {
			if code := pin(on[i], false); code != http.StatusOK {
				t.Fatalf("unpin with %d pinned: %d", 17-i, code)
			}
			if code := pin(refused, true); code != want {
				t.Fatalf("pin with %d pinned: %d, want %d", 16-i, code, want)
			}
		}
	})

	t.Run("bots.13 a reply to a bot that is not open updates the list stream", func(t *testing.T) {
		t.Parallel()
		fake := fakeapi.New(t)
		release := make(chan struct{})
		fake.Queue(fakeapi.Reply{Text: "All done.", Pause: release})
		r := start(t, t.TempDir(), fake)
		list := r.watchBots(t)
		if got := names(list.until(t, "the first list", func([]api.Bot) bool { return true })); got != "Reef" {
			t.Fatalf("first list %s", got)
		}

		a := r.as(r.create(t, "A"))
		a.send(t, "m1", "hello")
		scout := func(bots []api.Bot) api.Bot {
			for _, b := range bots {
				if b.Name == "A" {
					return b
				}
			}
			return api.Bot{}
		}
		got := scout(list.until(t, "A running with its message", func(bots []api.Bot) bool {
			return scout(bots).Running && scout(bots).Preview == "hello"
		}))
		if got.Preview != "hello" || !got.Running {
			t.Fatalf("A while it works: %+v", got)
		}

		close(release)
		got = scout(list.until(t, "A done with the reply", func(bots []api.Bot) bool {
			return !scout(bots).Running && scout(bots).Preview == "All done."
		}))
		if got.Preview != "All done." || got.Running {
			t.Fatalf("A after the reply: %+v", got)
		}
	})
}
