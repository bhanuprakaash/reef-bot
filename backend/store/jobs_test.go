package store

import "testing"

func TestAddJob_repoWithTheJob(t *testing.T) {
	s, bot := openBot(t)
	first := NewJob{ID: "j1", Key: "k", Bot: bot, Kind: "code", Brief: "{}", Repo: "/work/a", RepoName: "a"}
	if err := s.AddJob(t.Context(), first); err != nil {
		t.Fatal(err)
	}
	// The same key: the job is refused, and the repo it came with must not be saved alone.
	second := NewJob{ID: "j2", Key: "k", Bot: bot, Kind: "code", Brief: "{}", Repo: "/work/b", RepoName: "b"}
	if err := s.AddJob(t.Context(), second); err == nil {
		t.Fatal("a second job with the same key was stored")
	}
	repos, err := s.Repos(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(repos) != 1 || repos[0].Path != "/work/a" {
		t.Errorf("repos %+v, want only /work/a", repos)
	}
}
