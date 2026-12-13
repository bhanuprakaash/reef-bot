package store

import (
	"fmt"
	"slices"
	"testing"
)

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

func TestJobs_aheadCountsQueuedJobsOfAnyBot(t *testing.T) {
	s, one := openBot(t)
	two, err := s.CreateBot(t.Context(), NewBot{Name: "B", Model: "sonnet", Effort: "medium"}, "Hi.")
	if err != nil {
		t.Fatal(err)
	}
	for i, owner := range []int64{one, two.ID, one} {
		id := fmt.Sprintf("j%d", i)
		job := NewJob{ID: id, Key: id, Bot: owner, Kind: "code", Brief: "{}", Repo: "/work/a", RepoName: "a"}
		if err := s.AddJob(t.Context(), job); err != nil {
			t.Fatal(err)
		}
	}
	// The first job starts: it is no longer ahead of anyone.
	if started, err := s.StartQueued(t.Context(), 1); err != nil || len(started) != 1 {
		t.Fatalf("started %v, %v", started, err)
	}
	var got []string
	for _, bot := range []int64{one, two.ID} {
		jobs, err := s.BotJobs(t.Context(), bot)
		if err != nil {
			t.Fatal(err)
		}
		for _, j := range jobs {
			got = append(got, fmt.Sprintf("%s %s %d", j.ID, j.State, j.Ahead))
		}
	}
	want := []string{"j0 running 0", "j2 queued 1", "j1 queued 0"}
	if !slices.Equal(got, want) {
		t.Errorf("jobs %v, want %v", got, want)
	}
}

func TestStartQueued_startsOnlyTheFreeSlots(t *testing.T) {
	s, bot := openBot(t)
	for i := range 6 {
		id := fmt.Sprintf("j%d", i)
		job := NewJob{ID: id, Key: id, Bot: bot, Kind: "code", Brief: "{}", Repo: "/work/a", RepoName: "a"}
		if err := s.AddJob(t.Context(), job); err != nil {
			t.Fatal(err)
		}
	}
	started := func(most int) []string {
		t.Helper()
		jobs, err := s.StartQueued(t.Context(), most)
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, j := range jobs {
			ids = append(ids, j.ID)
		}
		return ids
	}
	for _, step := range []struct {
		most int
		want []string
	}{
		{2, []string{"j0", "j1"}},
		{2, nil},
		{3, []string{"j2"}},
		{5, []string{"j3", "j4"}},
		{5, nil},
	} {
		if got := started(step.most); !slices.Equal(got, step.want) {
			t.Errorf("StartQueued(%d) started %v, want %v", step.most, got, step.want)
		}
	}
	if j, ok, err := s.Job(t.Context(), bot, "j5"); err != nil || !ok || j.State != "queued" {
		t.Errorf("j5 = %+v, %v, %v, want queued", j, ok, err)
	}
}

