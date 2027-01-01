//go:build window

package e2e

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"reefbot/api"
	"reefbot/artifacts"
	"reefbot/internal/fakeapi"
	"reefbot/internal/fakeslack"
)

const (
	_keyA      = "0"
	_keyV      = "9"
	_keyQ      = "12"
	_keyReturn = "36"
	_keyTab    = "48"
	_keyEscape = "53"
)

// TestWindow uses the built Mac app as its owner does: macOS opens it, and every step is a real click
// or key in its window, found by the names VoiceOver reads (testdata/window/driver.swift). The model,
// Slack and claude's config are the fakes of the other tests, and the home folder is the test's own.
// It takes over the screen, mouse and keyboard, so it runs only on a GitHub Mac (make e2e-window),
// one flow at a time. It leaves in REEF_TEST_RESULTS one video of all flows, and each flow's pictures.
func TestWindow(t *testing.T) {
	if os.Getenv("GITHUB_ACTIONS") == "" {
		t.Fatal("TestWindow takes over the mouse and keyboard: it runs only on a GitHub Mac")
	}
	scr := newScreen(t)

	t.Run("mac.1 the first start asks for a name, finds claude and opens the first bot; from then on Reef opens at login until Settings says no", func(t *testing.T) {
		w := newWindow(t, scr, nil)
		w.open(t)
		w.click(t, "AXTextField", "Your name")
		w.types(t, "Sam")
		w.click(t, "AXButton", "Continue")
		w.see(t, "Connect Claude")
		w.click(t, "AXButton", "Continue")
		w.see(t, "Your first bot")
		w.click(t, "AXButton", "Open Reef")
		w.find(t, "AXTextArea", "Message")

		agent := filepath.Join(w.ownerHome, "Library", "LaunchAgents", "Reef Bot.plist")
		if plist := readFile(t, agent); !strings.Contains(plist, _app+"/Contents/MacOS/reef-bot") || !strings.Contains(plist, "--hidden") {
			t.Errorf("the login item is %s", plist)
		}
		w.click(t, "AXButton", "Settings")
		w.until(t, "the updater has read the latest release", func() bool { return w.shows(t, " is ready") || w.shows(t, "Up to date") })
		w.click(t, "AXCheckBox", "Open at login")
		w.until(t, "the login item is gone", func() bool {
			_, err := os.Stat(agent)
			return os.IsNotExist(err)
		})
	})

	t.Run("mac.2 a chat sends on Return, takes a paste and a second line, stops a reply, and opens a link in the browser", func(t *testing.T) {
		w := newWindow(t, scr, func(*testing.T, *reefd) {})
		w.open(t)
		w.fake.Queue(fakeapi.Reply{Text: "Read [the guide](https://example.com/guide) first."})
		w.say(t, "hello from the window")
		w.click(t, "AXLink", "the guide")
		w.until(t, "the browser is asked for the link", func() bool { return w.opened() == "https://example.com/guide\n" })

		w.fake.Queue(fakeapi.Reply{Text: "This goes on and on", Pause: make(chan struct{})})
		paste := exec.CommandContext(t.Context(), "pbcopy")
		paste.Stdin = strings.NewReader("pasted words")
		if err := paste.Run(); err != nil {
			t.Fatal(err)
		}
		w.click(t, "AXTextArea", "Message")
		w.key(t, _keyV, "cmd")
		w.key(t, _keyReturn, "shift")
		w.types(t, "second line")
		w.key(t, _keyReturn)
		answering(t, w.fake, 2)
		w.click(t, "AXButton", "Stop")
		w.see(t, "stopped")
		if got := lastPrompt(t, w.fake); !strings.HasSuffix(got, "pasted words\nsecond line") {
			t.Errorf("the model was sent %q", got)
		}
	})

	t.Run("mac.3 closing the window keeps Reef running, the Dock and the menu bar icon show it again, and Cmd+Q ends it with the chat kept", func(t *testing.T) {
		w := newWindow(t, scr, func(*testing.T, *reefd) {})
		w.open(t)
		w.fake.Queue(fakeapi.Reply{Text: "Kept."})
		w.say(t, "keep this")
		w.see(t, "Kept.")
		daemon := w.daemon(t)

		w.close(t)
		w.until(t, "the window is hidden", func() bool { return len(w.tree(t)) == 0 })
		w.launch(t) // what a click on the Dock icon does to a running app
		w.see(t, "Kept.")
		w.close(t)
		w.until(t, "the window is hidden", func() bool { return len(w.tree(t)) == 0 })
		w.drive(t, "tray", "Open Reef")
		w.see(t, "Kept.")
		if got := w.daemon(t); got != daemon {
			t.Errorf("reefd was %d and is now %d", daemon, got)
		}

		w.key(t, _keyQ, "cmd")
		w.ended(t)
		w.open(t)
		w.see(t, "Kept.")
		w.drive(t, "tray", "Quit Reef")
		w.ended(t)
	})

	t.Run("mac.4 a start at login shows no window until the owner opens it", func(t *testing.T) {
		w := newWindow(t, scr, func(*testing.T, *reefd) {})
		w.open(t, "--hidden")
		time.Sleep(3 * time.Second)
		if n := len(w.tree(t)); n != 0 {
			t.Fatalf("the window is up: %d elements", n)
		}
		w.launch(t)
		w.find(t, "AXTextArea", "Message")
	})

	t.Run("mac.5 a dead reefd comes back with the chat; one that can't start says why, and Try now starts it once it can", func(t *testing.T) {
		w := newWindow(t, scr, func(*testing.T, *reefd) {})
		w.open(t)
		w.fake.Queue(fakeapi.Reply{Text: "Before the crash."})
		w.say(t, "one")
		w.see(t, "Before the crash.")
		if err := syscall.Kill(w.daemon(t), syscall.SIGKILL); err != nil {
			t.Fatal(err)
		}
		w.attach(t)
		w.fake.Queue(fakeapi.Reply{Text: "After the crash."})
		w.say(t, "two")
		w.see(t, "After the crash.")
		w.see(t, "Before the crash.")
		w.key(t, _keyQ, "cmd")
		w.ended(t)

		db := openDB(t, w.home)
		var known int
		if err := db.QueryRow("PRAGMA user_version").Scan(&known); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(fmt.Sprintf("PRAGMA user_version = %d", known+1)); err != nil {
			t.Fatal(err)
		}
		w.launch(t)
		w.see(t, "Reef can’t start")
		w.see(t, "install a newer Reef")
		// Reef also tries by itself, after 4, 8 and then 16 s. As the 16 s start, only a click can bring
		// it back within 12.
		w.until(t, "the next try is far off", func() bool {
			return slices.ContainsFunc(w.tree(t), func(e element) bool {
				left, err := strconv.Atoi(strings.TrimSpace(e.Value))
				return err == nil && left >= 14
			})
		})
		far := time.Now()
		if _, err := db.Exec(fmt.Sprintf("PRAGMA user_version = %d", known)); err != nil {
			t.Fatal(err)
		}
		w.click(t, "AXLink", "Try now")
		w.see(t, "After the crash.")
		if took := time.Since(far); took > 12*time.Second {
			t.Errorf("Reef was back %v after Try now could be clicked: it may have come back by itself", took)
		}
	})

	t.Run("mac.6 a new bot is made and chatted with, and the owner goes back to the first", func(t *testing.T) {
		w := newWindow(t, scr, func(*testing.T, *reefd) {})
		w.open(t)
		w.click(t, "AXButton", "New bot")
		w.click(t, "AXTextField", "Name")
		w.types(t, "Scout")
		w.click(t, "AXButton", "Create")
		w.find(t, "AXLink", "Open Scout's profile")
		w.fake.Queue(fakeapi.Reply{Text: "Scout here."})
		w.say(t, "hello Scout")
		w.see(t, "Scout here.")
		w.click(t, "AXLink", "Jellyfish, idle Reef")
		w.find(t, "AXLink", "Open Reef's profile")
	})

	t.Run("mac.7 Escape closes a menu and not the dialog under it, and closing Settings keeps the name being typed", func(t *testing.T) {
		w := newWindow(t, scr, func(t *testing.T, r *reefd) {
			if res := r.patch(t, r.bot, `{"persona":"You help Sam."}`); res.StatusCode != http.StatusOK {
				t.Fatalf("persona: %d", res.StatusCode)
			}
		})
		w.open(t)
		w.click(t, "AXButton", "New bot")
		w.click(t, "AXTextField", "Name")
		w.types(t, "Scout")
		w.click(t, "AXPopUpButton", "Model: Sonnet")
		w.see(t, "Opus")
		w.key(t, _keyEscape)
		w.until(t, "the menu is closed", func() bool { return !w.shows(t, "Opus") })
		time.Sleep(time.Second)
		if !w.shows(t, "Create") {
			t.Fatal("Escape closed the New bot dialog with its menu")
		}
		w.key(t, _keyEscape)
		w.until(t, "the dialog is closed", func() bool { return !w.shows(t, "Create") })

		w.click(t, "AXButton", "Settings")
		w.click(t, "AXButton", "Edit")
		w.key(t, _keyA, "cmd")
		w.types(t, "Alex")
		w.key(t, _keyEscape)
		w.until(t, "the persona has the new name", func() bool { return w.persona(t, w.bot) == "You help Alex." })
	})

	t.Run("mac.8 Tab goes to a dialog's first control", func(t *testing.T) {
		w := newWindow(t, scr, func(*testing.T, *reefd) {})
		w.open(t)
		w.click(t, "AXButton", "New bot")
		w.see(t, "Create")
		w.key(t, _keyTab)
		w.shot(t, "tab")
		w.until(t, "a control has the focus", func() bool {
			return slices.ContainsFunc(w.tree(t), func(e element) bool { return e.Focused && e.Role == "AXButton" && e.Title == "Close" })
		})
	})

	t.Run("mac.9 Slack signs in from Settings through the browser, and a card's Send posts its message once", func(t *testing.T) {
		w := newWindow(t, scr, func(*testing.T, *reefd) {})
		slack := fakeslack.New(t, fakeslack.Config{})
		w.env = append(w.env, slack.Env()...)
		w.open(t)
		w.click(t, "AXButton", "Settings")
		w.click(t, "AXButton", "Connections")
		w.click(t, "AXButton", "Connect Slack")
		w.click(t, "AXTextField", "Client ID")
		w.types(t, _clientID)
		w.click(t, "AXButton", "Connect")
		w.until(t, "the browser is asked for Slack's page", func() bool { return w.opened() != "" })
		if res := request(t, &http.Client{}, http.MethodGet, strings.TrimSpace(w.opened()), ""); res.StatusCode != http.StatusOK {
			t.Fatalf("Slack sent the browser back to reefd: %d", res.StatusCode)
		}
		w.see(t, "Signed in to Example")
		w.click(t, "AXButton", "Close")

		w.connect(t, `["slack"]`)
		d := &deck{r: w.reefd, home: w.home, fake: w.fake, slack: slack}
		d.script(nil, sendCall(_ship))
		w.say(t, _tell)
		w.see(t, "Card's up.")
		d.goesOut(_shipOut)
		w.click(t, "AXButton", "Send")
		w.see(t, "Sent to Eng team")
		if got := d.posted(); !slices.Equal(got, []string{_shipOut}) {
			t.Errorf("Slack was sent %q, want %s once", got, _shipOut)
		}
	})

	t.Run("mac.10 a routine is made in the side panel, and Run now brings its brief", func(t *testing.T) {
		w := newWindow(t, scr, func(*testing.T, *reefd) {})
		w.open(t)
		w.click(t, "AXButton", "Show side panel")
		w.click(t, "AXButton", "+ New routine")
		w.click(t, "AXTextField", "Name")
		w.types(t, "Morning brief")
		w.click(t, "AXTextArea", "What to do")
		w.types(t, "Tell me what is due today.")
		w.click(t, "AXButton", "Create")
		note := notify("toolu_1", "Sam is waiting on the on-call swap.", "[]")
		w.fake.Queue(fakeapi.Reply{Tool: &note}, fakeapi.Reply{Text: "Done."})
		w.click(t, "AXButton", "Morning brief")
		w.click(t, "AXButton", "Run now")
		w.see(t, "Its message is in the chat.")
		w.key(t, _keyEscape)
		w.see(t, "Sam is waiting on the on-call swap.")
	})

	t.Run("mac.11 a code job commits on its own branch, and its end reaches the chat", func(t *testing.T) {
		repo := newRepo(t)
		w := newWindow(t, scr, func(t *testing.T, r *reefd) {
			if res := r.patch(t, r.bot, `{"coding":"code"}`); res.StatusCode != http.StatusOK {
				t.Fatalf("coding: %d", res.StatusCode)
			}
		})
		w.open(t)
		start := startCall("Fix the retry backoff", repo)
		w.fake.Queue(
			fakeapi.Reply{Match: _bot, Tool: &fakeapi.ToolUse{ID: "toolu_1", Name: start.name, Input: start.input}},
			fakeapi.Reply{Match: _bot, Text: "On it."})
		c := &coder{t: t, r: w.reefd, home: w.home, fake: w.fake, repo: repo}
		c.job("Fix the retry backoff", commits(), finishes(_success))
		c.verifier("Fix the retry backoff", passes())
		c.wakes("Your retry fix is done.")
		w.say(t, "fix the retry backoff")
		w.see(t, "Your retry fix is done.")
		id := c.soleJob(t)
		jobIn(t, w.home, id, "done")
		equal(t, "the job's commit", gitIn(t, repo, "log", "--format=%s", "reef/"+id), "Add a.txt\ninit")
	})

	t.Run("mac.12 an HTML artifact is drawn with its script in the window, and Show in Finder selects its file", func(t *testing.T) {
		var page string
		w := newWindow(t, scr, func(t *testing.T, r *reefd) {
			page = filepath.Join(r.artifactsDir(), "dashboard.html")
			writeFile(t, page, `<!doctype html><title>Offers</title><h1>Offers</h1><p id="drawn"></p><script>drawn.textContent = "drawn by a script"</script>`)
			if _, err := artifacts.New(r.home).Commit(t.Context(), r.bot, page); err != nil {
				t.Fatal(err)
			}
		})
		w.open(t)
		w.click(t, "AXButton", "Show side panel")
		w.click(t, "AXLink", "dashboard.html")
		w.see(t, "drawn by a script")
		w.click(t, "AXButton", "Show in Finder")
		w.until(t, "Finder is asked for the file", func() bool { return w.opened() == "-R "+page+"\n" })
	})
}

