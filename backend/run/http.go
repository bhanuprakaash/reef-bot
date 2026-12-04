package run

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"reefbot/api"
	"reefbot/store"
)

// Handler serves /api (see package api for the routes). Auth is reefd's: it wraps this handler.
func (wk *Worker) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/bots", wk.listBots)
	mux.HandleFunc("POST /api/bots", wk.createBot)
	mux.HandleFunc("PATCH /api/bots/{bot}", wk.updateBot)
	mux.HandleFunc("DELETE /api/bots/{bot}", wk.deleteBot)
	mux.HandleFunc("GET /api/owner", wk.owner)
	mux.HandleFunc("PUT /api/owner", wk.setOwner)
	mux.HandleFunc("POST /api/bots/{bot}/messages", wk.send)
	mux.HandleFunc("POST /api/bots/{bot}/stop", wk.stop)
	mux.HandleFunc("GET /api/bots/{bot}/stream", wk.stream)
	mux.HandleFunc("GET /api/bots/stream", wk.streamBots)
	return mux
}

func (wk *Worker) listBots(w http.ResponseWriter, r *http.Request) {
	bots, err := wk.apiBots(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, bots)
}

func (wk *Worker) apiBots(ctx context.Context) ([]api.Bot, error) {
	bots, err := wk.store.Bots(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]api.Bot, 0, len(bots))
	for _, b := range bots {
		out = append(out, apiBot(b))
	}
	return out, nil
}

// createBot decodes api.CreateBot -> 201 with the bot.
func (wk *Worker) createBot(w http.ResponseWriter, r *http.Request) {
	var req api.CreateBot
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("body: %w", err))
		return
	}
	b, err := wk.CreateBot(r.Context(), req)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, apiBot(b))
}

// updateBot decodes api.UpdateBot -> 200 with the bot.
func (wk *Worker) updateBot(w http.ResponseWriter, r *http.Request) {
	var req api.UpdateBot
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("body: %w", err))
		return
	}
	b, err := wk.UpdateBot(r.Context(), botID(r), req)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, apiBot(b))
}

func (wk *Worker) deleteBot(w http.ResponseWriter, r *http.Request) {
	if err := wk.DeleteBot(r.Context(), botID(r)); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (wk *Worker) owner(w http.ResponseWriter, r *http.Request) {
	name, err := wk.store.OwnerName(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, api.Owner{Name: name})
}

// setOwner decodes api.Owner -> 204; a blank name is a 400.
func (wk *Worker) setOwner(w http.ResponseWriter, r *http.Request) {
	var req api.Owner
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("body: %w", err))
		return
	}
	if strings.TrimSpace(req.Name) == "" {
		fail(w, fmt.Errorf("%w: name is blank", ErrInvalid))
		return
	}
	if err := wk.store.SetOwnerName(r.Context(), req.Name); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// send decodes api.SendRequest; ErrInvalid -> 400, ErrNoBot -> 404, ok (new or repeat) -> 202.
func (wk *Worker) send(w http.ResponseWriter, r *http.Request) {
	var req api.SendRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("body: %w", err))
		return
	}
	if err := wk.Send(r.Context(), botID(r), req.ID, req.Text); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

// stop decodes api.StopRequest -> 204, also when the run already ended.
func (wk *Worker) stop(w http.ResponseWriter, r *http.Request) {
	var req api.StopRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("body: %w", err))
		return
	}
	if err := wk.Stop(r.Context(), botID(r), req.RunID); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// stream writes Watch's frames as SSE.
func (wk *Worker) stream(w http.ResponseWriter, r *http.Request) {
	id := botID(r)
	if _, err := wk.bot(id); err != nil {
		fail(w, err)
		return
	}
	_ = wk.Watch(r.Context(), id, sse(w))
}

// streamBots writes WatchBots' frames as SSE.
func (wk *Worker) streamBots(w http.ResponseWriter, r *http.Request) {
	_ = wk.WatchBots(r.Context(), sse(w))
}

// sse starts an event stream and returns the emit that writes a frame to it: `event: <name>\ndata:
// <json>\n\n`, ": ping\n\n" for the zero Frame, flushing after each. The request context ends with
// the client or with reefd (http.Server.BaseContext), so Shutdown doesn't wait on open streams.
func sse(w http.ResponseWriter) func(Frame) error {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	rc := http.NewResponseController(w)
	return func(f Frame) error {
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
	}
}

// botID is the {bot} path value; one that isn't a number matches no bot.
func botID(r *http.Request) int64 {
	id, _ := strconv.ParseInt(r.PathValue("bot"), 10, 64)
	return id
}

func apiBot(b store.Bot) api.Bot {
	out := api.Bot{
		ID: b.ID, Name: b.Name, Persona: b.Persona, Model: b.Model, Effort: b.Effort, Look: b.Look,
		Colour: b.Colour, Timezone: b.Timezone, Preview: b.Preview, Running: b.Running,
		LastActivity: b.LastActivity.UnixMilli(),
	}
	if !b.PinnedAt.IsZero() {
		ms := b.PinnedAt.UnixMilli()
		out.PinnedAt = &ms
	}
	return out
}

// fail answers err: ErrInvalid is a 400, ErrNoBot a 404, anything else a 500.
func fail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrInvalid):
		writeError(w, http.StatusBadRequest, err)
	case errors.Is(err, ErrNoBot):
		writeError(w, http.StatusNotFound, err)
	default:
		writeError(w, http.StatusInternalServerError, err)
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, api.Error{Error: err.Error()})
}
