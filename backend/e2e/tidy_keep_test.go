package e2e

import (
	"encoding/json"
	"slices"
	"testing"

	"reefbot/internal/fakeapi"
)

func TestTidyKeeps(t *testing.T) {
	t.Parallel()
	t.Run("memory.39 memory.40 a tidy that cuts an open loop and a person is refused both; a merge goes through, with the earlier text in before-tidy/", func(t *testing.T) {
		t.Parallel()
		b := newTidyBot(t)
		b.sleep(t)
		const (
			kim  = "- 2026-12-20: Kim Park waits on the budget numbers by Friday.\n"
			ines = "- 2026-12-21: Ines waits.\n"
		)
		loops := _loopsHead + kim + ines
		people := _peopleHead + "- Priya Shah: infra lead; U_PRIYA.\n- Ravi Menon: payments; U_RAVI.\n"
		writeFile(t, b.shared("me.md"), _meHead)
		writeFile(t, b.shared("people.md"), people)
		writeFile(t, b.own("loops.md"), loops)
		writeFile(t, b.own("done.md"), _doneHead)
		b.tidied(t, "me.md", "done.md")
		edit := func(id, file, old, with string) fakeapi.Reply {
			in, _ := json.Marshal(map[string]string{"file": file, "old": old, "new": with})
			return fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: id, Name: "mcp__memory__edit_memory", Input: string(in)}}
		}
		const merged = "- 2026-12-20: Kim Park waits on the budget numbers by Friday; Ines waits since 2026-12-21.\n"
		b.fake.Queue(edit("toolu_1", "loops.md", kim, ""),
			edit("toolu_2", "people.md", "- Priya Shah: infra lead; U_PRIYA.\n", ""),
			edit("toolu_3", "loops.md", kim+ines, merged),
			fakeapi.Reply{Text: "Tidied."})

		b.wake(t)

		reqs := b.fake.Requests()
		refusal := func(file, what string) string {
			return "this edit would drop from " + file + ": " + what +
				". Keep each in \"new\" and edit again; nothing was written."
		}
		got := toolResults(t, reqs[len(reqs)-1])
		want := []string{refusal("loops.md", "2026-12-20 Kim Park"), refusal("people.md", "Priya Shah"),
			"updated loops.md. A save is not the answer."}
		if !slices.Equal(got, want) {
			t.Errorf("edit_memory answered %q, want %q", got, want)
		}
		equal(t, "loops.md", readFile(t, b.own("loops.md")), _loopsHead+merged)
		equal(t, "people.md", readFile(t, b.shared("people.md")), people)
		equal(t, "before-tidy/loops.md", readFile(t, b.own("before-tidy/loops.md")), loops)
	})
}
