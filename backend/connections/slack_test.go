package connections

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"testing"
	"time"

	"reefbot/api"
	"reefbot/internal/fakeslack"
)

// signedIn are Connections for a home of the test's own, signed in to a fake Slack.
func signedIn(t *testing.T, cfg fakeslack.Config) (*Connections, *fakeslack.Server, string) {
	t.Helper()
	home := t.TempDir()
	t.Cleanup(func() { _ = DeleteSlack(home) })
	slack := fakeslack.New(t, cfg)
	t.Setenv("REEF_SLACK_URL", slack.URL())
	c := New(home, slog.New(slog.DiscardHandler))
	t.Cleanup(c.Close)
	state, code := atSlack(t, c)
	if err := c.CompleteSlack(context.Background(), state, code, ""); err != nil {
		t.Fatal(err)
	}
	return c, slack, home
}

// atSlack starts a sign-in and takes it to Slack's page: what the browser would bring back.
func atSlack(t *testing.T, c *Connections) (state, code string) {
	t.Helper()
	conn, err := c.SignInSlack("127.0.0.1:1", "1111111111.2222222222")
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Get(conn.URL)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	back, err := res.Location()
	if err != nil {
		t.Fatal(err)
	}
	return back.Query().Get("state"), back.Query().Get("code")
}

func TestSlackSignInWindow(t *testing.T) {
	t.Run("slack.18 a sign-in the owner left at Slack for over 10 minutes is dropped, and its state refused", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("REEF_SLACK_URL", fakeslack.New(t, fakeslack.Config{}).URL())
		c := New(home, slog.New(slog.DiscardHandler))
		t.Cleanup(c.Close)
		state, code := atSlack(t, c)
		c.slackSigning.started = time.Now().Add(-11 * time.Minute)

		if err := c.CompleteSlack(context.Background(), state, code, ""); err == nil {
			t.Error("the old sign-in was completed")
		}
		if got := c.List()[0]; got != (api.Connection{Name: Slack, Status: api.ConnectionMissing, URL: slackCreateURL()}) {
			t.Errorf("Slack is %+v, want missing", got)
		}
	})
}

func TestSlackAddress(t *testing.T) {
	t.Run("slack.22 a refresh keeps the address, a sign-in kept without one gives none, and a new sign-in replaces it", func(t *testing.T) {
		c, _, home := signedIn(t, fakeslack.Config{SignInLife: 30 * time.Minute})

		run := c.ForRun(context.Background(), []string{Slack})
		if run.Tokens[Slack] != "xoxe.xoxp-2" || run.SlackURL != "https://example.slack.com" {
			t.Errorf("the run has token %q and address %q, want the refreshed token and https://example.slack.com",
				run.Tokens[Slack], run.SlackURL)
		}

		rec, err := ReadSlack(home)
		if err != nil {
			t.Fatal(err)
		}
		rec.URL = ""
		if err := writeSlack(home, rec); err != nil {
			t.Fatal(err)
		}
		if run := c.ForRun(context.Background(), []string{Slack}); run.Tokens[Slack] != "xoxe.xoxp-2" || run.SlackURL != "" {
			t.Errorf("the run has token %q and address %q, want Slack and no address", run.Tokens[Slack], run.SlackURL)
		}

		rec.URL = "https://other.slack.com"
		if err := writeSlack(home, rec); err != nil {
			t.Fatal(err)
		}
		state, code := atSlack(t, c)
		if err := c.CompleteSlack(context.Background(), state, code, ""); err != nil {
			t.Fatal(err)
		}
		if run := c.ForRun(context.Background(), []string{Slack}); run.SlackURL != "https://example.slack.com" {
			t.Errorf("after a sign-in to another workspace the run has address %q, want https://example.slack.com", run.SlackURL)
		}
	})
}

