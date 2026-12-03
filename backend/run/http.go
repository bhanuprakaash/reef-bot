package run

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"reefbot/api"
)

// Handler serves /api (see package api for the routes). Auth is reefd's: it wraps this handler.
func (wk *Worker) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/bots", wk.listBots)
	mux.HandleFunc("POST /api/bots/{bot}/messages", wk.send)
	mux.HandleFunc("POST /api/bots/{bot}/stop", wk.stop)
	mux.HandleFunc("GET /api/bots/{bot}/stream", wk.stream)
	return mux
}

func (wk *Worker) listBots(w http.ResponseWriter, r *http.Request) {
	bots, err := wk.store.Bots(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	out := make([]api.Bot, 0, len(bots))
	for _, b := range bots {
		out = append(out, api.Bot{ID: b.ID, Name: b.Name})
	}
	writeJSON(w, http.StatusOK, out)
}

// send decodes api.SendRequest; ErrInvalid -> 400, ErrNoBot -> 404, ok (new or repeat) -> 202.
func (wk *Worker) send(w http.ResponseWriter, r *http.Request) {
	var req api.SendRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("body: %w", err))
		return
	}
	err := wk.Send(r.Context(), botID(r), req.ID, req.Text)
	switch {
	case errors.Is(err, ErrInvalid):
		writeError(w, http.StatusBadRequest, err)
	case errors.Is(err, ErrNoBot):
		writeError(w, http.StatusNotFound, err)
	case err != nil:
		writeError(w, http.StatusInternalServerError, err)
	default:
		w.WriteHeader(http.StatusAccepted)
	}
}

// stop decodes api.StopRequest -> 204, also when the run already ended.
func (wk *Worker) stop(w http.ResponseWriter, r *http.Request) {
	var req api.StopRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("body: %w", err))
		return
	}
	switch err := wk.Stop(r.Context(), botID(r), req.RunID); {
	case errors.Is(err, ErrNoBot):
		writeError(w, http.StatusNotFound, err)
	case err != nil:
		writeError(w, http.StatusInternalServerError, err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// stream writes Watch's frames as SSE: `event: <name>\ndata: <json>\n\n`, ": ping\n\n" for the zero
// Frame, flushing after each. The request context ends with the client or with reefd
// (http.Server.BaseContext), so Shutdown doesn't wait on open streams.
func (wk *Worker) stream(w http.ResponseWriter, r *http.Request) {
	id := botID(r)
	if _, ok := wk.bots[id]; !ok {
		writeError(w, http.StatusNotFound, ErrNoBot)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	rc := http.NewResponseController(w)
	_ = wk.Watch(r.Context(), id, func(f Frame) error {
		if f.Event == "" {
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
				return err
			}
			return rc.Flush()
		}
		data, err := json.Marshal(f.Data)
		if err != nil {
			return err
		}
		if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", f.Event, data); err != nil {
			return err
		}
		return rc.Flush()
	})
}

// botID is the {bot} path value; one that isn't a number matches no bot.
func botID(r *http.Request) int64 {
	id, _ := strconv.ParseInt(r.PathValue("bot"), 10, 64)
	return id
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, api.Error{Error: err.Error()})
}
