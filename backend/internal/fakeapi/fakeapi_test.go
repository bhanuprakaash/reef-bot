package fakeapi_test

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"reefbot/internal/fakeapi"
)

const _body = `{"model":"claude-test","stream":true,"tools":[],"messages":[
	{"role":"user","content":[{"type":"text","text":"hi"}]},
	{"role":"system","content":"env block"}]}`

func post(t *testing.T, api *fakeapi.Server, path string) *http.Response {
	t.Helper()
	return postBody(t, api, path, _body)
}

func postBody(t *testing.T, api *fakeapi.Server, path, body string) *http.Response {
	t.Helper()
	url := strings.TrimPrefix(api.Env()[0], "ANTHROPIC_BASE_URL=") + path
	resp, err := http.Post(url, "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}

func TestServer_Stream(t *testing.T) {
	api := fakeapi.New(t)
	api.Queue(fakeapi.Reply{Text: "Hello there."})

	resp := post(t, api, "/v1/messages?beta=true")
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}

	var events []string
	var text strings.Builder
	for block := range strings.SplitSeq(strings.TrimSpace(string(raw)), "\n\n") {
		name, data, _ := strings.Cut(block, "\ndata: ")
		events = append(events, strings.TrimPrefix(name, "event: "))
		var e struct {
			Message struct {
				Model string `json:"model"`
			} `json:"message"`
			Delta struct {
				Text string `json:"text"`
			} `json:"delta"`
		}
		if err := json.Unmarshal([]byte(data), &e); err != nil {
			t.Fatal(err)
		}
		text.WriteString(e.Delta.Text)
		if name == "event: message_start" && e.Message.Model != "claude-test" {
			t.Errorf("model = %q, want claude-test", e.Message.Model)
		}
	}

	want := []string{
		"message_start", "content_block_start",
		"content_block_delta", "content_block_delta", "content_block_delta",
		"content_block_stop", "message_delta", "message_stop",
	}
	if strings.Join(events, ",") != strings.Join(want, ",") {
		t.Errorf("events = %v, want %v", events, want)
	}
	if text.String() != "Hello there." {
		t.Errorf("text = %q, want %q", text.String(), "Hello there.")
	}
	if got := resp.Header.Get("Content-Type"); got != "text/event-stream" {
		t.Errorf("content-type = %q, want text/event-stream", got)
	}
	if got := api.Prompts(); len(got) != 1 || got[0] != "hi" {
		t.Errorf("prompts = %q, want [hi]", got)
	}
}

func TestServer_Status(t *testing.T) {
	api := fakeapi.New(t)
	api.Queue(fakeapi.Reply{Status: 403})

	resp := post(t, api, "/v1/messages")
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}

	if resp.StatusCode != 403 {
		t.Errorf("status = %d, want 403", resp.StatusCode)
	}
	want := `{"error":{"message":"fakeapi: scripted status 403","type":"permission_error"},"type":"error"}`
	if got := strings.TrimSpace(string(raw)); got != want {
		t.Errorf("body = %s, want %s", got, want)
	}
}

func TestServer_Match(t *testing.T) {
	api := fakeapi.New(t)
	api.Queue(fakeapi.Reply{Text: "b", Match: "job b"}, fakeapi.Reply{Text: "a", Match: "job a"})

	// The first queued reply fits only a request that holds its Match: the other request skips it.
	for _, job := range []string{"job a", "job b"} {
		raw, err := io.ReadAll(postBody(t, api, "/v1/messages", strings.Replace(_body, "hi", job, 1)).Body)
		if err != nil {
			t.Fatal(err)
		}
		if want := `"text":"` + job[4:] + `"`; !strings.Contains(string(raw), want) {
			t.Errorf("reply %s, want %s", raw, want)
		}
	}
}
