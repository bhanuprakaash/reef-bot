package run

import (
	"fmt"
	"testing"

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

		got := snapshot(store.Chat{}, 0, "", nil, nil, nil, made).Artifacts
		if len(got) != 50 {
			t.Fatalf("the snapshot carries %d artifacts, want 50", len(got))
		}
		if got[0].Name != "note-0000.md" || got[49].Name != "note-0049.md" {
			t.Errorf("the snapshot runs from %s to %s, want the newest 50 in order", got[0].Name, got[49].Name)
		}
	})
}
