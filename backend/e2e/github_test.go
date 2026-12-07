package e2e

import (
	"net/http"
	"slices"
	"testing"
	"time"

	"reefbot/api"
	"reefbot/connections"
	"reefbot/internal/fakeapi"
	"reefbot/internal/fakegithub"
)

// startGitHub starts a fake GitHub for the reefd that will run on home, which gets its address in
// REEF_GITHUB_URL. On macOS the sign-in is a keychain entry named for home, so the test's end
// removes it.
func startGitHub(t *testing.T, home string) (*fakegithub.Server, string) {
	t.Helper()
	gh := fakegithub.New(t, fakegithub.Config{})
	t.Cleanup(func() { _ = connections.DeleteGitHub(home) })
	return gh, "REEF_GITHUB_URL=" + gh.URL()
}

// github is GitHub's connection as the app lists it.
func (r *reefd) github(t *testing.T) api.Connection {
	t.Helper()
	for _, c := range r.connections(t, http.MethodGet) {
		if c.Name == connections.GitHub {
			return c
		}
	}
	t.Fatal("GET /api/connections lists no GitHub")
	return api.Connection{}
}

func TestGitHub(t *testing.T) {
	t.Run("github.2 Sign out deletes the token; the bots keep their switch", func(t *testing.T) {
		home := t.TempDir()
		gh, env := startGitHub(t, home)
		r := start(t, home, fakeapi.New(t), env)
		if c := r.github(t); c.Status != api.ConnectionMissing {
			t.Fatalf("before signing in GitHub is %+v, want missing", c)
		}

		var started api.Connection
		decode(t, request(t, r.client, http.MethodPost, r.url+"/api/connections/github/sign-in", ""), &started)
		want := api.Connection{Name: "github", Status: api.ConnectionSigningIn, Code: "WDJB-MJHT",
			URL: gh.URL() + "/login/device"}
		if started != want {
			t.Fatalf("sign-in started %+v, want %+v", started, want)
		}
		for deadline := time.Now().Add(15 * time.Second); r.github(t).Status != api.ConnectionConnected; {
			if time.Now().After(deadline) {
				t.Fatalf("GitHub is still %+v", r.github(t))
			}
			time.Sleep(100 * time.Millisecond)
		}
		if c := r.github(t); c.Login != fakegithub.Login {
			t.Errorf("signed in as %q, want %q", c.Login, fakegithub.Login)
		}
		r.connect(t, `["github","github:ci","github:code"]`)

		if res := request(t, r.client, http.MethodDelete, r.url+"/api/connections/github", ""); res.StatusCode != http.StatusNoContent {
			t.Fatalf("DELETE: %d", res.StatusCode)
		}
		rec, err := connections.ReadGitHub(home)
		if err != nil {
			t.Fatal(err)
		}
		if rec != (connections.GitHubRecord{}) {
			t.Errorf("after signing out the record is %+v, want none", rec)
		}
		if c := r.github(t); c.Status != api.ConnectionMissing {
			t.Errorf("after signing out GitHub is %+v, want missing", c)
		}
		var bots []api.Bot
		decode(t, r.get(t, "/api/bots"), &bots)
		if got, want := bots[0].Connections, []string{"github", "github:ci", "github:code"}; !slices.Equal(got, want) {
			t.Errorf("the bot has %v, want %v", got, want)
		}
	})
}
