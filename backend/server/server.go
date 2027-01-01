// Package server is reefd's HTTP and SSE side: it decodes a request, calls the worker or the
// store, and writes the answer. The routes and bodies are package api's.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"reefbot/api"
	"reefbot/artifacts"
	"reefbot/backup"
	"reefbot/connections"
	"reefbot/run"
	"reefbot/store"
)

type server struct {
	wk      *run.Worker
	store   *store.Store
	home    string
	backups *backup.Backups
	stopApp func() // ends reefd, which the app then starts again
	log     *slog.Logger
}

// Handler serves /api (see package api for the routes) for the data under home. Auth is reefd's:
// it wraps this handler.
func Handler(wk *run.Worker, st *store.Store, home string, backups *backup.Backups, stopApp func(),
	log *slog.Logger) http.Handler {
	s := &server{wk: wk, store: st, home: home, backups: backups, stopApp: stopApp, log: log}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/bots", s.listBots)
	mux.HandleFunc("POST /api/bots", s.createBot)
	mux.HandleFunc("PATCH /api/bots/{bot}", s.updateBot)
	mux.HandleFunc("DELETE /api/bots/{bot}", s.deleteBot)
	mux.HandleFunc("GET /api/owner", s.owner)
	mux.HandleFunc("PUT /api/owner", s.setOwner)
	mux.HandleFunc("PUT /api/owner/avatar", s.setOwnerAvatar)
	mux.HandleFunc("PUT /api/owner/sidebar", s.setSidebarWidth)
	mux.HandleFunc("POST /api/first-run", s.firstRun)
	mux.HandleFunc("GET /api/home", s.homeFolder)
	mux.HandleFunc("POST /api/home/show", s.showHome)
	mux.HandleFunc("GET /api/claude", s.claude)
	mux.HandleFunc("POST /api/claude/refresh", s.refreshClaude)
	mux.HandleFunc("GET /api/shared-memory", s.sharedMemory)
	mux.HandleFunc("GET /api/shared-memory/{name}", s.sharedFile)
	mux.HandleFunc("PUT /api/shared-memory/{name}", s.setSharedFile)
	mux.HandleFunc("GET /api/usage", s.usage)
	mux.HandleFunc("GET /api/busy", s.busy)
	mux.HandleFunc("GET /api/backups", s.listBackups)
	mux.HandleFunc("POST /api/backups/{name}/restore", s.restoreBackup)
	mux.HandleFunc("GET /api/connections", s.connections)
	mux.HandleFunc("POST /api/connections/slack/sign-in", s.signInSlack)
	mux.HandleFunc("DELETE /api/connections/slack", s.signOutSlack)
	mux.HandleFunc("GET /oauth/slack", s.slackCallback)
	mux.HandleFunc("POST /api/connections/github/sign-in", s.signInGitHub)
	mux.HandleFunc("DELETE /api/connections/github", s.signOutGitHub)
	mux.HandleFunc("GET /api/coding", s.coding)
	mux.HandleFunc("PUT /api/coding", s.setCoding)
	mux.HandleFunc("GET /api/repos", s.repos)
	mux.HandleFunc("DELETE /api/repos/{repo}", s.deleteRepo)
	mux.HandleFunc("GET /api/bots/{bot}/jobs", s.jobs)
	mux.HandleFunc("GET /api/bots/{bot}/jobs/{job}", s.job)
	mux.HandleFunc("POST /api/bots/{bot}/jobs/{job}/stop", s.stopJob)
	mux.HandleFunc("POST /api/bots/{bot}/jobs/{job}/not-saved/{run}/show", s.showNotSaved)
	mux.HandleFunc("POST /api/bots/{bot}/cards/{card}", s.answerCard)
	mux.HandleFunc("POST /api/bots/{bot}/cards/{card}/undo", s.undoCard)
	mux.HandleFunc("POST /api/bots/{bot}/timers", s.createRoutine)
	mux.HandleFunc("PATCH /api/bots/{bot}/timers/{timer}", s.updateRoutine)
	mux.HandleFunc("DELETE /api/bots/{bot}/timers/{timer}", s.deleteTimer)
	mux.HandleFunc("POST /api/bots/{bot}/timers/{timer}/run", s.runTimer)
	mux.HandleFunc("GET /api/bots/{bot}/memory", s.memoryFile)
	mux.HandleFunc("POST /api/bots/{bot}/skills", s.createSkill)
	mux.HandleFunc("PUT /api/bots/{bot}/skills/{name}", s.updateSkill)
	mux.HandleFunc("DELETE /api/bots/{bot}/skills/{name}", s.deleteSkill)
	mux.HandleFunc("GET /api/bots/{bot}/artifacts", s.artifacts)
	mux.HandleFunc("GET /api/bots/{bot}/artifacts/{name}", s.artifact)
	mux.HandleFunc("GET /api/bots/{bot}/artifacts/{name}/content", s.artifactContent)
	mux.HandleFunc("DELETE /api/bots/{bot}/artifacts/{name}", s.deleteArtifact)
	mux.HandleFunc("POST /api/bots/{bot}/artifacts/{name}/show", s.showArtifact)
	mux.HandleFunc("GET /api/bots/{bot}/artifacts/{name}/view", s.artifactView)
	mux.HandleFunc("POST /api/bots/{bot}/artifacts/{name}/export", s.exportArtifact)
	mux.HandleFunc("POST /api/bots/{bot}/messages", s.send)
	mux.HandleFunc("GET /api/bots/{bot}/messages", s.history)
	mux.HandleFunc("POST /api/bots/{bot}/stop", s.stop)
	mux.HandleFunc("GET /api/bots/{bot}/stream", s.stream)
	mux.HandleFunc("GET /api/bots/stream", s.streamBots)
	return mux
}