func TestSlackRefresh(t *testing.T) {
	t.Run("slack.19 runs that need a due token at once share one refresh, and get the new token", func(t *testing.T) {
		release := make(chan struct{})
		c, slack, _ := signedIn(t, fakeslack.Config{SignInLife: 30 * time.Minute, HoldRefresh: release})
		refreshes := func() int {
			return len(slices.DeleteFunc(slack.Requests(), func(r fakeslack.Request) bool {
				return r.Form.Get("grant_type") != "refresh_token"
			}))
		}
		got := make(chan string, 2)
		run := func() { got <- c.ForRun(context.Background(), []string{Slack}).Tokens[Slack] }
		go run()
		for end := time.Now().Add(10 * time.Second); refreshes() == 0; time.Sleep(5 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal("no refresh")
			}
		}
		go run()
		time.Sleep(100 * time.Millisecond) // the second run joins the refresh in flight
		close(release)

		for range 2 {
			if token := <-got; token != "xoxe.xoxp-2" {
				t.Errorf("a run got %q, want the refreshed xoxe.xoxp-2", token)
			}
		}
		if n := refreshes(); n != 1 {
			t.Errorf("%d refresh requests, want 1", n)
		}
	})

	t.Run("slack.19 a refresh Slack refuses because the owner's app is gone drops the tokens; a code refused so is a failed sign-in", func(t *testing.T) {
		c, _, home := signedIn(t, fakeslack.Config{SignInLife: 30 * time.Minute})
		gone := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"ok":false,"error":"invalid_client_id"}`))
		}))
		t.Cleanup(gone.Close)
		t.Setenv("REEF_SLACK_URL", gone.URL)

		if run := c.ForRun(context.Background(), []string{Slack}); !slices.Equal(run.SignedOut, []string{Slack}) {
			t.Errorf("the run is signed out of %q, want Slack", run.SignedOut)
		}
		kept := SlackRecord{ClientID: "1111111111.2222222222", Team: fakeslack.Team}
		if got, err := ReadSlack(home); err != nil || got != kept {
			t.Errorf("the record is %+v, %v, want the tokens dropped, the Client ID and team kept", got, err)
		}

		conn, err := c.SignInSlack("127.0.0.1:1", "")
		if err != nil {
			t.Fatal(err)
		}
		page, err := url.Parse(conn.URL)
		if err != nil {
			t.Fatal(err)
		}
		if err := c.CompleteSlack(context.Background(), page.Query().Get("state"), "code", ""); err == nil {
			t.Error("the sign-in was completed")
		}
		if got, want := c.List()[0].Error, "Slack's sign-in didn't finish: connect Slack again."; got != want {
			t.Errorf("Slack's error is %q, want %q", got, want)
		}
	})

	t.Run("slack.19 a token Slack rejects drops the sign-in; one a refresh replaced, or one Slack can't be asked about, doesn't", func(t *testing.T) {
		c, slack, home := signedIn(t, fakeslack.Config{})
		ctx := context.Background()
		rec, err := ReadSlack(home)
		if err != nil {
			t.Fatal(err)
		}
		rec.AccessToken = "xoxe.xoxp-newer"
		if err := writeSlack(home, rec); err != nil {
			t.Fatal(err)
		}
		slack.Revoke()

		if c.SlackRejected(ctx, "xoxe.xoxp-1") {
			t.Error("a token another run's refresh replaced must add no sign-in line")
		}
		if got, _ := ReadSlack(home); got.AccessToken != "xoxe.xoxp-newer" || got.RefreshToken != "xoxe-1-1" {
			t.Errorf("the record is %+v, want it kept", got)
		}
		rec.AccessToken = "xoxe.xoxp-1"
		if err := writeSlack(home, rec); err != nil {
			t.Fatal(err)
		}
		if !c.SlackRejected(ctx, "xoxe.xoxp-1") {
			t.Error("Slack revoked the stored token, want the run to get the sign-in line")
		}
		kept := SlackRecord{ClientID: "1111111111.2222222222", Team: fakeslack.Team}
		if got, err := ReadSlack(home); err != nil || got != kept {
			t.Errorf("the record is %+v, %v, want the tokens dropped, the Client ID and team kept", got, err)
		}
		if !c.SlackRejected(ctx, "xoxe.xoxp-1") {
			t.Error("another run dropped the same token first, want this run to get the sign-in line too")
		}
		if err := c.SignOutSlack(); err != nil {
			t.Fatal(err)
		}
		if c.SlackRejected(ctx, "xoxe.xoxp-1") {
			t.Error("the owner signed out, want no sign-in line")
		}

		if err := writeSlack(home, rec); err != nil {
			t.Fatal(err)
		}
		slack.Stop()
		if c.SlackRejected(ctx, "xoxe.xoxp-1") {
			t.Error("Slack gave no answer: the sign-in must stay")
		}
		if got, _ := ReadSlack(home); got.AccessToken != "xoxe.xoxp-1" {
			t.Errorf("the record is %+v, want it kept", got)
		}
	})
}
