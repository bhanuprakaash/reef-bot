// Command reefd is Reef Bot's backend: it opens a home, runs every bot's events and serves the app.
//
//	REEF_TOKEN=<hex> reefd [--home ~/.reef] [--port 0]
//
// It prints {"ready":true,"port":N} once serving, and exits when stdin closes (Tauri quit).
package main

import (
	"context"
	"crypto/subtle"
	"embed"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"reefbot/artifacts"
	"reefbot/backup"
	"reefbot/claude"
	"reefbot/engine"
	"reefbot/jobs"
	"reefbot/memory"
	"reefbot/run"
	"reefbot/server"
	"reefbot/skills"
	"reefbot/store"
)

// _ui is the built web app; the Makefile copies web/dist here before building reefd. A committed
// ui/.gitkeep lets a clean checkout compile.
//
//go:embed all:ui
var _ui embed.FS

const _cookie = "reef_session"

// _env is what reefd passes on to engines and claude. The optional ones point claude somewhere
// else than the real API, or fix how it behaves there; tests set them, the app doesn't.
var (
	_env         = []string{"PATH", "HOME", "USER"}
	_envOptional = []string{
		"ANTHROPIC_BASE_URL", "ANTHROPIC_DEFAULT_SONNET_MODEL", "CLAUDE_CONFIG_DIR", "ANTHROPIC_API_KEY",
		"HTTPS_PROXY", "HTTP_PROXY", "NO_PROXY",
		"CLAUDE_CODE_MAX_RETRIES", "CLAUDE_CODE_OAUTH_TOKEN", "NODE_EXTRA_CA_CERTS",
	}

	_retryWaits = []time.Duration{30 * time.Second, 2 * time.Minute, 10 * time.Minute}
	_timerLimit = 30 * time.Minute
	_jobStuck   = 15 * time.Minute
)

func main() {
	if err := serve(context.Background()); err != nil {
		fmt.Fprintln(os.Stderr, "reefd:", err)
		os.Exit(1)
	}
}

func serve(ctx context.Context) (err error) {
	userHome, _ := os.UserHomeDir()
	home := flag.String("home", filepath.Join(userHome, ".reef"), "the home folder")
	port := flag.Int("port", 0, "the port to serve on (development only; 0 picks a free one)")
	flag.Parse()
	token := os.Getenv("REEF_TOKEN")
	if token == "" {
		return errors.New("REEF_TOKEN is required")
	}

	logs := filepath.Join(*home, "logs")
	if err := os.MkdirAll(logs, 0o700); err != nil {
		return fmt.Errorf("create logs: %w", err)
	}
	logFile, err := openLog(filepath.Join(logs, "reefd.log"))
	if err != nil {
		return fmt.Errorf("open log: %w", err)
	}
	defer func() { _ = logFile.Close() }()
	log := slog.New(slog.NewTextHandler(logFile, nil))
	// The app's error page points the owner at this log, so why reefd stopped goes there too.
	defer func() {
		if err != nil {
			log.Error("exit", "err", err)
		}
	}()

	ctx, cancel := signal.NotifyContext(ctx, syscall.SIGINT, syscall.SIGTERM)
	defer cancel()
	// The one goroutine not joined: a read on os.Stdin can't be cancelled; it ends with the process.
	go func() {
		_, _ = io.Copy(io.Discard, os.Stdin)
		cancel()
	}()

	// Before the database is opened: a restore swaps it.
	if err := backup.Finish(*home, log); err != nil {
		return err
	}
	st, err := store.Open(ctx, *home)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	eng, err := engineConfig(*home, logFile)
	if err != nil {
		return err
	}
	waits, err := retryWaits()
	if err != nil {
		return err
	}
	limit, err := timerLimit()
	if err != nil {
		return err
	}
	stuck, err := jobStuck()
	if err != nil {
		return err
	}
	ck := claude.New(eng.Env)
	art := artifacts.New(*home)
	w, err := run.New(ctx, st, eng, waits, limit, *home, memory.New(*home, log), skills.New(*home, log),
		art, jobs.New(st, eng, *home, art, stuck, ck.Blocked, run.Allowed(st), log), ck, log)
	if err != nil {
		return err
	}
	ui, err := fs.Sub(_ui, "ui")
	if err != nil {
		return err
	}

	ln, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(*port))
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	addr, ok := ln.Addr().(*net.TCPAddr)
	if !ok {
		return fmt.Errorf("listen: %s is not a TCP address", ln.Addr())
	}
	bound := addr.Port
	backups := backup.New(*home, st, log)
	srv := &http.Server{
		// A restore cancels ctx: reefd exits cleanly, and the app starts it again.
		Handler:           guard(token, bound, server.Handler(w, st, *home, backups, cancel, log), app(ui)),
		BaseContext:       func(net.Listener) context.Context { return ctx },
		ReadHeaderTimeout: 10 * time.Second,
	}
	fmt.Printf(`{"ready":true,"port":%d}`+"\n", bound)
	log.Info("ready", "home", *home, "port", bound)

	errs := make(chan error, 2)
	var wg sync.WaitGroup
	wg.Go(func() { backups.Run(ctx) })
	wg.Go(func() {
		if err := srv.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
			errs <- err
			cancel()
		}
	})
	wg.Go(func() {
		// Returns once runs in progress have stopped. A failed store write ends reefd, so the next
		// start recovers the run instead of the bot waiting behind it forever.
		if err := w.Run(ctx); err != nil {
			errs <- err
			cancel()
		}
	})
	<-ctx.Done()
	shutdown, done := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer done()
	_ = srv.Shutdown(shutdown)
	wg.Wait()
	select {
	case err := <-errs:
		return err
	default:
		log.Info("stopped")
		return nil
	}
}