func (s *server) listBots(w http.ResponseWriter, r *http.Request) {
	bots, err := s.wk.Bots(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, bots)
}

// createBot decodes api.CreateBot -> 201 with the bot.
func (s *server) createBot(w http.ResponseWriter, r *http.Request) {
	var req api.CreateBot
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("body: %w", err))
		return
	}
	b, err := s.wk.CreateBot(r.Context(), req)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, run.APIBot(b))
}

// updateBot decodes api.UpdateBot -> 200 with the bot.
func (s *server) updateBot(w http.ResponseWriter, r *http.Request) {
	var req api.UpdateBot
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("body: %w", err))
		return
	}
	b, err := s.wk.UpdateBot(r.Context(), botID(r), req)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, run.APIBot(b))
}

func (s *server) deleteBot(w http.ResponseWriter, r *http.Request) {
	if err := s.wk.DeleteBot(r.Context(), botID(r)); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) owner(w http.ResponseWriter, r *http.Request) {
	name, err := s.store.OwnerName(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	avatar, err := s.store.OwnerAvatar(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	width, err := s.store.SidebarWidth(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, api.Owner{Name: name, Avatar: avatar, SidebarWidth: width})
}

// setOwnerAvatar decodes api.OwnerAvatar -> 204; one that is not in api.Avatars is a 400.
func (s *server) setOwnerAvatar(w http.ResponseWriter, r *http.Request) {
	var req api.OwnerAvatar
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("body: %w", err))
		return
	}
	if err := s.wk.SetOwnerAvatar(r.Context(), req.Avatar); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// setSidebarWidth decodes api.SidebarWidth -> 204; one outside its limits is a 400.
func (s *server) setSidebarWidth(w http.ResponseWriter, r *http.Request) {
	var req api.SidebarWidth
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("body: %w", err))
		return
	}
	if err := s.wk.SetSidebarWidth(r.Context(), req.Width); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// setOwner decodes api.OwnerEdit -> 204, From replaced in every persona when set; a blank name is a
// 400.
func (s *server) setOwner(w http.ResponseWriter, r *http.Request) {
	var req api.OwnerEdit
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("body: %w", err))
		return
	}
	if err := s.wk.RenameOwner(r.Context(), req.Name, req.From); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// firstRun decodes api.Owner -> 201 with the bot a fresh home starts with, Reef; a blank name is a