// _app is the bundle make app built.
var _app = os.Getenv("REEF_APP")

// window is the app on a home folder of its own. Its reefd is the one the app started last.
type window struct {
	*reefd
	driver    string
	ownerHome string
	env       []string
	pid       int
	shots     string
	steps     int
}

// newWindow makes a home folder; unless seed is nil the app has run there before: its owner is Sam,
// and seed adds what the flow needs.
func newWindow(t *testing.T, scr *screen, seed func(*testing.T, *reefd)) *window {
	t.Helper()
	user, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	fake := fakeapi.New(t)
	w := &window{driver: scr.driver, ownerHome: user, env: fake.Env(),
		reefd: &reefd{home: filepath.Join(user, ".reef"), bin: t.TempDir(), fake: fake},
		shots: filepath.Join(os.Getenv("REEF_TEST_RESULTS"), fmt.Sprintf("%.40s", filepath.Base(t.Name())))}
	if err := os.MkdirAll(w.shots, 0o755); err != nil {
		t.Fatal(err)
	}
	if seed != nil {
		r := start(t, w.home, fake)
		if res := request(t, r.client, http.MethodPut, r.url+"/api/owner", `{"name":"Sam"}`); res.StatusCode != http.StatusNoContent {
			t.Fatalf("PUT /api/owner: %d", res.StatusCode)
		}
		seed(t, r)
		r.quit(t)
	}

	// The app finds claude, as on the owner's Mac, on the PATH the login shell gives, and it and reefd
	// open links with the open they find first.
	claude, err := exec.LookPath("claude")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(claude, filepath.Join(w.bin, "claude")); err != nil {
		t.Fatal(err)
	}
	opener := filepath.Join(w.bin, "open")
	writeFile(t, opener, "#!/bin/sh\necho \"$@\" >> "+filepath.Join(w.bin, "opened")+"\n")
	if err := os.Chmod(opener, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(user, ".zprofile"), `export PATH="`+w.bin+`:`+filepath.Dir(claude)+`:$PATH"`+"\n")
	writeFile(t, filepath.Join(user, ".gitconfig"), "[user]\nname = Sam\nemail = sam@example.com\n")
	// The login keychain is found through the home folder.
	if err := os.MkdirAll(filepath.Join(user, "Library"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(os.Getenv("HOME"), "Library", "Keychains"), filepath.Join(user, "Library", "Keychains")); err != nil {
		t.Fatal(err)
	}
	w.env = append(w.env, "HOME="+user, "CFFIXED_USER_HOME="+user, "TZ="+_zone, "SHELL=/bin/zsh", "PATH="+w.bin+":/usr/bin:/bin:/usr/sbin:/sbin",
		// The app's updater asks the real GitHub for the latest release.
		"NO_PROXY=127.0.0.1,github.com,.githubusercontent.com")

	at := int(time.Since(scr.recording).Seconds())
	t.Cleanup(func() {
		if t.Failed() {
			w.shot(t, "failed")
			for _, n := range w.tree(t) {
				t.Logf("%s %s %q %q %q", n.Path, n.Role, n.Title, n.Description, n.Value)
			}
		}
		if w.pid != 0 && syscall.Kill(w.pid, 0) == nil {
			_ = syscall.Kill(w.pid, syscall.SIGTERM)
			if !w.gone(t) {
				t.Error("the app or its reefd is still running 25 s after SIGTERM")
				_ = syscall.Kill(w.pid, syscall.SIGKILL)
				if pid := w.daemon(t); pid != 0 {
					_ = syscall.Kill(pid, syscall.SIGKILL)
				}
			}
		}
		result := "pass"
		if t.Failed() {
			result = "FAIL"
		}
		_, name, _ := strings.Cut(t.Name(), "/")
		_, _ = fmt.Fprintf(scr.flows, "%d:%02d %s %s\n", at/60, at%60, result, strings.ReplaceAll(name, "_", " "))
	})
	return w
}

// screen is what the flows share: the program that uses it, and the video of it.
type screen struct {
	driver    string
	recording time.Time
	flows     *os.File
}

// newScreen builds the driver and films the screen until the test ends, into window.mov. window.txt
// says when each flow starts in it.
func newScreen(t *testing.T) *screen {
	t.Helper()
	dir := os.Getenv("REEF_TEST_RESULTS")
	driver := filepath.Join(t.TempDir(), "driver")
	if out, err := exec.CommandContext(t.Context(), "swiftc", "-O", "testdata/window/driver.swift", "-o", driver).CombinedOutput(); err != nil {
		t.Fatalf("build the driver: %v\n%s", err, out)
	}
	flows, err := os.Create(filepath.Join(dir, "window.txt"))
	if err != nil {
		t.Fatal(err)
	}
	video := exec.Command(driver, "0", "record", filepath.Join(dir, "window.mov"))
	stop, err := video.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := video.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := video.Start(); err != nil {
		t.Fatal(err)
	}
	if line, err := bufio.NewReader(stdout).ReadString('\n'); err != nil {
		t.Fatalf("record the screen: %q %v", line, err)
	}
	t.Cleanup(func() {
		_ = flows.Close()
		_ = stop.Close()
		_ = video.Wait()
	})
	return &screen{driver: driver, recording: time.Now(), flows: flows}
}

// launch has macOS open the app, as a click on its icon does.
func (w *window) launch(t *testing.T, args ...string) {
	t.Helper()
	cmd := []string{"-a", _app, "--stdout", filepath.Join(w.shots, "app.log"), "--stderr", filepath.Join(w.shots, "app.log")}
	for _, e := range w.env {
		cmd = append(cmd, "--env", e)
	}
	if len(args) > 0 {
		cmd = append(append(cmd, "--args"), args...)
	}
	if out, err := exec.CommandContext(t.Context(), "/usr/bin/open", cmd...).CombinedOutput(); err != nil {
		t.Fatalf("open the app: %v\n%s", err, out)
	}
	w.until(t, "the app runs", func() bool {
		w.pid = pidOf(t, _app+"/Contents/MacOS/reef-bot")
		return w.pid != 0
	})
}

// open launches the app and waits for its reefd.
func (w *window) open(t *testing.T, args ...string) {
	t.Helper()
	w.launch(t, args...)
	w.attach(t)
	if len(args) == 0 {
		// The first click on a window that isn't in front only brings it there.
		w.until(t, "the app is in front", func() bool { return string(w.drive(t, "front")) == "true\n" })
	}
}

var (
	_tokenEnv = regexp.MustCompile(` REEF_TOKEN=([0-9a-f]+)`)
	_listens  = regexp.MustCompile(`(?m)^n127\.0\.0\.1:([0-9]+)$`)
)

// attach points w at the reefd the app runs now, with the token the app gave it.
func (w *window) attach(t *testing.T) {
	t.Helper()
	w.until(t, "the app's reefd listens", func() bool {
		pid := pidOf(t, _app+"/Contents/MacOS/reefd")
		if pid == 0 {
			return false
		}
		env, _ := exec.CommandContext(t.Context(), "ps", "-E", "-ww", "-o", "command=", "-p", strconv.Itoa(pid)).Output()
		ports, _ := exec.CommandContext(t.Context(), "/usr/sbin/lsof", "-nP", "-a", "-p", strconv.Itoa(pid), "-iTCP", "-sTCP:LISTEN", "-Fn").Output()
		token, port := _tokenEnv.FindSubmatch(env), _listens.FindSubmatch(ports)
		if token == nil || port == nil {
			return false
		}
		w.token, w.url = string(token[1]), "http://127.0.0.1:"+string(port[1])
		return true
	})
	jar, _ := cookiejar.New(nil)
	w.client = &http.Client{Jar: jar, Timeout: 10 * time.Second}
	request(t, noRedirect(jar), http.MethodGet, w.url+"/?token="+w.token, "")
	var bots []api.Bot
	decode(t, w.get(t, "/api/bots"), &bots)
	w.bot = bots[0].ID
}

// daemon is the pid of the app's reefd.
func (w *window) daemon(t *testing.T) int { return pidOf(t, _app+"/Contents/MacOS/reefd") }

// pidOf is the process that runs the file at path, 0 when none does.
func pidOf(t *testing.T, path string) int {
	t.Helper()
	// Not under t.Context, which has ended when a flow's cleanup looks for what still runs.
	out, err := exec.Command("ps", "-axww", "-o", "pid=,command=").Output()
	if err != nil {
		t.Errorf("ps: %v", err)
	}
	for line := range strings.Lines(string(out)) {
		pid, command, _ := strings.Cut(strings.TrimSpace(line), " ")
		if command == path || strings.HasPrefix(command, path+" ") {
			n, _ := strconv.Atoi(pid)
			return n
		}
	}
	return 0
}

// ended waits until the app and its reefd have exited.
func (w *window) ended(t *testing.T) {
	t.Helper()
	if !w.gone(t) {
		t.Fatal("the app or its reefd is still running 25 s after it was told to quit")
	}
}

func (w *window) gone(t *testing.T) bool {
	t.Helper()
	for end := time.Now().Add(25 * time.Second); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
		if syscall.Kill(w.pid, 0) != nil && w.daemon(t) == 0 {
			return true
		}
	}
	return false
}

