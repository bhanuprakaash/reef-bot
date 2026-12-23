package run

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"reefbot/api"
	"reefbot/store"
)

func TestSnapshot(t *testing.T) {
	t.Parallel()

	t.Run("art.27 the snapshot carries the newest 50 of 1,000 artifacts", func(t *testing.T) {
		t.Parallel()
		made := make([]api.Artifact, 1000)
		for i := range made {
			made[i] = api.Artifact{Name: fmt.Sprintf("note-%04d.md", i), Updated: int64(1000 - i)}
		}

		got := snapshot(store.Chat{}, 0, "", false, time.Time{}, nil, nil, nil, made).Artifacts
		if len(got) != 50 {
			t.Fatalf("the snapshot carries %d artifacts, want 50", len(got))
		}
		if got[0].Name != "note-0000.md" || got[49].Name != "note-0049.md" {
			t.Errorf("the snapshot runs from %s to %s, want the newest 50 in order", got[0].Name, got[49].Name)
		}
	})

	t.Run("chat.82 while the bot waits for an engine each pending message that is due is queued", func(t *testing.T) {
		t.Parallel()
		c := store.Chat{Messages: []store.Message{
			{ID: "new", Status: api.StatusPending},
			{ID: "retry-passed", Status: api.StatusPending, RetryAt: time.Now().Add(-time.Minute)},
			{ID: "retry-later", Status: api.StatusPending, RetryAt: time.Now().Add(time.Hour)},
			{ID: "running", Status: api.StatusRunning},
			{ID: "done", Status: api.StatusDone},
			{ID: "failed", Status: api.StatusFailed},
			{ID: "bot", FromBot: true},
		}}
		flagged := func(queued bool) []string {
			var ids []string
			for _, m := range snapshot(c, 0, "", queued, time.Time{}, nil, nil, nil, nil).Messages {
				if m.Queued {
					ids = append(ids, m.ID)
				}
			}
			return ids
		}
		if got, want := flagged(true), []string{"new", "retry-passed"}; !slices.Equal(got, want) {
			t.Errorf("waiting for an engine, queued %v, want %v", got, want)
		}
		if got := flagged(false); len(got) != 0 {
			t.Errorf("not waiting for an engine, queued %v, want none", got)
		}
	})
}

func TestAPITimer(t *testing.T) {
	t.Parallel()
	t.Run("timers.64 while a rate limit cools down a fire about to run waits until its reset; one that runs goes on running", func(t *testing.T) {
		t.Parallel()
		reset := time.Now().Add(time.Hour).Truncate(time.Millisecond)
		sooner, later := reset.Add(-time.Minute), reset.Add(time.Minute)
		for _, tt := range []struct {
			name    string
			timer   store.Timer
			cooling time.Time
			running bool
			retry   time.Time
		}{
			{"idle", store.Timer{}, reset, false, time.Time{}},
			{"queued, no limit", store.Timer{Queued: true}, time.Time{}, true, time.Time{}},
			{"queued", store.Timer{Queued: true}, reset, false, reset},
			{"running", store.Timer{Running: true}, reset, true, time.Time{}},
			{"running, with another fire queued", store.Timer{Queued: true, Running: true}, reset, true, time.Time{}},
			{"put back until sooner", store.Timer{RetryAt: sooner}, reset, false, reset},
			{"put back until later", store.Timer{RetryAt: later}, reset, false, later},
			{"put back, no limit", store.Timer{RetryAt: sooner}, time.Time{}, false, sooner},
		} {
			got := apiTimer(tt.timer, tt.cooling)
			var retry time.Time
			if got.RetryAt != nil {
				retry = time.UnixMilli(*got.RetryAt)
			}
			if got.Running != tt.running || !retry.Equal(tt.retry) {
				t.Errorf("%s: running %v, tries again at %v; want %v, %v", tt.name, got.Running, retry, tt.running, tt.retry)
			}
		}
	})
}
