//go:build ui

package e2e

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"reefbot/internal/fakeapi"
)

// _uiTestLimit is over the longest test.setTimeout of the specs, so Playwright's own error comes first.
const _uiTestLimit = 6 * time.Minute

var (
	_specTitle = regexp.MustCompile(`(?m)^test\("([a-z]+\.[0-9]+) `)
	_ansi      = regexp.MustCompile("\x1b\\[[0-9;]*m")
)

// uiRun is one Playwright run and the control server its tests ask for their flows.
type uiRun struct {
	url    string // REEF_CONTROL
	specs  map[string]int
	mu     sync.Mutex
	flows  map[string]*uiFlow // the flows -run picked, by id
	live   map[string]*uiTest // the tests between /start and /finish, by n
	last   int
	exited chan struct{} // closed once Playwright has exited
}

// uiFlow is the Playwright tests that start with one id. Its subtest takes them one at a time.
type uiFlow struct {
	tests int
	asks  chan *uiTest  // a /start sends its test here; the subtest receives
	gone  chan struct{} // closed when the subtest returns, so a later /start gets 409
}

// uiTest is one Playwright test's instance of a flow: its reefd, fakes and script.
type uiTest struct {
	n       string
	title   string        // the Playwright test's title
	env     chan uiEnv    // the subtest answers /start here, once
	done    chan uiResult // /finish hands the verdict to the subtest
	ack     chan struct{} // closed by the subtest once its after-checks ran and its slots are free
	release chan struct{} // a held reply goes on when closed
	once    sync.Once
	fake    *fakeapi.Server
	hook    func(state string)
	// restarted waits for reefd to exit, starts it again and gives its URL.
	restarted func() string
}

type uiEnv struct {
	N     string `json:"n"`
	URL   string `json:"url"`
	Zone  string `json:"zone"`
	Error string `json:"error,omitempty"`
}

type uiResult struct {
	N      string   `json:"n"`
	Status string   `json:"status"` // Playwright's testInfo.status
	Errors []string `json:"errors"`
}