// opened is what the app and reefd asked macOS to open, a line each.
func (w *window) opened() string {
	b, _ := os.ReadFile(filepath.Join(w.bin, "opened"))
	return string(b)
}

// element is one thing in the window, as VoiceOver sees it.
type element struct {
	Path        string  `json:"path"`
	Role        string  `json:"role"`
	Subrole     string  `json:"subrole"`
	Title       string  `json:"title"`
	Description string  `json:"description"`
	Value       string  `json:"value"`
	Enabled     bool    `json:"enabled"`
	Focused     bool    `json:"focused"`
	X           float64 `json:"x"`
	Y           float64 `json:"y"`
	W           float64 `json:"w"`
	H           float64 `json:"h"`
}

func (w *window) drive(t *testing.T, args ...string) []byte {
	t.Helper()
	cmd := exec.Command(w.driver, append([]string{strconv.Itoa(w.pid)}, args...)...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("driver %q: %v %s", args, err, stderr.String())
	}
	return out
}

func (w *window) tree(t *testing.T) []element {
	t.Helper()
	var all []element
	lines := bufio.NewScanner(bytes.NewReader(w.drive(t, "tree")))
	lines.Buffer(nil, 1<<20)
	for lines.Scan() {
		var e element
		if err := json.Unmarshal(lines.Bytes(), &e); err != nil {
			t.Fatal(err)
		}
		all = append(all, e)
	}
	return all
}

