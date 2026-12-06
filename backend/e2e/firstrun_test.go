package e2e

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"reefbot/api"
	"reefbot/internal/fakeapi"
)

// TestFirstRun is POST /api/first-run, which needs no model call.
func TestFirstRun(t *testing.T) {
	t.Parallel()
	r := start(t, t.TempDir(), fakeapi.New(t))
	seeded := r.bot
	r.create(t, "Mine")
	owner := func() string {
		var o api.Owner
		decode(t, r.get(t, "/api/owner"), &o)
		return o.Name
	}
	botNames := func() []string {
		var got []string
		for _, b := range r.bots(t) {
			got = append(got, b.Name)
		}
		slices.Sort(got)
		return got
	}

	for _, body := range []string{`{"name":""}`, `{"name":"   "}`, `not json`} {
		if res := request(t, r.client, http.MethodPost, r.url+"/api/first-run", body); res.StatusCode != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", body, res.StatusCode)
		}
	}
	if got := botNames(); !slices.Equal(got, []string{"Mine", "Reef"}) || owner() != "" {
		t.Fatalf("after the bad requests: bots %v, owner %q", got, owner())
	}

	var made api.Bot
	res := request(t, r.client, http.MethodPost, r.url+"/api/first-run", `{"name":"  Sam "}`)
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("first run: %d", res.StatusCode)
	}
	if err := json.NewDecoder(res.Body).Decode(&made); err != nil {
		t.Fatal(err)
	}
	if made.Name != "Catch-up" || !slices.Equal(made.Connections, []string{"slack"}) ||
		made.Model != "sonnet" || made.Effort != "medium" ||
		!strings.HasPrefix(made.Persona, "You are {owner}'s catch-up bot for work Slack.") ||
		!strings.HasSuffix(made.Persona, "Your tone is a calm colleague: direct, no cheerleading.") {
		t.Fatalf("made %+v", made)
	}
	// The seeded bot is gone and the owner's own bot stays.
	if got := botNames(); !slices.Equal(got, []string{"Catch-up", "Mine"}) || owner() != "Sam" {
		t.Fatalf("after the first run: bots %v, owner %q", got, owner())
	}
	if res := r.get(t, fmt.Sprintf("/api/bots/%d/stream", seeded)); res.StatusCode != http.StatusNotFound {
		t.Errorf("seeded bot's chat: %d, want 404", res.StatusCode)
	}

	res = request(t, r.client, http.MethodPost, r.url+"/api/first-run", `{"name":"Kim"}`)
	if res.StatusCode != http.StatusConflict {
		t.Fatalf("second first run: %d, want 409", res.StatusCode)
	}
	if got := botNames(); !slices.Equal(got, []string{"Catch-up", "Mine"}) || owner() != "Sam" {
		t.Fatalf("after the second: bots %v, owner %q", got, owner())
	}
}

// TestFirstRun_NameSet: a first run refused for a name already set leaves the seeded bot working.
func TestFirstRun_NameSet(t *testing.T) {
	t.Parallel()
	fake := fakeapi.New(t)
	fake.Queue(fakeapi.Reply{Text: "Still here."})
	r := start(t, t.TempDir(), fake)
	if res := request(t, r.client, http.MethodPut, r.url+"/api/owner", `{"name":"Sam"}`); res.StatusCode != http.StatusNoContent {
		t.Fatalf("set owner: %d", res.StatusCode)
	}
	if res := request(t, r.client, http.MethodPost, r.url+"/api/first-run", `{"name":"Kim"}`); res.StatusCode != http.StatusConflict {
		t.Fatalf("first run: %d, want 409", res.StatusCode)
	}
	if got := names(r.bots(t)); got != "Reef" {
		t.Fatalf("bots %s", got)
	}
	feed := r.watch(t)
	r.send(t, "m1", "hello")
	feed.until(t, "the seeded bot answers", committed(2))
}

// TestFirstRun_Twice: two first runs at once, one is made and the other is a 409, never a 404.
func TestFirstRun_Twice(t *testing.T) {
	t.Parallel()
	r := start(t, t.TempDir(), fakeapi.New(t))
	statuses := make(chan int, 2)
	for _, name := range []string{"Sam", "Kim"} {
		go func() {
			res := request(t, r.client, http.MethodPost, r.url+"/api/first-run", `{"name":"`+name+`"}`)
			statuses <- res.StatusCode
		}()
	}
	got := []int{<-statuses, <-statuses}
	slices.Sort(got)
	if !slices.Equal(got, []int{http.StatusCreated, http.StatusConflict}) {
		t.Fatalf("statuses %v, want one 201 and one 409", got)
	}
}
