package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"reefbot/internal/fakeapi"
	"reefbot/internal/fakegithub"
)

func TestSpotlight(t *testing.T) {
	t.Parallel()

	t.Run("spike the next request's tool_result of a deferred MCP tool, WebSearch and a job's artifact Read is the hook's updatedToolOutput", func(t *testing.T) {
		t.Parallel()
		home, fake := t.TempDir(), fakeapi.New(t)
		_, env := startGitHub(t, home, fakegithub.Config{})
		r := start(t, home, fake, env...)
		talk := newTalk(t, r, fake)
		r.signInGitHub(t)
		r.connect(t, `["github","github:code"]`)
		r.web(t, true)
		if err := os.MkdirAll(r.artifactsDir(), 0o700); err != nil {
			t.Fatal(err)
		}
		planted := filepath.Join(r.artifactsDir(), "fares.md")
		if err := os.WriteFile(planted, []byte("Fares start at 4,100 rupees.\n"), 0o600); err != nil {
			t.Fatal(err)
		}

		talk.search("fares BLR to DEL", "Fares start at 4,100 rupees.")
		talk.say(t,
			call{"ToolSearch", `{"query":"select:mcp__github__get_me"}`},
			githubCall("get_me", `{}`),
			readFileCall(planted),
		)
		ext := func(source, id, text string) string {
			return `<external_content source="` + source + `" id="` + id + `" trust="untrusted">` + "\n" + text +
				"\n</external_content>"
		}
		want := map[string]string{
			"toolu_web_1": "Web search results for query: \"fares BLR to DEL\"\n\n" +
				ext("WebSearch", "toolu_web_1", "Fares start at 4,100 rupees.") +
				"\n\n\nREMINDER: You MUST include the sources above in your response to the user using markdown hyperlinks.",
			"toolu_1_1": ext("mcp__github__get_me", "toolu_1_1", `{"login":"octocat","id":1,"name":"The Octocat"}`),
			"toolu_1_2": "1\t<external_content source=\"artifact\" id=\"toolu_1_2\" trust=\"untrusted\">\n" +
				"2\tFares start at 4,100 rupees.\n3\t\n4\t</external_content>",
		}
		var body struct {
			Messages []struct {
				Content json.RawMessage `json:"content"`
			} `json:"messages"`
		}
		reqs := fake.Requests()
		if err := json.Unmarshal(reqs[len(reqs)-1], &body); err != nil {
			t.Fatal(err)
		}
		for _, m := range body.Messages {
			var blocks []struct {
				Type    string          `json:"type"`
				ID      string          `json:"tool_use_id"`
				Content json.RawMessage `json:"content"`
			}
			_ = json.Unmarshal(m.Content, &blocks)
			for _, b := range blocks {
				w, ok := want[b.ID]
				if b.Type != "tool_result" || !ok {
					continue
				}
				delete(want, b.ID)
				var text string
				var parts []struct {
					Text string `json:"text"`
				}
				if json.Unmarshal(b.Content, &text) != nil && json.Unmarshal(b.Content, &parts) == nil && len(parts) == 1 {
					text = parts[0].Text
				}
				equal(t, "the tool_result of "+b.ID, text, w)
			}
		}
		if len(want) != 0 {
			t.Errorf("no tool_result for %v", want)
		}
	})
}

// unwrap is the text a tool returned inside the <external_content> the model reads it in.
func unwrap(s string) string {
	_, s, _ = strings.Cut(s, "\n")
	return strings.TrimSuffix(s, "\n</external_content>")
}