func (w *window) until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(30 * time.Second); !ok(); time.Sleep(200 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("not within 30 s: %s", what)
		}
	}
}

// find waits for the first enabled element of the role whose name is, or else starts with, name, and
// for it to be still.
func (w *window) find(t *testing.T, role, name string) element {
	t.Helper()
	var hit element
	w.until(t, role+" "+name, func() bool {
		all := w.tree(t)
		for _, same := range []func(string) bool{
			func(s string) bool { return s == name },
			func(s string) bool { return strings.HasPrefix(s, name) },
		} {
			i := slices.IndexFunc(all, func(e element) bool {
				return e.Role == role && e.Enabled && e.W > 0 && (same(e.Title) || same(e.Description))
			})
			if i >= 0 {
				still := all[i] == hit
				hit = all[i]
				return still
			}
		}
		return false
	})
	return hit
}

func (w *window) click(t *testing.T, role, name string) {
	t.Helper()
	e := w.find(t, role, name)
	w.drive(t, "reveal", e.Path)
	e = w.find(t, role, name)
	w.shot(t, "click "+name)
	w.drive(t, "click", fmt.Sprint(e.X+e.W/2), fmt.Sprint(e.Y+e.H/2))
}

// close clicks the window's red button.
func (w *window) close(t *testing.T) {
	t.Helper()
	for _, e := range w.tree(t) {
		if e.Subrole == "AXCloseButton" {
			w.drive(t, "click", fmt.Sprint(e.X+e.W/2), fmt.Sprint(e.Y+e.H/2))
			return
		}
	}
	t.Fatal("the window has no close button")
}

