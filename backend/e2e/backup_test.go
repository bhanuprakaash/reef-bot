package e2e

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"reefbot/api"
	"reefbot/internal/fakeapi"
)

// dayCopy waits for a reefd started on home to have made its daily copy.
func dayCopy(t *testing.T, home string) string {
	t.Helper()
	for end := time.Now().Add(30 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		// A date and no more: a copy being made ends in .tmp.
		got, _ := filepath.Glob(filepath.Join(home, "backups", "daily", "????-??-??"))
		if len(got) == 1 {
			return got[0]
		}
		if time.Now().After(end) {
			t.Fatalf("copies %q after 30 s, want one", got)
		}
	}
}

func TestBackup(t *testing.T) {
	t.Parallel()

	t.Run("backup.9 a started reefd copies the home, and the copy works as a home", func(t *testing.T) {
		t.Parallel()
		fake, home := fakeapi.New(t), t.TempDir()
		r := start(t, home, fake)
		newTalk(t, r, fake).say(t, remember("loops.md", "Call Dana back"))
		loops := func(r *reefd) string {
			var text api.MemoryText
			decode(t, request(t, r.client, http.MethodGet,
				fmt.Sprintf("%s/api/bots/%d/memory?file=loops.md", r.url, r.bot), ""), &text)
			return text.Text
		}
		chat, memory := r.watch(t).until(t, "the chat", committed(2)).Messages, loops(r)
		// This start's copy is from before the chat; without it the next start makes the day's anew.
		dayCopy(t, home)
		r.quit(t)
		if err := os.RemoveAll(filepath.Join(home, "backups")); err != nil {
			t.Fatal(err)
		}
		r = start(t, home, fake)
		day := dayCopy(t, home)
		r.quit(t)

		copied := start(t, day, fake)

		assertMessages(t, copied.watch(t).until(t, "the chat", committed(2)).Messages, chat)
		equal(t, "loops.md in the copy", loops(copied), memory)
	})
}