// 400, a home with no bot a 404, a name already set a 409.
func (s *server) firstRun(w http.ResponseWriter, r *http.Request) {
	var req api.Owner
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("body: %w", err))
		return
	}
	b, err := s.wk.FirstRun(r.Context(), req.Name)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, run.APIBot(b))
}

// homeFolder answers with the data folder, under the owner's home written from "~".
func (s *server) homeFolder(w http.ResponseWriter, _ *http.Request) {
	path := s.home
	if user, err := os.UserHomeDir(); err == nil {
		if rest, ok := strings.CutPrefix(path, user+string(filepath.Separator)); ok {
			path = filepath.Join("~", rest)
		}
	}
	writeJSON(w, http.StatusOK, api.Home{Path: path})
}

// showHome opens the data folder in Finder -> 204.
func (s *server) showHome(w http.ResponseWriter, r *http.Request) {
	if out, err := exec.CommandContext(r.Context(), "open", s.home).CombinedOutput(); err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Errorf("open %s: %w: %s", s.home, err, out))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// openBrowser opens url in the owner's browser with macOS `open`; a failure is logged because the
// card shows the link too.
func (s *server) openBrowser(ctx context.Context, url string) {
	if out, err := exec.CommandContext(ctx, "open", url).CombinedOutput(); err != nil {
		s.log.Warn("open browser", "err", err, "out", string(out))
	}
}

// claude answers with Claude Code's state, checked on the first call.
func (s *server) claude(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.wk.Claude(r.Context()))
}

// refreshClaude checks Claude Code again and answers with its state.
func (s *server) refreshClaude(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.wk.RefreshClaude(r.Context()))
}

// sharedMemory answers with me.md, people.md and the nightly tidy.
func (s *server) sharedMemory(w http.ResponseWriter, r *http.Request) {
	m, err := s.wk.SharedMemory(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, m)
}

// sharedFile answers with me.md or people.md; run.ErrNoFile -> 404.
func (s *server) sharedFile(w http.ResponseWriter, r *http.Request) {
	f, err := s.wk.SharedFile(r.PathValue("name"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, f)
}

// setSharedFile decodes api.SharedFile -> 204 with the file written; run.ErrNoFile -> 404,
// run.ErrChanged -> 409.
func (s *server) setSharedFile(w http.ResponseWriter, r *http.Request) {
	var req api.SharedFile
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("body: %w", err))
		return
	}
	if err := s.wk.SetSharedFile(r.PathValue("name"), req.Text, req.Hash); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// usage answers with the last 7 days' cost.
func (s *server) usage(w http.ResponseWriter, r *http.Request) {
	u, err := s.wk.Usage(r.Context(), time.Now())
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, u)
}

// busy answers with the runs and jobs working now.
func (s *server) busy(w http.ResponseWriter, r *http.Request) {
	runs, jobs, err := s.store.Busy(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, api.Busy{Runs: runs, Jobs: jobs})
}

// listBackups answers with the copies there are and why today's failed.
func (s *server) listBackups(w http.ResponseWriter, _ *http.Request) {
	copies, err := s.backups.List()
	if err != nil {
		fail(w, err)
		return
	}
	res := api.Backups{Copies: []api.Backup{}, Failed: s.backups.Failed()}
	for _, c := range copies {
		res.Copies = append(res.Copies,
			api.Backup{Name: c.Name, Made: c.Made.UnixMilli(), BeforeRestore: c.BeforeRestore})
	}
	writeJSON(w, http.StatusOK, res)
}

// restoreBackup stages a copy and stops reefd, whose next start puts it in place. The answer is sent
// first: a stopping server lets a request in progress end.
func (s *server) restoreBackup(w http.ResponseWriter, r *http.Request) {
	err := s.backups.Restore(r.Context(), r.PathValue("name"))
	switch {
	case errors.Is(err, backup.ErrNoCopy):
		writeJSON(w, http.StatusNotFound, api.Error{Error: "That backup is gone."})
	case err != nil:
		s.log.Warn("restore a backup", "err", err)
		writeJSON(w, http.StatusConflict,
			api.Error{Error: backup.Said(err, "Reef couldn't restore that backup. Its log says why.")})
	default:
		w.WriteHeader(http.StatusAccepted)
		s.stopApp()
	}
}

