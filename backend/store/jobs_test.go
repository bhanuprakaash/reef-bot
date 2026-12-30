package store

import (
	"fmt"
	"slices"
	"testing"
	"time"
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
	if started, err := s.StartQueued(t.Context(), 1, 1); err != nil || len(started) != 1 {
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
		jobs, err := s.StartQueued(t.Context(), most, 0)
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

func TestJobs_startedIsTheCurrentRuns(t *testing.T) {
	t.Run("jobs.88 a job's time counts from when its current run left the queue, and a resumed run goes on counting", func(t *testing.T) {
		s, bot := openBot(t)
		if err := s.AddJob(t.Context(), NewJob{ID: "j1", Key: "j1", Bot: bot, Kind: "explore", Brief: "{}"}); err != nil {
			t.Fatal(err)
		}
		hoursAgo := func(set string) {
			t.Helper()
			if _, err := s.db.ExecContext(t.Context(), "UPDATE jobs SET "+set, time.Now().Add(-2*time.Hour).UnixMilli()); err != nil {
				t.Fatal(err)
			}
		}
		age := func(when string, want time.Duration) {
			t.Helper()
			j, _, err := s.Job(t.Context(), bot, "j1")
			if got := time.Since(j.Started); err != nil || got < want || got > want+time.Minute {
				t.Errorf("%s: started %v ago, %v, want %v", when, got, err, want)
			}
		}
		start := func() {
			t.Helper()
			if js, err := s.StartQueued(t.Context(), 0, 1); err != nil || len(js) != 1 {
				t.Fatalf("StartQueued = %v, %v, want j1", js, err)
			}
		}
		hoursAgo("created_at = ?")
		start()
		age("after two hours in the queue", 0)

		hoursAgo("started_at = ?")
		if err := interruptJobs(t.Context(), s.db); err != nil {
			t.Fatal(err)
		}
		if err := s.RunJob(t.Context(), "j1"); err != nil {
			t.Fatal(err)
		}
		age("resumed by a restart", 2*time.Hour)

		if _, err := s.db.ExecContext(t.Context(), "UPDATE jobs SET state = 'done'"); err != nil {
			t.Fatal(err)
		}
		if _, err := s.QueueFollowUp(t.Context(), bot, "j1", "And tests?", nil); err != nil {
			t.Fatal(err)
		}
		hoursAgo("started_at = ?")
		if was, err := s.StopJob(t.Context(), bot, "j1", "stopped", "why"); err != nil || was != JobQueued {
			t.Fatalf("StopJob = %q, %v, want the queued follow-up", was, err)
		}
		if j, _, err := s.Job(t.Context(), bot, "j1"); err != nil || !j.Ended.Equal(j.Started) {
			t.Errorf("a follow-up stopped in the queue ran from %v to %v, %v, want no time", j.Started, j.Ended, err)
		}
		if _, err := s.QueueFollowUp(t.Context(), bot, "j1", "And tests?", nil); err != nil {
			t.Fatal(err)
		}
		start()
		age("a follow-up", 0)
	})
}

func TestStartQueued_poolsAreSeparateAndAFollowUpGoesFirst(t *testing.T) {
	s, bot := openBot(t)
	add := func(id, kind string) {
		t.Helper()
		job := NewJob{ID: id, Key: id, Bot: bot, Kind: kind, Brief: "{}", Repo: "/work/a", RepoName: "a"}
		if err := s.AddJob(t.Context(), job); err != nil {
			t.Fatal(err)
		}
	}
	add("c0", "code")
	if started, err := s.StartQueued(t.Context(), 1, 1); err != nil || len(started) != 1 {
		t.Fatalf("started %v, %v", started, err)
	}
	if err := s.SetJobSession(t.Context(), "c0", "s0"); err != nil {
		t.Fatal(err)
	}
	if applied, err := s.EndJob(t.Context(), "c0", JobEnd{State: JobNeedsInput, Report: "which?"}, "ended"); err != nil || !applied {
		t.Fatalf("EndJob = %v, %v", applied, err)
	}
	add("c1", "code")
	add("e0", "explore")
	add("e1", "research")
	if started, err := s.StartQueued(t.Context(), 1, 1); err != nil || len(started) != 2 {
		t.Fatalf("started %v, %v, want a code job and an explore job, one each", started, err)
	}
	// c1 runs and e0 runs: the code pool and the other are full, and each has a queued job.
	if _, err := s.QueueFollowUp(t.Context(), bot, "c0", "use main", []int64{1}); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, id := range []string{"c0", "e1"} {
		j, _, err := s.Job(t.Context(), bot, id)
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, fmt.Sprintf("%s %s %d %v", j.ID, j.State, j.Ahead, j.Ended.IsZero()))
	}
	if want := []string{"c0 queued 0 true", "e1 queued 0 true"}; !slices.Equal(got, want) {
		t.Errorf("jobs %v, want %v: each pool has its own place, and a queued follow-up holds no end time", got, want)
	}
	if _, err := s.StopJob(t.Context(), bot, "c1", "stopped", "why"); err != nil {
		t.Fatal(err)
	}
	add("c2", "code")
	started, err := s.StartQueued(t.Context(), 1, 1)
	if err != nil || len(started) != 1 || started[0].ID != "c0" {
		t.Errorf("started %+v, %v, want the follow-up c0 before the new job c2", started, err)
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
	if started, err := first.StartQueued(t.Context(), 1, 1); err != nil || len(started) != 1 {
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

	if started, err := s.StartQueued(t.Context(), 1, 1); err != nil || len(started) != 1 {
		t.Fatalf("started %v, %v", started, err)
	}
	if got, want := interrupted(), []string{"j1"}; !slices.Equal(got, want) {
		t.Errorf("interrupted after a job started = %v, want %v", got, want)
	}
	if j, ok, err := s.Job(t.Context(), bot, "j2"); err != nil || !ok || j.State != "running" {
		t.Errorf("j2 = %+v, %v, %v, want running", j, ok, err)
	}
}

func TestRepoByJob_leavesOutJobsWithNoRepo(t *testing.T) {
	s := open(t, t.TempDir())
	bots, err := s.Bots(t.Context())
	if err != nil || len(bots) != 1 {
		t.Fatalf("Bots = %v, %v", bots, err)
	}
	for id, kind := range map[string]string{"j1": "code", "j2": "code", "j3": "research"} {
		repo := "/work/" + id
		if kind == "research" {
			repo = ""
		}
		job := NewJob{ID: id, Key: id, Bot: bots[0].ID, Kind: kind, Brief: "{}", Repo: repo, RepoName: "a"}
		if err := s.AddJob(t.Context(), job); err != nil {
			t.Fatal(err)
		}
	}
	if started, err := s.StartQueued(t.Context(), 1, 1); err != nil || len(started) != 2 {
		t.Fatalf("started %v, %v", started, err)
	}

	got, err := s.RepoByJob(t.Context())
	if err != nil || len(got) != 2 || got["j1"] != "/work/j1" || got["j2"] != "/work/j2" {
		t.Errorf("RepoByJob = %v, %v, want the repos of j1, running, and j2, queued", got, err)
	}
}

func TestSetJobPhase_survivesAnInterruptionAndEndsWithTheJob(t *testing.T) {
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
	if started, err := first.StartQueued(t.Context(), 2, 0); err != nil || len(started) != 2 {
		t.Fatalf("started %v, %v", started, err)
	}
	if _, err := first.StopJob(t.Context(), bot, "j2", "stopped", "why"); err != nil {
		t.Fatal(err)
	}
	if err := first.SetJobPhase(t.Context(), "j2", PhaseVerifying, JobEnd{Report: "late"}, ""); err != nil {
		t.Fatal(err)
	}
	if err := first.SetJobPhase(t.Context(), "j1", PhaseVerifying, JobEnd{Report: "done it"}, ""); err != nil {
		t.Fatal(err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}

	s := open(t, home)
	found, err := s.InterruptedJobs(t.Context())
	if err != nil || len(found) != 1 || found[0].ID != "j1" {
		t.Fatalf("interrupted = %+v, %v, want only j1", found, err)
	}
	if err := s.RunJob(t.Context(), "j1"); err != nil {
		t.Fatal(err)
	}
	end := JobEnd{Report: "done it", Verdict: "pass", Verifier: "fine", USD: 0.5}
	if err := s.SetJobPhase(t.Context(), "j1", PhasePushing, end, "abc123"); err != nil {
		t.Fatal(err)
	}
	j, _, err := s.Job(t.Context(), bot, "j1")
	if err != nil || j.State != JobRunning || j.Phase != PhasePushing || j.VerifiedSHA != "abc123" || j.Report != "done it" ||
		j.Verdict != "pass" || j.Verifier != "fine" || j.USD != 0.5 || j.LastActivity != PhasePushing {
		t.Errorf("j1 = %+v, %v, want it running, pushing abc123, with its report, verdict and cost", j, err)
	}
	if j, _, err := s.Job(t.Context(), bot, "j2"); err != nil || j.State != JobStopped || j.Phase != "" || j.Report != "stopped" {
		t.Errorf("j2 = %+v, %v, want it stopped, in no phase, with its stop report", j, err)
	}
	if applied, err := s.EndJob(t.Context(), "j1", JobEnd{State: JobDone, Report: "done it"}, "ended"); err != nil || !applied {
		t.Fatalf("EndJob = %v, %v", applied, err)
	}
	if j, _, err := s.Job(t.Context(), bot, "j1"); err != nil || j.Phase != "" {
		t.Errorf("j1 = %+v, %v, want no phase once it ended", j, err)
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
	if started, err := s.StartQueued(t.Context(), 1, 1); err != nil || len(started) != 1 {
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
		if started, err := s.StartQueued(t.Context(), 1, 1); err != nil || len(started) != 1 {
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
		if started, err := s.StartQueued(t.Context(), 1, 1); err != nil || len(started) != 1 {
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
	j, err := s.QueueFollowUp(t.Context(), bot, "j1", "and tests", []int64{4})
	if err != nil {
		t.Fatal(err)
	}
	got, ok, err := s.Job(t.Context(), bot, "j1")
	if err != nil || !ok || !slices.Equal(got.FollowUps, []string{"use main", "and tests"}) ||
		len(got.Answered) != 2 || got.Answered[0] != nil || !slices.Equal(got.Answered[1], []int64{4}) {
		t.Errorf("Job = %+v, %v, %v; QueueFollowUp gave %+v", got, ok, err, j)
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
		if started, err := s.StartQueued(t.Context(), 1, 1); err != nil || len(started) != 1 {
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

func TestEndJob_stoppedMeanwhile(t *testing.T) {
	t.Parallel()
	t.Run("jobs.114 a stopped job's end wakes nothing, and its files have their notices after the newest event the chat shows", func(t *testing.T) {
		s, bot := openBot(t)
		job := NewJob{ID: "j1", Key: "k", Bot: bot, Kind: "code", Brief: "{}", Repo: "/work/a", RepoName: "a"}
		if err := s.AddJob(t.Context(), job); err != nil {
			t.Fatal(err)
		}
		if started, err := s.StartQueued(t.Context(), 1, 1); err != nil || len(started) != 1 {
			t.Fatalf("started %v, %v", started, err)
		}
		if err := s.AddMessage(t.Context(), bot, "m1", "stop it"); err != nil {
			t.Fatal(err)
		}
		// A card's outcome is no place in the chat for a notice.
		if _, err := s.db.ExecContext(t.Context(), `INSERT INTO events (bot_id, source, source_id, payload, created_at)
			VALUES (?, 'card', 'c1', '{}', ?)`, bot, nowMs()); err != nil {
			t.Fatal(err)
		}
		if _, err := s.StopJob(t.Context(), bot, "j1", "stopped", "why"); err != nil {
			t.Fatal(err)
		}

		end := JobEnd{State: JobDone, Report: "late", Artifacts: []string{"a.md"}, Uncommitted: []string{"b.md"}}
		if applied, err := s.EndJob(t.Context(), "j1", end, "ended"); err != nil || applied {
			t.Fatalf("EndJob = %v, %v, want it not applied", applied, err)
		}

		chat, err := s.Chat(t.Context(), bot, 40)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, n := range chat.Notices {
			got = append(got, n.After+" "+n.Tool+" "+n.File)
		}
		if want := []string{"m1 job artifacts/a.md", "m1 not_committed artifacts/b.md"}; !slices.Equal(got, want) {
			t.Errorf("the chat's notices %q, want %q", got, want)
		}
		var events int
		if err := s.db.QueryRowContext(t.Context(), "SELECT count(*) FROM events WHERE source = 'job'").Scan(&events); err != nil || events != 0 {
			t.Errorf("%d job events, %v, want none", events, err)
		}
	})
}

func TestQueueFollowUp_dropsTheLastRunsPush(t *testing.T) {
	t.Parallel()
	t.Run("jobs.111 a follow-up starts without why the last run was not pushed, and keeps the PR", func(t *testing.T) {
		for name, pr := range map[string]string{"no PR": "", "a PR": "https://github.com/a/b/pull/1"} {
			t.Run(name, func(t *testing.T) {
				s, bot := openBot(t)
				job := NewJob{ID: "j1", Key: "k", Bot: bot, Kind: "code", Brief: "{}", Repo: "/work/a", RepoName: "a"}
				if err := s.AddJob(t.Context(), job); err != nil {
					t.Fatal(err)
				}
				if started, err := s.StartQueued(t.Context(), 1, 1); err != nil || len(started) != 1 {
					t.Fatalf("started %v, %v", started, err)
				}
				end := JobEnd{State: JobDone, Report: "ok", Push: "not pushed: Coding is off", PR: pr}
				if applied, err := s.EndJob(t.Context(), "j1", end, "ended"); err != nil || !applied {
					t.Fatalf("EndJob = %v, %v", applied, err)
				}
				if _, err := s.QueueFollowUp(t.Context(), bot, "j1", "go on", []int64{1}); err != nil {
					t.Fatal(err)
				}
				if j, _, err := s.Job(t.Context(), bot, "j1"); err != nil || j.Push != pr || j.PR != pr {
					t.Errorf("push %q, PR %q, %v; want both %q", j.Push, j.PR, err, pr)
				}
			})
		}
	})
}