func (w *window) types(t *testing.T, text string) {
	t.Helper()
	w.drive(t, "type", text)
}

func (w *window) key(t *testing.T, code string, with ...string) {
	t.Helper()
	w.drive(t, append([]string{"key", code}, with...)...)
}

// say writes a message and presses Return.
func (w *window) say(t *testing.T, text string) {
	t.Helper()
	w.click(t, "AXTextArea", "Message")
	w.types(t, text)
	w.until(t, "the message box holds "+text, func() bool {
		return slices.ContainsFunc(w.tree(t), func(e element) bool { return e.Role == "AXTextArea" && e.Value == text })
	})
	w.key(t, _keyReturn)
}

// see waits until the window shows text.
func (w *window) see(t *testing.T, text string) {
	t.Helper()
	w.until(t, "the window shows "+text, func() bool { return w.shows(t, text) })
	w.shot(t, "see "+text)
}

func (w *window) shows(t *testing.T, text string) bool {
	t.Helper()
	return slices.ContainsFunc(w.tree(t), func(e element) bool {
		return strings.Contains(e.Value, text) || strings.Contains(e.Title, text)
	})
}

func (w *window) shot(t *testing.T, name string) {
	t.Helper()
	w.steps++
	file := fmt.Sprintf("%02d-%s.png", w.steps, strings.Map(func(r rune) rune {
		if strings.ContainsRune("/ :", r) {
			return '-'
		}
		return r
	}, name))
	if out, err := exec.Command("/usr/sbin/screencapture", "-x", filepath.Join(w.shots, file)).CombinedOutput(); err != nil {
		t.Logf("picture: %v %s", err, out)
	}
}