func newUIRun(t *testing.T) *uiRun {
	u := &uiRun{
		specs:  specTests(t, "../../e2e"),
		flows:  map[string]*uiFlow{},
		live:   map[string]*uiTest{},
		exited: make(chan struct{}),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /start", u.start)
	mux.HandleFunc("GET /{n}/release", func(w http.ResponseWriter, req *http.Request) {
		if ut := u.test(w, req); ut != nil {
			ut.once.Do(func() { close(ut.release) })
		}
	})
	mux.HandleFunc("GET /{n}/answering", func(w http.ResponseWriter, req *http.Request) {
		ut := u.test(w, req)
		if ut == nil {
			return
		}
		call, err := strconv.Atoi(req.URL.Query().Get("call"))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		select {
		case <-ut.fake.Answering(call):
		case <-req.Context().Done():
		}
	})
	mux.HandleFunc("GET /{n}/hook", func(w http.ResponseWriter, req *http.Request) {
		if ut := u.test(w, req); ut != nil {
			ut.hook(req.URL.Query().Get("state"))
		}
	})
	mux.HandleFunc("GET /{n}/restarted", func(w http.ResponseWriter, req *http.Request) {
		if ut := u.test(w, req); ut != nil {
			_, _ = io.WriteString(w, ut.restarted())
		}
	})
	mux.HandleFunc("POST /finish", u.finished)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	u.url = srv.URL
	return u
}

// add registers a flow -run picked. It fails when no spec has a test for the id.
func (u *uiRun) add(t *testing.T, id string) (*uiFlow, error) {
	tests := u.specs[id]
	if tests == 0 {
		return nil, fmt.Errorf("no test in e2e/*.spec.ts starts with %s", id)
	}
	f := &uiFlow{tests: tests, asks: make(chan *uiTest), gone: make(chan struct{})}
	t.Cleanup(func() { close(f.gone) })
	u.mu.Lock()
	defer u.mu.Unlock()
	u.flows[id] = f
	return f, nil
}

// next blocks until a Playwright test of the flow asks for its instance.
func (u *uiRun) next(f *uiFlow) (*uiTest, error) {
	select {
	case w := <-f.asks:
		return w, nil
	case <-u.exited:
		return nil, errors.New("playwright exited before this flow's next test asked to start")
	}
}

// play runs Playwright once for the registered flows and waits for it to exit.
func (u *uiRun) play(t *testing.T, workers int) {
	t.Helper()
	defer close(u.exited)
	ids := make([]string, 0, len(u.flows))
	for id := range u.flows {
		ids = append(ids, regexp.QuoteMeta(id))
	}
	if len(ids) == 0 {
		return
	}
	slices.Sort(ids)
	cmd := exec.CommandContext(t.Context(), "bun", "x", "playwright", "test",
		"--workers="+strconv.Itoa(workers), "--grep", " ("+strings.Join(ids, "|")+") ")
	// A hung run is killed; its browsers exit when it does.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.Dir = "../../e2e"
	// Playwright empties its output folder as it starts and walks e2e/ for specs, so the run has
	// its own folder outside e2e/; a bare go test keeps no records.
	pw := t.TempDir()
	if res := os.Getenv("REEF_TEST_RESULTS"); res != "" {
		pw = filepath.Join(res, "playwright")
	}
	cmd.Env = append(os.Environ(), "REEF_CONTROL="+u.url, "REEF_PW_DIR="+pw)
	cmd.Stdout, cmd.Stderr = testWriter{t}, testWriter{t}
	// A failed test fails its subtest before Playwright can exit, so only an unexplained exit
	// is reported here.
	if err := cmd.Run(); err != nil && !t.Failed() {
		t.Errorf("playwright: %v", err)
	}
}

// finish waits for the test's verdict, for at most _uiTestLimit, and for Playwright's exit.
func (u *uiRun) finish(t *testing.T, w *uiTest) uiResult {
	t.Helper()
	limit := time.NewTimer(_uiTestLimit)
	defer limit.Stop()
	var res uiResult
	select {
	case res = <-w.done:
	case <-limit.C:
		res = uiResult{Status: "timedOut", Errors: []string{"no result " + _uiTestLimit.String() + " after start"}}
	case <-u.exited:
		select {
		case res = <-w.done:
		default:
			res = uiResult{Status: "exited", Errors: []string{"playwright exited before the test reported"}}
		}
	}
	for i, e := range res.Errors {
		res.Errors[i] = _ansi.ReplaceAllString(e, "")
	}
	return res
}

func (u *uiRun) start(w http.ResponseWriter, req *http.Request) {
	var body struct {
		ID    string `json:"id"`
		Title string `json:"title"`
	}
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	u.mu.Lock()
	f := u.flows[body.ID]
	u.last++
	n := u.last
	u.mu.Unlock()
	if f == nil {
		http.Error(w, "no flow "+body.ID+" is running", http.StatusNotFound)
		return
	}
	ut := &uiTest{
		n:       strconv.Itoa(n),
		title:   body.Title,
		env:     make(chan uiEnv, 1),
		done:    make(chan uiResult, 1),
		ack:     make(chan struct{}),
		release: make(chan struct{}),
	}
	select {
	case f.asks <- ut:
	case <-f.gone:
		http.Error(w, "the subtest of "+body.ID+" has returned: it failed or expects no more tests", http.StatusConflict)
		return
	case <-req.Context().Done():
		return
	}
	u.mu.Lock()
	u.live[ut.n] = ut
	u.mu.Unlock()
	select {
	case env := <-ut.env:
		if env.Error != "" {
			http.Error(w, env.Error, http.StatusInternalServerError)
			return
		}
		if err := json.NewEncoder(w).Encode(env); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
	case <-req.Context().Done():
	}
}

func (u *uiRun) finished(w http.ResponseWriter, req *http.Request) {
	var res uiResult
	if err := json.NewDecoder(req.Body).Decode(&res); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	u.mu.Lock()
	ut := u.live[res.N]
	delete(u.live, res.N)
	u.mu.Unlock()
	if ut == nil {
		http.Error(w, "no test "+res.N+" is running", http.StatusNotFound)
		return
	}
	ut.done <- res
	select {
	case <-ut.ack:
		w.WriteHeader(http.StatusNoContent)
	case <-req.Context().Done():
	}
}

// test finds the running test a /<n>/… route names, or answers 404.
func (u *uiRun) test(w http.ResponseWriter, req *http.Request) *uiTest {
	u.mu.Lock()
	defer u.mu.Unlock()
	ut := u.live[req.PathValue("n")]
	if ut == nil {
		http.Error(w, "no test "+req.PathValue("n")+" is running", http.StatusNotFound)
	}
	return ut
}

// specTests counts, by id, the Playwright tests in dir/*.spec.ts whose title starts with it.
func specTests(t *testing.T, dir string) map[string]int {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "*.spec.ts"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no *.spec.ts in %s: %v", dir, err)
	}
	tests := map[string]int{}
	for _, file := range files {
		for _, m := range _specTitle.FindAllSubmatch([]byte(readFile(t, file)), -1) {
			tests[string(m[1])]++
		}
	}
	return tests
}
