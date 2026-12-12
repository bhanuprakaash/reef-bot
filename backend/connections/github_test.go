package connections

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"reefbot/engine"
	"reefbot/internal/fakegithub"
)

func TestGitHubRejected(t *testing.T) {
	t.Run("github.16 a run whose token another bot's refresh replaced gets no sign-in line, and the sign-in stays", func(t *testing.T) {
		home := t.TempDir()
		t.Cleanup(func() { _ = DeleteGitHub(home) })
		gh := fakegithub.New(t, fakegithub.Config{})
		t.Setenv("REEF_GITHUB_URL", gh.URL())
		c := New(engine.Config{}, home, slog.New(slog.DiscardHandler))
		t.Cleanup(c.Close)
		ctx := context.Background()

		if _, err := c.SignInGitHub(ctx); err != nil {
			t.Fatal(err)
		}
		var rec GitHubRecord
		var err error
		for deadline := time.Now().Add(10 * time.Second); rec.AccessToken == ""; time.Sleep(10 * time.Millisecond) {
			if rec, err = ReadGitHub(home); rec.AccessToken == "" && time.Now().After(deadline) {
				t.Fatalf("no sign-in: %+v, %v", rec, err)
			}
		}
		runToken, err := c.githubToken(ctx)
		if err != nil || runToken != "gho_1" {
			t.Fatalf("the run got %q, %v, want gho_1", runToken, err)
		}

		rec.ExpiresAt = time.Now().Add(10 * time.Minute)
		if err := writeGitHub(home, rec); err != nil {
			t.Fatal(err)
		}
		if other, err := c.githubToken(ctx); err != nil || other != "gho_2" {
			t.Fatalf("the other bot got %q, %v, want the refreshed gho_2", other, err)
		}

		if c.GitHubRejected(ctx, runToken) {
			t.Error("GitHub rejected gho_1, which a refresh replaced: the run must get no sign-in line")
		}
		got, err := ReadGitHub(home)
		if err != nil {
			t.Fatal(err)
		}
		if got.AccessToken != "gho_2" || got.RefreshToken != "ghr_2" || got.Login != fakegithub.Login {
			t.Errorf("the record is %+v, want the refreshed gho_2 and ghr_2 for octocat", got)
		}

		gh.Revoke()
		if !c.GitHubRejected(ctx, "gho_2") {
			t.Error("GitHub rejected the stored gho_2, want the run to get the sign-in line")
		}
		if got, err := ReadGitHub(home); err != nil || got != (GitHubRecord{Login: fakegithub.Login}) {
			t.Errorf("the record is %+v, %v, want the tokens dropped and the login kept", got, err)
		}
	})
}