// connections answers with the owner's connections.
func (s *server) connections(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.wk.Connections())
}

// signInSlack decodes api.SlackSignIn, when there is a body, starts Slack's browser sign-in, which
// comes back to this address, and opens its page in the owner's browser -> 200 with the connection,
// signing-in; connections.RefusedError -> 400.
func (s *server) signInSlack(w http.ResponseWriter, r *http.Request) {
	var req api.SlackSignIn
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, fmt.Errorf("body: %w", err))
		return
	}
	conn, err := s.wk.SignInSlack(r.Host, req.ClientID)
	var refused connections.RefusedError
	if errors.As(err, &refused) {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	s.openBrowser(r.Context(), conn.URL)
	writeJSON(w, http.StatusOK, conn)
}

// signOutSlack deletes Slack's token -> 204.
func (s *server) signOutSlack(w http.ResponseWriter, _ *http.Request) {
	if err := s.wk.SignOutSlack(); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// slackCallback is where Slack sends the browser back: a plain page, 200 once Slack is connected,
// else 400. Settings says why; the page shows no error, code or token.
func (s *server) slackCallback(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	if err := s.wk.CompleteSlack(r.Context(), q.Get("state"), q.Get("code"), q.Get("error")); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = fmt.Fprintln(w, "Slack isn't connected. Start again in Reef, under Settings › Connections.")
		return
	}
	_, _ = fmt.Fprintln(w, "Slack is connected. You can close this tab.")
}

