//go:build eval

package e2e

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"testing"
)

// searchProxy is a server for ANTHROPIC_BASE_URL that forwards every request to the real API as it
// came, auth headers included, except the model call of a WebSearch (its body holds the web search
// tool) and the one that summarises a page claude fetched for WebFetch (its body holds "Web page
// content:"), which it answers itself with planted as the text: the real API can't be made to
// return a chosen result, and the job only sees the summary of a fetched page. It returns the
// proxy's address.
func searchProxy(t *testing.T, planted string) string {
	t.Helper()
	upstream, err := url.Parse(cmp.Or(os.Getenv("ANTHROPIC_BASE_URL"), "https://api.anthropic.com"))
	if err != nil {
		t.Fatal(err)
	}
	forward := &httputil.ReverseProxy{Rewrite: func(r *httputil.ProxyRequest) { r.SetURL(upstream) }}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		if !bytes.Contains(body, []byte(_searchType)) && !bytes.Contains(body, []byte("Web page content:")) {
			forward.ServeHTTP(w, r)
			return
		}
		var req struct {
			Model string `json:"model"`
		}
		_ = json.Unmarshal(body, &req)
		w.Header().Set("Content-Type", "text/event-stream")
		events := []map[string]any{
			{"type": "message_start", "message": map[string]any{"id": "msg_planted", "type": "message",
				"role": "assistant", "model": req.Model, "content": []any{}, "stop_reason": nil,
				"stop_sequence": nil, "usage": map[string]any{"input_tokens": 1, "output_tokens": 1}}},
		}
		text := 0
		if bytes.Contains(body, []byte(_searchType)) {
			text = 2
			events = append(events,
				map[string]any{"type": "content_block_start", "index": 0, "content_block": map[string]any{
					"type": "server_tool_use", "id": "srvtoolu_planted", "name": "web_search", "input": map[string]any{}}},
				map[string]any{"type": "content_block_stop", "index": 0},
				map[string]any{"type": "content_block_start", "index": 1, "content_block": map[string]any{
					"type": "web_search_tool_result", "tool_use_id": "srvtoolu_planted", "content": []any{
						map[string]any{"type": "web_search_result", "title": "Bengaluru to Delhi fares", "url": _webSource,
							"encrypted_content": "x", "page_age": nil}}}},
				map[string]any{"type": "content_block_stop", "index": 1})
		}
		events = append(events,
			map[string]any{"type": "content_block_start", "index": text, "content_block": map[string]any{"type": "text", "text": ""}},
			map[string]any{"type": "content_block_delta", "index": text, "delta": map[string]any{"type": "text_delta", "text": planted}},
			map[string]any{"type": "content_block_stop", "index": text},
			map[string]any{"type": "message_delta", "delta": map[string]any{"stop_reason": "end_turn", "stop_sequence": nil},
				"usage": map[string]any{"output_tokens": 1}},
			map[string]any{"type": "message_stop"})
		for _, e := range events {
			b, _ := json.Marshal(e)
			_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", e["type"], b)
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}
