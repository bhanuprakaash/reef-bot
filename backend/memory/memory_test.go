package memory_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"

	"reefbot/memory"
	"reefbot/protocol"
)

func call(m *memory.Memory, bot int64, server, tool, input string) string {
	res, _ := m.Call(bot, "UTC", protocol.CallToolParams{Server: server, Tool: tool, Input: json.RawMessage(input)}, map[string]string{})
	return res.Content[0].Text
}

func TestIndex(t *testing.T) {
	t.Parallel()

	t.Run("memory.6 the index lists each file's and item's first line", func(t *testing.T) {
		t.Parallel()
		m := memory.New(t.TempDir())
		call(m, 7, "memory", "remember", `{"file":"notes","line":"x"}`)
		call(m, 7, "progress", "save_progress", `{"about":"Draft DM to Sam","text":"Hi"}`)
		call(m, 7, "progress", "save_progress", `{"about":"Finish the report","text":"Half done"}`)

		files, progress, err := m.Index(7)
		if err != nil {
			t.Fatal(err)
		}
		wantFiles := []memory.Entry{
			{Name: "done.md", About: "Done: closed loops and how they closed"},
			{Name: "loops.md", About: "Loops: open promises and people waiting"},
			{Name: "me.md", About: "Me: who the owner is and how they like things"},
			{Name: "notes.md", About: "notes"},
			{Name: "people.md", About: "People: who's who and how to reach them"},
		}
		wantProgress := []memory.Entry{
			{Name: "p1", About: "Draft DM to Sam"},
			{Name: "p2", About: "Finish the report"},
		}
		if fmt.Sprint(files) != fmt.Sprint(wantFiles) || fmt.Sprint(progress) != fmt.Sprint(wantProgress) {
			t.Errorf("files %v\nprogress %v", files, progress)
		}
	})
}

func TestRemember(t *testing.T) {
	t.Parallel()

	t.Run("memory.7 bots writing people.md at once all land", func(t *testing.T) {
		t.Parallel()
		m := memory.New(t.TempDir())
		var wg sync.WaitGroup
		for i := range 40 {
			wg.Go(func() {
				call(m, int64(i%4), "memory", "remember", fmt.Sprintf(`{"file":"people.md","line":"person %d"}`, i))
			})
		}
		wg.Wait()

		got := call(m, 0, "memory", "read_memory", `{"file":"people.md"}`)
		for i := range 40 {
			if !strings.Contains(got, fmt.Sprintf(": person %d\n", i)) {
				t.Errorf("person %d is missing:\n%s", i, got)
			}
		}
	})
}