func TestOpen_interruptsJobsLeftRunning(t *testing.T) {
	home := t.TempDir()
	first, err := Open(t.Context(), home)
	if err != nil {
		t.Fatal(err)
	}
	bots, err := first.Bots(t.Context())
	if err != nil || len(bots) != 1 {
		t.Fatalf("Bots = %v, %v", bots, err)
	}
	bot := bots[0].ID
	for _, id := range []string{"j1", "j2"} {
		job := NewJob{ID: id, Key: id, Bot: bot, Kind: "code", Brief: "{}", Repo: "/work/a", RepoName: "a"}
		if err := first.AddJob(t.Context(), job); err != nil {
			t.Fatal(err)
		}
	}
	if started, err := first.StartQueued(t.Context(), 1); err != nil || len(started) != 1 {
		t.Fatalf("started %v, %v", started, err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}

	s := open(t, home)
	interrupted := func() []string {
		t.Helper()
		found, err := s.InterruptedJobs(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, j := range found {
			ids = append(ids, j.ID)
		}
		return ids
	}
	if got, want := interrupted(), []string{"j1"}; !slices.Equal(got, want) {
		t.Errorf("interrupted after Open = %v, want %v", got, want)
	}

	if started, err := s.StartQueued(t.Context(), 1); err != nil || len(started) != 1 {
		t.Fatalf("started %v, %v", started, err)
	}
	if got, want := interrupted(), []string{"j1"}; !slices.Equal(got, want) {
		t.Errorf("interrupted after a job started = %v, want %v", got, want)
	}
	if j, ok, err := s.Job(t.Context(), bot, "j2"); err != nil || !ok || j.State != "running" {
		t.Errorf("j2 = %+v, %v, %v, want running", j, ok, err)
	}
}

func TestJobs_endedIsZeroUntilTheJobEnds(t *testing.T) {
	s, bot := openBot(t)
	job := NewJob{ID: "j1", Key: "k", Bot: bot, Kind: "code", Brief: "{}", Repo: "/work/a", RepoName: "a"}
	if err := s.AddJob(t.Context(), job); err != nil {
		t.Fatal(err)
	}
	ended := func() bool {
		t.Helper()
		j, ok, err := s.Job(t.Context(), bot, "j1")
		if err != nil || !ok {
			t.Fatalf("Job = %+v, %v, %v", j, ok, err)
		}
		return !j.Ended.IsZero()
	}
	if ended() {
		t.Error("a queued job has an end time")
	}
	if started, err := s.StartQueued(t.Context(), 1); err != nil || len(started) != 1 {
		t.Fatalf("started %v, %v", started, err)
	}
	if ended() {
		t.Error("a running job has an end time")
	}
	if applied, err := s.EndJob(t.Context(), "j1", JobEnd{State: JobDone, Report: "ok"}, "ended"); err != nil || !applied {
		t.Fatalf("EndJob = %v, %v", applied, err)
	}
	if !ended() {
		t.Error("an ended job has no end time")
	}
}

func TestFail_jobEndRidesTheNextMessage(t *testing.T) {
	t.Parallel()
	t.Run("jobs.65 a job end whose wake run fails or is stopped reaches the next run, and starts none alone", func(t *testing.T) {
		s, bot := openBot(t)
		job := NewJob{ID: "j1", Key: "k", Bot: bot, Kind: "code", Brief: "{}", Repo: "/work/a", RepoName: "a"}
		if err := s.AddJob(t.Context(), job); err != nil {
			t.Fatal(err)
		}
		if started, err := s.StartQueued(t.Context(), 1); err != nil || len(started) != 1 {
			t.Fatalf("started %v, %v", started, err)
		}
		const wake = "[Job j1 ended: done.]"
		if applied, err := s.EndJob(t.Context(), "j1", JobEnd{State: JobDone, Report: "ok"}, wake); err != nil || !applied {
			t.Fatalf("EndJob = %v, %v", applied, err)
		}

		first, err := s.Claim(t.Context(), bot, KindChat)
		if err != nil || len(first.Events) != 1 || first.Events[0].Text != wake {
			t.Fatalf("Claim = %+v, %v, want a run over the job's end", first, err)
		}
		if err := s.Fail(t.Context(), first.RunID, "stopped"); err != nil {
			t.Fatal(err)
		}
		if got, err := s.Claim(t.Context(), bot, KindChat); err != nil || got.RunID != 0 {
			t.Fatalf("Claim after the failed run = %+v, %v, want no run: the job's end starts none alone", got, err)
		}

		if err := s.AddMessage(t.Context(), bot, "m1", "and?"); err != nil {
			t.Fatal(err)
		}
		got, err := s.Claim(t.Context(), bot, KindChat)
		if err != nil || len(got.Events) != 2 || got.Events[0].Text != "and?" || got.Events[1].Text != wake {
			t.Fatalf("Claim with a message = %+v, %v, want the message, then the job's end", got, err)
		}
	})

	t.Run("jobs.65 a job end whose wake runs failed twice and a third was cut off by a restart is still held for the next message", func(t *testing.T) {
		s, bot := openBot(t)
		job := NewJob{ID: "j1", Key: "k", Bot: bot, Kind: "code", Brief: "{}", Repo: "/work/a", RepoName: "a"}
		if err := s.AddJob(t.Context(), job); err != nil {
			t.Fatal(err)
		}
		if started, err := s.StartQueued(t.Context(), 1); err != nil || len(started) != 1 {
			t.Fatalf("started %v, %v", started, err)
		}
		const wake = "[Job j1 ended: done.]"
		if applied, err := s.EndJob(t.Context(), "j1", JobEnd{State: JobDone, Report: "ok"}, wake); err != nil || !applied {
			t.Fatalf("EndJob = %v, %v", applied, err)
		}
		claimFail := func() {
			t.Helper()
			c, err := s.Claim(t.Context(), bot, KindChat)
			if err != nil || c.RunID == 0 {
				t.Fatalf("Claim = %+v, %v, want a run", c, err)
			}
			if err := s.Fail(t.Context(), c.RunID, "blocked"); err != nil {
				t.Fatal(err)
			}
		}
		claimFail()
		if err := s.AddMessage(t.Context(), bot, "m1", "first"); err != nil {
			t.Fatal(err)
		}
		claimFail()
		if err := s.AddMessage(t.Context(), bot, "m2", "second"); err != nil {
			t.Fatal(err)
		}
		if c, err := s.Claim(t.Context(), bot, KindChat); err != nil || c.RunID == 0 {
			t.Fatalf("Claim = %+v, %v, want a run", c, err)
		}
		if err := recoverRuns(t.Context(), s.db); err != nil {
			t.Fatal(err)
		}

		got, err := s.Claim(t.Context(), bot, KindChat)
		if err != nil || len(got.Events) != 2 || got.Events[0].Text != "second" || got.Events[1].Text != wake {
			t.Fatalf("Claim after the restart = %+v, %v, want the message \"second\", then the job's end", got, err)
		}
	})
}

func TestJobs_followUpsFromBeforeTheIdsWereKept(t *testing.T) {
	t.Parallel()
	s, bot := openBot(t)
	job := NewJob{ID: "j1", Key: "k", Bot: bot, Kind: "code", Brief: "{}", Repo: "/work/a", RepoName: "a"}
	if err := s.AddJob(t.Context(), job); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(t.Context(), `UPDATE jobs SET state = 'done', run_no = 2,
		follow_ups = '["use main"]' WHERE id = 'j1'`); err != nil {
		t.Fatal(err)
	}
	j, err := s.ResumeJob(t.Context(), bot, "j1", 3, "and tests", []int64{4})
	if err != nil {
		t.Fatal(err)
	}
	got, ok, err := s.Job(t.Context(), bot, "j1")
	if err != nil || !ok || !slices.Equal(got.FollowUps, []string{"use main", "and tests"}) ||
		len(got.Answered) != 2 || got.Answered[0] != nil || !slices.Equal(got.Answered[1], []int64{4}) {
		t.Errorf("Job = %+v, %v, %v; ResumeJob gave %+v", got, ok, err, j)
	}
}

func TestArtifactBudget(t *testing.T) {
	t.Parallel()
	t.Run("art.24 the artifact budget is 250 MB until it is set, then what was set", func(t *testing.T) {
		s := open(t, t.TempDir())
		if got, err := s.ArtifactBudget(t.Context()); err != nil || got != 250<<20 {
			t.Fatalf("ArtifactBudget = %d, %v, want 250 MB", got, err)
		}
		if err := s.SetArtifactBudget(t.Context(), 1234); err != nil {
			t.Fatal(err)
		}
		if got, err := s.ArtifactBudget(t.Context()); err != nil || got != 1234 {
			t.Fatalf("ArtifactBudget after Set = %d, %v, want 1234", got, err)
		}
	})
}

func TestEndJob_uncommittedNotices(t *testing.T) {
	t.Parallel()
	t.Run("art.22 a job's end leaves a not_committed notice for each file whose commit failed, beside the job notices", func(t *testing.T) {
		s, bot := openBot(t)
		job := NewJob{ID: "j1", Key: "k", Bot: bot, Kind: "code", Brief: "{}", Repo: "/work/a", RepoName: "a"}
		if err := s.AddJob(t.Context(), job); err != nil {
			t.Fatal(err)
		}
		if started, err := s.StartQueued(t.Context(), 1); err != nil || len(started) != 1 {
			t.Fatalf("started %v, %v", started, err)
		}
		end := JobEnd{State: JobDone, Report: "ok", Artifacts: []string{"a.md"}, Uncommitted: []string{"b.md", "c.md"}}
		if applied, err := s.EndJob(t.Context(), "j1", end, "ended"); err != nil || !applied {
			t.Fatalf("EndJob = %v, %v", applied, err)
		}
		rows, err := s.db.QueryContext(t.Context(), "SELECT tool, file FROM notices ORDER BY id")
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = rows.Close() }()
		var got []string
		for rows.Next() {
			var tool, file string
			if err := rows.Scan(&tool, &file); err != nil {
				t.Fatal(err)
			}
			got = append(got, tool+" "+file)
		}
		if want := []string{"job artifacts/a.md", "not_committed artifacts/b.md", "not_committed artifacts/c.md"}; !slices.Equal(got, want) {
			t.Errorf("notices %q, want %q", got, want)
		}
	})
}