// signInGitHub starts GitHub's device sign-in and opens its page in the owner's browser -> 200
// with the connection, signing-in.
func (s *server) signInGitHub(w http.ResponseWriter, r *http.Request) {
	conn, err := s.wk.SignInGitHub(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	s.openBrowser(r.Context(), conn.URL)
	writeJSON(w, http.StatusOK, conn)
}

// signOutGitHub deletes GitHub's token -> 204.
func (s *server) signOutGitHub(w http.ResponseWriter, _ *http.Request) {
	if err := s.wk.SignOutGitHub(); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// coding answers with the models the coding agent runs on.
func (s *server) coding(w http.ResponseWriter, r *http.Request) {
	c, err := s.wk.CodingSettings(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

// setCoding decodes api.CodingSettings -> 200 with the settings; run.ErrInvalid -> 400.
func (s *server) setCoding(w http.ResponseWriter, r *http.Request) {
	var req api.CodingSettings
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("body: %w", err))
		return
	}
	c, err := s.wk.SetCodingSettings(r.Context(), req)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

// repos answers with the repos a job may work in.
func (s *server) repos(w http.ResponseWriter, r *http.Request) {
	repos, err := s.wk.Repos(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, repos)
}

// deleteRepo forgets a repo -> 204; run.ErrNoRepo -> 404. A {repo} that isn't a number matches none.
func (s *server) deleteRepo(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("repo"), 10, 64)
	if err := s.wk.DeleteRepo(r.Context(), id); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// jobs answers api.JobPage for the jobs before the query's before id, the newest without one -> 200;
// run.ErrNoBot -> 404.
func (s *server) jobs(w http.ResponseWriter, r *http.Request) {
	page, err := s.wk.Jobs(r.Context(), botID(r), r.URL.Query().Get("before"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

// job answers with one of the bot's jobs; run.ErrNoJob -> 404.
func (s *server) job(w http.ResponseWriter, r *http.Request) {
	j, err := s.wk.Job(r.Context(), botID(r), r.PathValue("job"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, j)
}

// stopJob stops a queued or running job -> 204, also when it already ended; run.ErrNoJob -> 404.
func (s *server) stopJob(w http.ResponseWriter, r *http.Request) {
	if err := s.wk.StopJob(r.Context(), botID(r), r.PathValue("job")); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// showNotSaved opens in Finder the folder of what a run of the job left that is no artifact -> 204;
// run.ErrNoJob -> 404, also for a run with no such folder.
func (s *server) showNotSaved(w http.ResponseWriter, r *http.Request) {
	n, _ := strconv.Atoi(r.PathValue("run")) // no run is 0, so a word finds no folder
	dir, err := s.wk.NotSavedFolder(r.Context(), botID(r), r.PathValue("job"), n)
	if err != nil {
		fail(w, err)
		return
	}
	if out, err := exec.CommandContext(r.Context(), "open", dir).CombinedOutput(); err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Errorf("open %s: %w: %s", dir, err, out))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// send decodes api.SendRequest; run.ErrInvalid -> 400, run.ErrNoBot -> 404, ok (new or repeat) -> 202.
func (s *server) send(w http.ResponseWriter, r *http.Request) {
	var req api.SendRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("body: %w", err))
		return
	}
	if err := s.wk.Send(r.Context(), botID(r), req); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

// history answers api.History for the messages before the query's before id -> 200; run.ErrInvalid
// -> 400, run.ErrNoBot -> 404.
func (s *server) history(w http.ResponseWriter, r *http.Request) {
	h, err := s.wk.History(r.Context(), botID(r), r.URL.Query().Get("before"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, h)
}

// answerCard decodes api.AnswerCard -> 200 with the card as it ended, which is unchanged when it was
// not pending; run.ErrInvalid -> 400, run.ErrNoBot or run.ErrNoCard -> 404.
func (s *server) answerCard(w http.ResponseWriter, r *http.Request) {
	var req api.AnswerCard
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("body: %w", err))
		return
	}
	id, _ := strconv.ParseInt(r.PathValue("card"), 10, 64)
	card, err := s.wk.AnswerCard(botID(r), id, req)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, card)
}

// undoCard answers api.Undone -> 200, also when nothing could be put back; run.ErrInvalid -> 400 for a
// card with nothing to undo, run.ErrNoBot or run.ErrNoCard -> 404.
func (s *server) undoCard(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("card"), 10, 64)
	out, err := s.wk.UndoCard(r.Context(), botID(r), id)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// createRoutine decodes api.NewRoutine -> 201 with the timer; run.ErrInvalid -> 400, run.ErrNoBot ->
// 404.
func (s *server) createRoutine(w http.ResponseWriter, r *http.Request) {
	var req api.NewRoutine
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("body: %w", err))
		return
	}
	t, err := s.wk.CreateRoutine(r.Context(), botID(r), req)
	var out api.Timer
	if err == nil {
		out, err = s.wk.APITimer(r.Context(), t)
	}
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, out)
}

// updateRoutine decodes api.UpdateRoutine -> 200 with the timer; run.ErrInvalid -> 400, run.ErrNoBot
// or run.ErrNoTimer -> 404.
func (s *server) updateRoutine(w http.ResponseWriter, r *http.Request) {
	var req api.UpdateRoutine
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("body: %w", err))
		return
	}
	t, err := s.wk.UpdateRoutine(r.Context(), botID(r), timerID(r), req)
	var out api.Timer
	if err == nil {
		out, err = s.wk.APITimer(r.Context(), t)
	}
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) deleteTimer(w http.ResponseWriter, r *http.Request) {
	if err := s.wk.DeleteTimer(r.Context(), botID(r), timerID(r)); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) runTimer(w http.ResponseWriter, r *http.Request) {
	if err := s.wk.RunNow(r.Context(), botID(r), timerID(r)); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

// memoryFile answers with the text of the file the query names; run.ErrInvalid -> 400, run.ErrNoBot
// -> 404.
func (s *server) memoryFile(w http.ResponseWriter, r *http.Request) {
	f, err := s.wk.MemoryFile(botID(r), r.URL.Query().Get("file"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, f)
}

// createSkill decodes api.SkillRequest -> 201 with the skill; run.ErrInvalid -> 400, run.ErrNoBot ->
// 404.
func (s *server) createSkill(w http.ResponseWriter, r *http.Request) {
	var req api.SkillRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("body: %w", err))
		return
	}
	sk, err := s.wk.CreateSkill(r.Context(), botID(r), req)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, sk)
}