func retryWaits() ([]time.Duration, error) {
	env := os.Getenv("REEF_RETRY_WAITS")
	if env == "" {
		return _retryWaits, nil
	}
	var waits []time.Duration
	for _, s := range strings.Split(env, ",") {
		d, err := time.ParseDuration(strings.TrimSpace(s))
		if err != nil {
			return nil, fmt.Errorf("REEF_RETRY_WAITS: %w", err)
		}
		waits = append(waits, d)
	}
	return waits, nil
}

// timerLimit is how long a timer run may work, from REEF_TIMER_LIMIT when set; a chat or Send run is
// held to the least of it and its own 10 minutes.
func timerLimit() (time.Duration, error) {
	env := os.Getenv("REEF_TIMER_LIMIT")
	if env == "" {
		return _timerLimit, nil
	}
	limit, err := time.ParseDuration(env)
	if err != nil {
		return 0, fmt.Errorf("REEF_TIMER_LIMIT: %w", err)
	}
	return limit, nil
}

func jobStuck() (time.Duration, error) {
	env := os.Getenv("REEF_JOB_STUCK")
	if env == "" {
		return _jobStuck, nil
	}
	stuck, err := time.ParseDuration(env)
	if err != nil {
		return 0, fmt.Errorf("REEF_JOB_STUCK: %w", err)
	}
	return stuck, nil
}

// engineConfig finds the engine next to reefd (REEF_ENGINE overrides it). Each run finds claude
// itself (claude.Find), so with no claude yet reefd still starts: first run says how to install it,
// and runs find it once it is.
func engineConfig(home string, stderr io.Writer) (engine.Config, error) {
	path := os.Getenv("REEF_ENGINE")
	if path == "" {
		self, err := os.Executable()
		if err != nil {
			return engine.Config{}, err
		}
		path = filepath.Join(filepath.Dir(self), "reef-engine")
	}
	dir := filepath.Join(home, "work")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return engine.Config{}, fmt.Errorf("create work dir: %w", err)
	}
	// Off: claude's reminder, after 5 model calls with no text, to update the user. Some chat runs
	// ended on that update, and the owner never got the answer.
	env := []string{"CLAUDE_CODE_SILENT_TURN_REMINDER=0"}
	for _, k := range append(_env, _envOptional...) {
		if v, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+v)
		}
	}
	return engine.Config{Path: path, Dir: dir, Env: env, Stderr: stderr}, nil
}

// app serves the built web app: the file at the path, else index.html, so a reload on a route of the
// app (/bots/3) opens the app.
func app(ui fs.FS) http.Handler {
	files := http.FileServerFS(ui)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := fs.Stat(ui, strings.TrimPrefix(r.URL.Path, "/")); err != nil {
			r.URL.Path = "/"
		}
		files.ServeHTTP(w, r)
	})
}

// guard is the whole of auth, in order:
//
//	Host not 127.0.0.1:port or localhost:port -> 403 (DNS rebinding)
//	a request other than GET or HEAD whose Origin host differs from Host -> 403
//	GET /?token=T: constant-time compare; match -> cookie _cookie=T (HttpOnly, SameSite=Strict,
//	  Path=/), 302 /; mismatch -> 401, no cookie
//	/oauth/slack: no cookie, as Slack's redirect is a cross-site navigation; the sign-in's state is
//	  its check
//	/api/*: cookie must equal token, else 401
//	anything else: ui
func guard(token string, port int, api, ui http.Handler) http.Handler {
	hosts := map[string]bool{
		"127.0.0.1:" + strconv.Itoa(port): true,
		"localhost:" + strconv.Itoa(port): true,
	}
	matches := func(s string) bool { return subtle.ConstantTimeCompare([]byte(s), []byte(token)) == 1 }
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !hosts[r.Host] {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			if o := r.Header.Get("Origin"); o != "" {
				if u, err := url.Parse(o); err != nil || u.Host != r.Host {
					http.Error(w, "forbidden origin", http.StatusForbidden)
					return
				}
			}
		}
		if r.URL.Path == "/" && r.URL.Query().Has("token") {
			if !matches(r.URL.Query().Get("token")) {
				http.Error(w, "wrong token", http.StatusUnauthorized)
				return
			}
			http.SetCookie(w, &http.Cookie{
				Name: _cookie, Value: token, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode,
			})
			http.Redirect(w, r, "/", http.StatusFound)
			return
		}
		if r.URL.Path == "/oauth/slack" {
			api.ServeHTTP(w, r)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			c, err := r.Cookie(_cookie)
			if err != nil || !matches(c.Value) {
				http.Error(w, "sign in through the app", http.StatusUnauthorized)
				return
			}
			api.ServeHTTP(w, r)
			return
		}
		ui.ServeHTTP(w, r)
	})
}
