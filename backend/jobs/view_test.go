package jobs

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"reefbot/artifacts"
	"reefbot/engine"
	"reefbot/store"
)

func TestDetail_model(t *testing.T) {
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
	bot := bots[0].ID
	// With no engine to start, a run ends failed at once, which is all this test needs of a session.
	r := New(st, engine.Config{}, home, artifacts.New(home), time.Minute,
		func(context.Context) string { return "" }, allowAll, slog.New(slog.DiscardHandler))
	r.ctx, r.abort, r.wake = ctx, func(error) {}, func(int64) {}
	set, err := st.CodingSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	setting := func(model string) {
		t.Helper()
		set.JobModel = model
		if err := st.SetCodingSettings(ctx, set); err != nil {
			t.Fatal(err)
		}
	}
	names := func(want string) {
		t.Helper()
		if d, err := r.Detail(ctx, bot, "j000001"); err != nil || d.Model != want {
			t.Errorf("the %s job's model = %q, %v; want %q", d.Job.State, d.Model, err, want)
		}
	}
	err = st.AddJob(ctx, store.NewJob{ID: "j000001", Key: "k", Bot: bot, Kind: KindResearch,
		Brief: `{"goal":"Fares?"}`})
	if err != nil {
		t.Fatal(err)
	}

	t.Run("jobs.89 a queued job names the model the setting says now", func(*testing.T) {
		names("sonnet")
		setting("haiku")
		names("haiku")
	})
	t.Run("jobs.89 a job from before its model was kept names none", func(t *testing.T) {
		if started, err := st.StartQueued(ctx, 1, 1); err != nil || len(started) != 1 {
			t.Fatalf("started %v, %v", started, err)
		}
		names("")
	})
	t.Run("jobs.89 a job that ran names the model it ran on, whatever the setting says since", func(t *testing.T) {
		j, _, err := st.Job(ctx, bot, "j000001")
		if err != nil {
			t.Fatal(err)
		}
		r.work(ctx, j, &session{done: make(chan struct{})}, "go", "")
		setting("sonnet")
		names("haiku")
	})
}