// updateSkill decodes api.SkillRequest -> 200 with the skill; run.ErrInvalid -> 400, run.ErrNoBot or
// run.ErrNoSkill -> 404.
func (s *server) updateSkill(w http.ResponseWriter, r *http.Request) {
	var req api.SkillRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("body: %w", err))
		return
	}
	sk, err := s.wk.UpdateSkill(r.Context(), botID(r), r.PathValue("name"), req)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sk)
}

func (s *server) deleteSkill(w http.ResponseWriter, r *http.Request) {
	if err := s.wk.DeleteSkill(r.Context(), botID(r), r.PathValue("name")); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// artifacts answers with a page of the bot's artifacts, newest change first, from the query's offset,
// only those whose name has its q; an offset that is not a number of 0 or more -> 400, run.ErrNoBot -> 404.
func (s *server) artifacts(w http.ResponseWriter, r *http.Request) {
	offset := 0
	if q := r.URL.Query().Get("offset"); q != "" {
		n, err := strconv.Atoi(q)
		if err != nil || n < 0 {
			writeError(w, http.StatusBadRequest, errors.New("offset: want a number of 0 or more"))
			return
		}
		offset = n
	}
	page, err := s.wk.Artifacts(botID(r), offset, r.URL.Query().Get("q"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

// deleteArtifact removes the artifact -> 204; run.ErrNoBot or run.ErrNoArtifact -> 404.
func (s *server) deleteArtifact(w http.ResponseWriter, r *http.Request) {
	if err := s.wk.DeleteArtifact(botID(r), r.PathValue("name")); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// artifact answers with one artifact and its changes; run.ErrNoBot or run.ErrNoArtifact -> 404.
func (s *server) artifact(w http.ResponseWriter, r *http.Request) {
	d, err := s.wk.Artifact(botID(r), r.PathValue("name"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

// artifactContent answers with the artifact's bytes, or the query's version of them, as its kind's
// Content-Type. A page or an SVG opened on its own is sandboxed, so it never runs as Reef's origin;
// run.ErrNoBot or run.ErrNoArtifact -> 404.
func (s *server) artifactContent(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	body, err := s.wk.ArtifactContent(botID(r), name, r.URL.Query().Get("version"))
	if err != nil {
		fail(w, err)
		return
	}
	w.Header().Set("Content-Type", artifacts.ContentType(name))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if kind := artifacts.Kind(name); kind == "html" || kind == "svg" {
		w.Header().Set("Content-Security-Policy", "sandbox")
	}
	_, _ = w.Write(body)
}

// showArtifact selects the artifact's file in Finder -> 204; run.ErrNoBot or run.ErrNoArtifact -> 404.
func (s *server) showArtifact(w http.ResponseWriter, r *http.Request) {
	d, err := s.wk.Artifact(botID(r), r.PathValue("name"))
	if err != nil {
		fail(w, err)
		return
	}
	reveal(w, r, d.Path)
}

// reveal selects the file at path in Finder -> 204.
func reveal(w http.ResponseWriter, r *http.Request, path string) {
	if out, err := exec.CommandContext(r.Context(), "open", "-R", path).CombinedOutput(); err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Errorf("open %s: %w: %s", path, err, out))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// artifactView answers api.View for a .view.json artifact, or the query's version of it;
// run.ErrNoBot or run.ErrNoArtifact -> 404, also for another kind.
func (s *server) artifactView(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	body, err := s.wk.ArtifactContent(botID(r), name, r.URL.Query().Get("version"))
	if err == nil && artifacts.Kind(name) != "view" {
		err = run.ErrNoArtifact
	}
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, artifacts.ParseView(body))
}

// exportArtifact keeps the body, a view as the page drew it, as <name>.html in the home's
// exports/<bot>/ and selects it in Finder -> 204; an empty body -> 400, one over 5 MB -> 413;
// run.ErrNoBot or run.ErrNoArtifact -> 404, also for another kind.
func (s *server) exportArtifact(w http.ResponseWriter, r *http.Request) {
	d, err := s.wk.Artifact(botID(r), r.PathValue("name"))
	if err == nil && d.Kind != "view" {
		err = run.ErrNoArtifact
	}
	if err != nil {
		fail(w, err)
		return
	}
	page, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 5<<20))
	var tooBig *http.MaxBytesError
	switch {
	case errors.As(err, &tooBig):
		writeError(w, http.StatusRequestEntityTooLarge, errors.New("the page is over 5 MB"))
		return
	case err != nil:
		writeError(w, http.StatusBadRequest, fmt.Errorf("body: %w", err))
		return
	case len(page) == 0:
		writeError(w, http.StatusBadRequest, errors.New("body: want the drawn page"))
		return
	}
	path := filepath.Join(s.home, "exports", strconv.FormatInt(botID(r), 10),
		d.Name[:len(d.Name)-len(".view.json")]+".html")
	if err := replaceFile(path, page); err != nil {
		fail(w, err)
		return
	}
	reveal(w, r, path)
}

// replaceFile puts body at path, whole or not at all, readable by the owner alone.
func replaceFile(path string, body []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create %s: %w", dir, err)
	}
	f, err := os.CreateTemp(dir, ".export-*")
	if err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	_, err = f.Write(body)
	if err = errors.Join(err, f.Close()); err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		_ = os.Remove(f.Name())
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

// stop decodes api.StopRequest -> 204, also when the run already ended.
func (s *server) stop(w http.ResponseWriter, r *http.Request) {
	var req api.StopRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("body: %w", err))
		return
	}
	if err := s.wk.Stop(r.Context(), botID(r), req.RunID); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// stream writes Watch's frames as SSE.
func (s *server) stream(w http.ResponseWriter, r *http.Request) {
	if err := s.wk.Watch(r.Context(), botID(r), sse(w)); errors.Is(err, run.ErrNoBot) {
		fail(w, err)
	}
}

// streamBots writes WatchBots' frames as SSE.
func (s *server) streamBots(w http.ResponseWriter, r *http.Request) {
	_ = s.wk.WatchBots(r.Context(), sse(w))
}

// sse returns the emit that writes a frame as an event stream: `event: <name>\ndata: <json>\n\n`,
// ": ping\n\n" for the zero Frame, flushing after each. The request context ends with the client or
// with reefd (http.Server.BaseContext), so Shutdown doesn't wait on open streams.
//
// The headers are set with each frame, not before the first: a stream for an unknown bot sends no
// frame and answers a JSON 404.
func sse(w http.ResponseWriter) func(run.Frame) error {
	rc := http.NewResponseController(w)
	return func(f run.Frame) error {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-store")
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

// timerID is the {timer} path value; one that isn't a number matches no timer.
func timerID(r *http.Request) int64 {
	id, _ := strconv.ParseInt(r.PathValue("timer"), 10, 64)
	return id
}

// fail answers err: run.ErrInvalid is a 400, run.ErrNoBot, run.ErrNoCard, run.ErrNoTimer,
// run.ErrNoSkill, run.ErrNoRepo, run.ErrNoJob, run.ErrNoArtifact and run.ErrNoFile a 404, run.ErrOwnerSet,
// run.ErrChanged and run.ErrFollowupOver a 409, anything else a 500.
func fail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, run.ErrInvalid):
		writeError(w, http.StatusBadRequest, err)
	case errors.Is(err, run.ErrNoBot), errors.Is(err, run.ErrNoCard), errors.Is(err, run.ErrNoTimer),
		errors.Is(err, run.ErrNoSkill), errors.Is(err, run.ErrNoRepo), errors.Is(err, run.ErrNoJob),
		errors.Is(err, run.ErrNoArtifact), errors.Is(err, run.ErrNoFile):
		writeError(w, http.StatusNotFound, err)
	case errors.Is(err, run.ErrOwnerSet), errors.Is(err, run.ErrChanged), errors.Is(err, run.ErrFollowupOver):
		writeError(w, http.StatusConflict, err)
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
