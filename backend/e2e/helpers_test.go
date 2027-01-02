package e2e

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reefbot/api"
	"reefbot/connections"
	"reefbot/internal/fakeapi"
	"reefbot/internal/fakegithub"
	"reefbot/internal/fakeslack"
	"reefbot/prompt"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func (r *reefd) artifactsDir() string {
	return filepath.Join(r.home, "bots", strconv.FormatInt(r.bot, 10), "artifacts")
}

// artifactsBlock is the <artifacts> block of <known> for a bot of owner with Coding and Web off and
// no artifacts yet, with its leading newline.
func (r *reefd) artifactsBlock(owner string) string {
	return "\n<artifacts>\nThe files you made for " + owner + ", in " + r.artifactsDir() + ". Read, Edit, Write and " +
		"Glob work in that folder only, up to 8 KB a Write or Edit; never use them to look for anything elsewhere. " +
		viewRule(owner) + " Make small text artifacts yourself; you can't start a job, so say so for anything bigger. You can't delete an artifact: " +
		owner + " deletes it from its page in Reef.\n</artifacts>"
}

func useTool(name string, input map[string]string) call {
	b, _ := json.Marshal(input)
	return call{name, string(b)}
}

func readFileCall(path string) call { return useTool("Read", map[string]string{"file_path": path}) }

func writeFileCall(path, content string) call {
	return useTool("Write", map[string]string{"file_path": path, "content": content})
}

func (r *reefd) avatar(t *testing.T) string {
	t.Helper()
	var o api.Owner
	decode(t, r.get(t, "/api/owner"), &o)
	return o.Avatar
}

const _failedLine = "Couldn't read Slack this time, so this doesn't cover it; the next brief will."

const _marksOpen = "\n<bookmarks>\nRead each source from its time; what came before was covered by an " +
	"earlier run:\n"

const _marksClose = "\n</bookmarks>"

const _day = 24 * time.Hour

// _mark is a routine's bookmark inside the 11 days a run reads back.
var _mark = time.Now().Add(-3 * _day).Truncate(time.Minute)

// diary is a shelf whose routine runs a test counts, to run one and wait for it to end.
type diary struct {
	*shelf
	ended  int // runs that ended
	briefs int // briefs the chat shows
	calls  int // tool calls scripted so far
}

func newDiary(t *testing.T, env ...string) *diary {
	return &diary{shelf: newShelf(t, fakeslack.Config{}, env...)}
}

// slack is a model call of a Slack tool (its name without slack_).
func (d *diary) slack(tool, input string) fakeapi.ToolUse {
	d.calls++
	return fakeapi.ToolUse{ID: fmt.Sprintf("toolu_s%d", d.calls), Name: "mcp__slack__slack_" + tool, Input: input}
}

// owner is a model call of notify_owner.
func (d *diary) owner(text, items string) fakeapi.ToolUse {
	d.calls++
	return notify(fmt.Sprintf("toolu_o%d", d.calls), text, items)
}

// script queues a timer run that makes each call, then ends with a reply no one sees.
func (d *diary) script(calls ...fakeapi.ToolUse) {
	for _, c := range calls {
		d.fake.Queue(fakeapi.Reply{Tool: &c})
	}
	d.quiet()
}

// run runs the routine now, waits for the run to end and returns the first message the model got.
func (d *diary) run(t *testing.T, id int64) string {
	t.Helper()
	calls := len(d.fake.Requests())
	d.r.runNow(t, id)
	d.ended++
	timerRunsEnded(t, d.home, d.fake, d.ended)
	return userTexts(t, d.fake.Requests()[calls])[0]
}

// timerRunsEnded waits until n timer runs have ended. It fails once 30 s pass with no run ending
// and no new model call, so runs that keep moving under load are waited for.
func timerRunsEnded(t *testing.T, home string, fake *fakeapi.Server, n int) {
	t.Helper()
	ended, moved := int64(-1), time.Now()
	for ; ; time.Sleep(50 * time.Millisecond) {
		got := number(t, home, "SELECT count(*) FROM runs WHERE kind = 'timer' AND ended_at IS NOT NULL")
		if got == int64(n) {
			return
		}
		if got > int64(n) {
			t.Fatalf("%d timer runs have ended, want %d", got, n)
		}
		if got != ended {
			ended, moved = got, time.Now()
		}
		if calls := fake.RequestTimes(); len(calls) > 0 && calls[len(calls)-1].After(moved) {
			moved = calls[len(calls)-1]
		}
		if time.Since(moved) > 30*time.Second {
			t.Fatalf("%d timer runs have ended, want %d; none ended and no model call came in 30 s", got, n)
		}
	}
}

// brief is the brief the last run left: the chat shows one more than before.
func (d *diary) brief(t *testing.T) api.Message {
	t.Helper()
	d.briefs++
	got := briefs(d.r.watch(t).until(t, "the brief shows", hasBriefs(d.briefs)))
	return got[d.briefs-1]
}

func (d *diary) noBrief(t *testing.T) {
	t.Helper()
	if got := number(t, d.home, "SELECT count(*) FROM outbox WHERE label != ''"); got != int64(d.briefs) {
		t.Errorf("%d briefs, want the %d there were: nothing to tell", got, d.briefs)
	}
}

func number(t *testing.T, home, query string, args ...any) int64 {
	t.Helper()
	var n int64
	if err := openDB(t, home).QueryRow(query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func setMark(t *testing.T, home string, timer int64, at time.Time) {
	t.Helper()
	_, err := openDB(t, home).Exec(`INSERT OR REPLACE INTO bookmarks (timer_id, source, since, updated_at)
		VALUES (?, 'slack', ?, ?)`, timer, at.UnixMilli(), at.UnixMilli())
	if err != nil {
		t.Fatal(err)
	}
}

// markOf is the routine's slack bookmark in unix ms, 0 when it has none.
func markOf(t *testing.T, home string, timer int64) int64 {
	t.Helper()
	return number(t, home, "SELECT COALESCE(max(since), 0) FROM bookmarks WHERE timer_id = ? AND source = 'slack'", timer)
}

// lastStart is when the latest timer run started, in unix ms.
func lastStart(t *testing.T, home string) int64 {
	t.Helper()
	return number(t, home, "SELECT max(started_at) FROM runs WHERE kind = 'timer'")
}

// markLine is the line <bookmarks> gives for a bookmark at ms.
func markLine(ms int64) string {
	at := time.UnixMilli(ms)
	return "- slack: since " + at.UTC().Format("2006-01-02T15:04") + "Z (" +
		botTime(at) + "). " +
		"To search it from then, give slack_search_public after \"" + strconv.FormatInt(at.Unix(), 10) +
		"\", or put after:" + at.UTC().AddDate(0, 0, -1).Format(time.DateOnly) + " in the query; a Unix time " +
		"in the query finds nothing, and search takes keywords, with no OR. " + readLine("a channel", at)
}

// readLine is how <bookmarks> says to read what from a time: slack_read_channel's oldest.
func readLine(what string, at time.Time) string {
	return "To read " + what + " from then, give slack_read_channel oldest \"" +
		strconv.FormatInt(at.Unix(), 10) + ".000000\" and page to the end."
}

// wantMarks wants the first message's <bookmarks> block to hold just this line.
func wantMarks(t *testing.T, text, line string) {
	t.Helper()
	_, rest, ok := strings.Cut(text, _marksOpen)
	got, _, _ := strings.Cut(rest, _marksClose)
	if !ok || got != line {
		t.Errorf("the first message has bookmarks %q, want %q in %q", got, line, text)
	}
}

// as is r talking about another bot: send, stop, watch and get use its id.
func (r *reefd) as(id int64) *reefd {
	other := *r
	other.bot = id
	return &other
}

// create makes a bot with just a name and returns its id.
func (r *reefd) create(t *testing.T, name string) int64 {
	t.Helper()
	body, _ := json.Marshal(api.CreateBot{Name: name})
	res := request(t, r.client, http.MethodPost, r.url+"/api/bots", string(body))
	var b api.Bot
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("create %s: %d", name, res.StatusCode)
	}
	if err := json.NewDecoder(res.Body).Decode(&b); err != nil {
		t.Fatal(err)
	}
	return b.ID
}

func (r *reefd) patch(t *testing.T, id int64, body string) *http.Response {
	t.Helper()
	return request(t, r.client, http.MethodPatch, fmt.Sprintf("%s/api/bots/%d", r.url, id), body)
}

func (r *reefd) bots(t *testing.T) []api.Bot {
	t.Helper()
	var bots []api.Bot
	decode(t, r.get(t, "/api/bots"), &bots)
	return bots
}

// names is the bots' names in list order, comma-separated.
func names(bots []api.Bot) string {
	var ns []string
	for _, b := range bots {
		ns = append(ns, b.Name)
	}
	return strings.Join(ns, ",")
}

// watchBots opens the list stream; the connection closes with the test.
func (r *reefd) watchBots(t *testing.T) *listFeed {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, r.url+"/api/bots/stream", nil)
	res, err := r.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != http.StatusOK {
		t.Fatalf("list stream: %d", res.StatusCode)
	}
	lists := make(chan []api.Bot)
	go func() {
		defer func() { _ = res.Body.Close() }()
		sc := bufio.NewScanner(res.Body)
		for sc.Scan() {
			data, ok := strings.CutPrefix(sc.Text(), "data: ")
			if !ok {
				continue
			}
			var bots []api.Bot
			if err := json.Unmarshal([]byte(data), &bots); err != nil {
				t.Errorf("bots %s: %v", data, err)
				return
			}
			select {
			case lists <- bots:
			case <-ctx.Done():
				return
			}
		}
	}()
	return &listFeed{lists: lists}
}

// listFeed is a client's view of the list stream: the last list.
type listFeed struct {
	lists <-chan []api.Bot
	last  []api.Bot
}

// until reads lists until ok holds for the current one, failing after 30 s with what and the last
// list.
func (f *listFeed) until(t *testing.T, what string, ok func([]api.Bot) bool) []api.Bot {
	t.Helper()
	if f.last != nil && ok(f.last) {
		return f.last
	}
	timeout := time.After(30 * time.Second)
	for {
		select {
		case bots := <-f.lists:
			f.last = bots
			if ok(bots) {
				return bots
			}
		case <-timeout:
			t.Fatalf("waited 30 s for %s; last list %+v", what, f.last)
		}
	}
}

// toolDef is the description and input schema of a tool in a model request.
func toolDef(t *testing.T, req json.RawMessage, name string) (description, schema string) {
	t.Helper()
	var body struct {
		Tools []struct {
			Name        string          `json:"name"`
			Description string          `json:"description"`
			InputSchema json.RawMessage `json:"input_schema"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(req, &body); err != nil {
		t.Fatal(err)
	}
	for _, tl := range body.Tools {
		if tl.Name == name {
			return tl.Description, string(tl.InputSchema)
		}
	}
	t.Fatalf("no tool %s", name)
	return "", ""
}

// notify is a model call that calls notify_owner.
func notify(id, text, items string) fakeapi.ToolUse {
	input, _ := json.Marshal(text)
	return fakeapi.ToolUse{ID: id, Name: "mcp__owner__notify_owner",
		Input: fmt.Sprintf(`{"text":%s,"items":%s}`, input, items)}
}

const _ship = `{"channel":"eng","to":"Eng team","text":"Shipping 4.2 today"}`

const _shipOut = `{"channel_id":"eng","message":"Shipping 4.2 today"}`

const _tell = "Tell eng we ship 4.2"

// deck is a bot with Slack on, owner Sam, whose chat a test watches. A deck is one reefd, so the
// behaviours that share one run in turn, and each card ends before the next to its channel and
// thread is proposed, or the newer would replace it.
type deck struct {
	r     *reefd
	home  string
	fake  *fakeapi.Server
	slack *fakeslack.Server
	feed  *feed
	n     int // messages the owner has sent
}

func newDeck(t *testing.T, env ...string) *deck {
	t.Helper()
	fake := fakeapi.New(t)
	slack := newSlack(t, fake, fakeslack.Config{})
	home := t.TempDir()
	r := start(t, home, fake, env...)
	r.connect(t, `["slack"]`)
	if res := request(t, r.client, http.MethodPut, r.url+"/api/owner", `{"name":"Sam"}`); res.StatusCode != http.StatusNoContent {
		t.Fatalf("set owner: %d", res.StatusCode)
	}
	d := &deck{r: r, home: home, fake: fake, slack: slack, feed: r.watch(t)}
	d.feed.until(t, "the first snapshot", first)
	return d
}

func sendCall(input string) call { return call{"mcp__send__send_message", input} }

// script queues the model's replies to the next message: each call, then "Card's up.", held until
// release is closed when it is not nil.
func (d *deck) script(release chan struct{}, calls ...call) {
	for i, c := range calls {
		d.fake.Queue(fakeapi.Reply{Tool: &fakeapi.ToolUse{
			ID: fmt.Sprintf("toolu_%d_%d", d.n, i), Name: c.name, Input: c.input}})
	}
	d.fake.Queue(fakeapi.Reply{Text: "Card's up.", Pause: release})
}

// ask sends the owner's message, has the model make each call and then say "Card's up.", and waits
// for the run to commit. It returns the chat then.
func (d *deck) ask(t *testing.T, text string, calls ...call) api.Snapshot {
	t.Helper()
	d.n++
	d.script(nil, calls...)
	d.r.send(t, fmt.Sprintf("m%d", d.n), text)
	return d.feed.until(t, "the run commits", committed(2*d.n))
}

// readOutside has the bot read #eng in a message of its own, so that for the rest of the session
// what would apply at once with an Undo waits on a card.
func (d *deck) readOutside(t *testing.T) {
	t.Helper()
	d.ask(t, "what's new in eng?", slackCall("read_channel", `{"channel_id":"eng"}`))
}

// propose is ask for a send.
func (d *deck) propose(t *testing.T, calls ...call) api.Snapshot {
	t.Helper()
	return d.ask(t, _tell, calls...)
}

// heard wants the latest message to have reached the model as the owner's text with exactly these
// updates before it.
func (d *deck) heard(t *testing.T, text string, updates ...string) {
	t.Helper()
	want := text
	if len(updates) > 0 {
		want = strings.Join(updates, "\n") + "\n\n" + text
	}
	if got := lastPrompt(t, d.fake); !strings.HasSuffix(got, want) || strings.Count(got, "[Update") != len(updates) {
		t.Errorf("the message was %q, want it to end %q", got, want)
	}
}

// click answers the card and returns the response's status and the card.
func (d *deck) click(t *testing.T, id int64, body string) (int, api.Card) {
	t.Helper()
	res := request(t, d.r.client, http.MethodPost,
		fmt.Sprintf("%s/api/bots/%d/cards/%d", d.r.url, d.r.bot, id), body)
	var c api.Card
	if res.StatusCode == http.StatusOK {
		decode(t, res, &c)
	}
	return res.StatusCode, c
}

// goesOut scripts the send run of a click: Slack's send with this input, then a closing text.
func (d *deck) goesOut(input string) {
	d.fake.Queue(
		fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: "toolu_send", Name: "mcp__slack__slack_send_message", Input: input}},
		fakeapi.Reply{Text: "Sent."},
	)
}

// posted is the inputs of the sends fake Slack received.
func (d *deck) posted() []string {
	var out []string
	for _, c := range d.slack.Calls() {
		if c.Tool == "slack_send_message" {
			out = append(out, string(c.Input))
		}
	}
	return out
}

// cardIn waits until the chat shows the card in state.
func (d *deck) cardIn(t *testing.T, id int64, state string) {
	t.Helper()
	d.feed.until(t, fmt.Sprintf("card %d is %s", id, state), func(s api.Snapshot) bool {
		return slices.ContainsFunc(s.Cards, func(c api.Card) bool { return c.ID == id && c.State == state })
	})
}

// newest is the last card of the chat.
func newest(t *testing.T, s api.Snapshot) api.Card {
	t.Helper()
	if len(s.Cards) == 0 {
		t.Fatal("the chat has no card")
	}
	return s.Cards[len(s.Cards)-1]
}

// tail is the states of the n newest cards.
func tail(cards []api.Card, n int) []string {
	var out []string
	for _, c := range cards[max(0, len(cards)-n):] {
		out = append(out, c.State)
	}
	return out
}

// lastPrompt is the owner's message of the latest model call, as the model got it.
func lastPrompt(t *testing.T, fake *fakeapi.Server) string {
	t.Helper()
	texts := userTexts(t, fake.Requests()[len(fake.Requests())-1])
	return texts[len(texts)-1]
}

// _reefd is the binary TestMain builds once.
var _reefd string

// reefd is one running reefd. Its stdin stays open until the test ends, as Tauri's pipe does.
type reefd struct {
	home   string
	url    string
	token  string
	ready  string       // the first line it printed
	bin    string       // a dir only this reefd's engine and claude run from, to find its processes
	client *http.Client // carries the session cookie
	bot    int64        // the seeded bot
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	fake   *fakeapi.Server
	exited chan struct{} // closed once reefd has exited; err is then set
	err    error
	killed bool // the test killed it on purpose
}

// start runs reefd on home with the fake's env, or the owner's claude login when fake is nil, and a
// token; reads the ready line; swaps the token for the cookie; finds the seeded bot. The engine and claude are reached through symlinks in a dir
// of this reefd's own, so their command lines name it. Cleanup closes stdin and waits. env is added
// last, so it wins over the rest. Under make eval a reefd with no fake is metered (meterEval).
func start(t *testing.T, home string, fake *fakeapi.Server, env ...string) *reefd {
	t.Helper()
	bin := t.TempDir()
	claude, _ := exec.LookPath("claude")
	for name, target := range map[string]string{"claude": claude, "reef-engine": os.Getenv("REEF_ENGINE")} {
		if err := os.Symlink(target, filepath.Join(bin, name)); err != nil {
			t.Fatal(err)
		}
	}
	opener := t.TempDir()
	writeFile(t, filepath.Join(opener, "open"), "#!/bin/sh\necho \"$@\" >> "+filepath.Join(bin, "opened")+"\n")
	if err := os.Chmod(filepath.Join(opener, "open"), 0o755); err != nil {
		t.Fatal(err)
	}
	var slack *fakeslack.Server
	if v, ok := _slacks.Load(fake); ok {
		slack, _ = v.(*fakeslack.Server)
		env = append(slack.Env(), env...)
	}
	if fake != nil {
		env = append(fake.Env(), env...)
	} else {
		meterEval(t, home)
	}
	for i, e := range env {
		if path, ok := strings.CutPrefix(e, "PATH="); ok {
			env[i] = "PATH=" + beforeSystem(path, opener)
		}
	}
	token := fmt.Sprintf("%x", time.Now().UnixNano())
	cmd := exec.Command(_reefd, "--home", home)
	cmd.Env = append([]string{
		"PATH=" + bin + string(os.PathListSeparator) + beforeSystem(os.Getenv("PATH"), opener),
		"HOME=" + os.Getenv("HOME"),
		"TZ=" + _zone,
		"REEF_TOKEN=" + token,
		"REEF_ENGINE=" + filepath.Join(bin, "reef-engine"),
	}, env...)
	cmd.Stderr = testWriter{t}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	r := &reefd{home: home, token: token, bin: bin, fake: fake, cmd: cmd, stdin: stdin, exited: make(chan struct{})}
	lines := bufio.NewScanner(stdout)
	ok := lines.Scan()
	go func() {
		for lines.Scan() {
			t.Logf("reefd stdout: %s", lines.Text())
		}
		r.err = cmd.Wait()
		close(r.exited)
	}()
	t.Cleanup(func() {
		_ = stdin.Close()
		if err := r.wait(15 * time.Second); err != nil && !r.killed {
			t.Errorf("reefd on quit: %v", err)
		}
	})
	if !ok {
		t.Fatal("reefd printed nothing")
	}
	r.ready = lines.Text()
	var ready struct {
		Port int `json:"port"`
	}
	if err := json.Unmarshal([]byte(r.ready), &ready); err != nil {
		t.Fatalf("ready line %q: %v", r.ready, err)
	}
	r.url = fmt.Sprintf("http://127.0.0.1:%d", ready.Port)

	jar, _ := cookiejar.New(nil)
	r.client = &http.Client{Jar: jar}
	request(t, noRedirect(jar), http.MethodGet, r.url+"/?token="+token, "")
	var bots []api.Bot
	decode(t, r.get(t, "/api/bots"), &bots)
	r.bot = bots[0].ID
	if slack != nil {
		if _, signed := _signedToSlack.LoadOrStore(home, true); !signed {
			r.signInSlack(t)
			// The test reads what it opens itself, not what the sign-in did.
			if err := os.Remove(filepath.Join(bin, "opened")); err != nil {
				t.Fatal(err)
			}
		}
	}
	return r
}

// beforeSystem is path with dir ahead of /usr/bin, so a test whose reefd has its own PATH still
// never opens the owner's real browser.
func beforeSystem(path, dir string) string {
	dirs := filepath.SplitList(path)
	i := slices.Index(dirs, "/usr/bin")
	if i < 0 {
		i = len(dirs)
	}
	return strings.Join(slices.Insert(dirs, i, dir), string(os.PathListSeparator))
}

// _slacks is each fake API's fake Slack, which start points its reefds at and signs each home in to
// once.
var _slacks, _signedToSlack sync.Map

// newSlack starts a fake Slack for the reefds that run on fake, signed in.
func newSlack(t *testing.T, fake *fakeapi.Server, cfg fakeslack.Config) *fakeslack.Server {
	t.Helper()
	slack := fakeslack.New(t, cfg)
	_slacks.Store(fake, slack)
	return slack
}

// _clientID is the Client ID of the owner's Slack app, as they paste it.
const _clientID = "1111111111.2222222222"

// unlinked is c without the link that creates the owner's Slack app, which a signed-out Slack
// carries: it fails one with no such link. slack.21 reads the link.
func unlinked(t *testing.T, c api.Connection) api.Connection {
	t.Helper()
	if !strings.HasPrefix(c.URL, "https://api.slack.com/apps?new_app=1&manifest_json=") {
		t.Errorf("signed-out Slack's link is %q", c.URL)
	}
	c.URL = ""
	return c
}

// signInSlack signs in to the fake Slack through the API, as the owner does: the page it opens
// sends the browser back to reefd. It returns the connection as the sign-in started. On macOS the
// sign-in is a keychain entry named for the home, so the test's end removes it, and the next run's
// TestMain when the test was killed first.
func (r *reefd) signInSlack(t *testing.T) api.Connection {
	t.Helper()
	home := r.home
	if runtime.GOOS == "darwin" {
		fakeslack.RecordKeychain(t, "Reef", "slack:"+home)
	}
	t.Cleanup(func() { _ = connections.DeleteSlack(home) })
	var started api.Connection
	decode(t, request(t, r.client, http.MethodPost, r.url+"/api/connections/slack/sign-in", `{"clientId":"`+_clientID+`"}`), &started)
	if res := request(t, &http.Client{}, http.MethodGet, started.URL, ""); res.StatusCode != http.StatusOK {
		t.Fatalf("Slack sent the browser back to reefd: %d", res.StatusCode)
	}
	return started
}

// ownersConnector registers slack as an MCP server of the owner's own in claude's config dir, with a
// token it accepts.
func ownersConnector(t *testing.T, dir string, slack *fakeslack.Server) {
	t.Helper()
	writeFile(t, filepath.Join(dir, ".claude.json"), fmt.Sprintf(`{"mcpServers":{"plugin:slack:slack":%s}}`,
		ownersServer(slack)))
}

func ownersServer(slack *fakeslack.Server) string {
	return fmt.Sprintf(`{"type":"http","url":%q,"headers":{"Authorization":"Bearer %s"}}`, slack.MCPURL(), slack.Token())
}

func (r *reefd) get(t *testing.T, path string) *http.Response {
	t.Helper()
	return request(t, r.client, http.MethodGet, r.url+path, "")
}

// send posts a chat message and wants 202.
func (r *reefd) send(t *testing.T, id, text string) {
	t.Helper()
	body, _ := json.Marshal(api.SendRequest{ID: id, Text: text})
	res := request(t, r.client, http.MethodPost, fmt.Sprintf("%s/api/bots/%d/messages", r.url, r.bot), string(body))
	if res.StatusCode != http.StatusAccepted {
		t.Fatalf("send %s: %d", id, res.StatusCode)
	}
}

// stop posts Stop for runID and wants 204.
func (r *reefd) stop(t *testing.T, runID int64) {
	t.Helper()
	body, _ := json.Marshal(api.StopRequest{RunID: runID})
	res := request(t, r.client, http.MethodPost, fmt.Sprintf("%s/api/bots/%d/stop", r.url, r.bot), string(body))
	if res.StatusCode != http.StatusNoContent {
		t.Fatalf("stop %d: %d", runID, res.StatusCode)
	}
}

// quit closes stdin, as Tauri's quit does, and waits for reefd to exit cleanly.
func (r *reefd) quit(t *testing.T) {
	t.Helper()
	_ = r.stdin.Close()
	if err := r.wait(15 * time.Second); err != nil {
		t.Fatalf("quit: %v", err)
	}
}

// kill SIGKILLs reefd and waits for it, leaving its home as a crash would. Its engine reads stdin EOF
// and kills its group, claude with it, at once; it fails if they outlive reefd by 1 s, as the old
// graceful abort did (2 s), long enough for a restarted reefd to run the same message beside them.
func (r *reefd) kill(t *testing.T) {
	t.Helper()
	r.killed = true
	_ = r.cmd.Process.Signal(syscall.SIGKILL)
	_ = r.wait(5 * time.Second)
	for end := time.Now().Add(time.Second); len(processes(t, r.bin)) > 0; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("left 1 s after reefd was killed: %q", processes(t, r.bin))
		}
	}
}

// wait waits for reefd to exit; a second call returns at once.
func (r *reefd) wait(d time.Duration) error {
	select {
	case <-r.exited:
		return r.err
	case <-time.After(d):
		_ = r.cmd.Process.Kill()
		return fmt.Errorf("still running after %s", d)
	}
}

// watch opens the bot's stream; the connection closes with the test.
func (r *reefd) watch(t *testing.T) *feed {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("%s/api/bots/%d/stream", r.url, r.bot), nil)
	res, err := r.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != http.StatusOK {
		t.Fatalf("stream: %d", res.StatusCode)
	}
	views := make(chan api.Snapshot)
	go func() {
		defer func() { _ = res.Body.Close() }()
		var view api.Snapshot
		var event string
		sc := bufio.NewScanner(res.Body)
		for sc.Scan() {
			line := sc.Text()
			switch {
			case strings.HasPrefix(line, "event: "):
				event = strings.TrimPrefix(line, "event: ")
				continue
			case !strings.HasPrefix(line, "data: "):
				continue
			}
			data := []byte(strings.TrimPrefix(line, "data: "))
			switch event {
			case api.EventSnapshot:
				view = api.Snapshot{}
				if err := json.Unmarshal(data, &view); err != nil {
					t.Errorf("snapshot %s: %v", data, err)
					return
				}
			default:
				t.Errorf("event %q: %s, want only snapshots", event, data)
				return
			}
			select {
			case views <- view:
			case <-ctx.Done():
				return
			}
		}
	}()
	return &feed{views: views, fake: r.fake}
}

// feed is a client's view of a stream: the last snapshot.
type feed struct {
	views <-chan api.Snapshot
	last  *api.Snapshot
	fake  *fakeapi.Server // its model calls count as progress; nil with the owner's claude login
	wait  time.Duration   // how long until waits with no new view or model call; 30 s when zero
}

// until reads frames until ok holds for the current view. It fails with what and the last view
// once f.wait passes with no new view and no new model call, so a chain of claude runs that keeps
// moving is waited for however long it takes.
func (f *feed) until(t *testing.T, what string, ok func(api.Snapshot) bool) api.Snapshot {
	t.Helper()
	if f.last != nil && ok(*f.last) {
		return *f.last
	}
	wait := cmp.Or(f.wait, 30*time.Second)
	moved := time.Now()
	stall := time.NewTimer(wait)
	defer stall.Stop()
	for {
		select {
		case v := <-f.views:
			f.last = &v
			if ok(v) {
				return v
			}
			moved = time.Now()
			stall.Reset(wait)
		case <-stall.C:
			if f.fake != nil {
				if calls := f.fake.RequestTimes(); len(calls) > 0 && calls[len(calls)-1].After(moved) {
					moved = calls[len(calls)-1]
					stall.Reset(time.Until(moved.Add(wait)))
					continue
				}
			}
			t.Fatalf("waited %s with no new view or model call for %s; last view %+v", wait, what, f.last)
		}
	}
}

func first(api.Snapshot) bool { return true }

func running(s api.Snapshot) bool { return s.Running != nil }

// answering waits until the fake's nth model call has begun its reply: the run is in that call.
func answering(t *testing.T, fake *fakeapi.Server, n int) {
	t.Helper()
	select {
	case <-fake.Answering(n):
	case <-time.After(30 * time.Second):
		t.Fatalf("waited 30 s for model call %d to answer", n)
	}
}

// committed holds once no run is open and the chat has n messages.
func committed(n int) func(api.Snapshot) bool {
	return func(s api.Snapshot) bool { return s.Running == nil && len(s.Messages) == n }
}

// seedJobs writes n ended explore jobs of the bot, "j000001" on, each "Seeded job 001" on and a
// second after the one before, ending an hour ago, with no model call. Call it after start, which
// makes the database.
func seedJobs(t *testing.T, home string, bot int64, n int) {
	t.Helper()
	db := openDB(t, home)
	base := time.Now().Add(-time.Hour).Add(-time.Duration(n) * time.Second).UnixMilli()
	for i := 1; i <= n; i++ {
		at := base + int64(i)*1000
		_, err := db.Exec(`INSERT INTO jobs (id, bot_id, start_key, kind, brief, repo, state, branch, base,
			created_at, updated_at, last_event_at, ended_at) VALUES (?, ?, ?, 'explore', ?, '/tmp/x', 'done',
			'', '', ?, ?, ?, ?)`, fmt.Sprintf("j%06d", i), bot, fmt.Sprintf("seed%d", i),
			fmt.Sprintf(`{"goal":"Seeded job %03d"}`, i), at, at, at, at)
		if err != nil {
			t.Fatal(err)
		}
	}
}

// seedChat writes pairs owner messages, "m1" on ("Question 001"), each with its bot reply ("Answer
// 001"), as committed runs into
// the home's database, one second apart and ending an hour ago, with no model call. It returns the
// message ids, oldest first, owner then reply. Call it after start, which makes the database.
func seedChat(t *testing.T, home string, bot int64, pairs int) []string {
	t.Helper()
	db := openDB(t, home)
	base := time.Now().Add(-time.Hour).Add(-time.Duration(2*pairs) * time.Second).UnixMilli()
	var ids []string
	for i := 1; i <= pairs; i++ {
		at := base + int64(2*i)*1000
		res, err := db.Exec(`INSERT INTO runs (bot_id, started_at, ended_at, reads) VALUES (?, ?, ?, '[]')`, bot, at, at+900)
		if err != nil {
			t.Fatal(err)
		}
		run, _ := res.LastInsertId()
		id := fmt.Sprintf("m%d", i)
		if _, err := db.Exec(`INSERT INTO events (bot_id, source, source_id, payload, run_id, created_at)
			VALUES (?, 'chat', ?, ?, ?, ?)`, bot, id, fmt.Sprintf(`{"text":"Question %03d"}`, i), run, at); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`INSERT INTO outbox (bot_id, run_id, prompt, reply, meta, created_at)
			VALUES (?, ?, ?, ?, '{}', ?)`, bot, run, id, fmt.Sprintf("Answer %03d", i), at+900); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id, fmt.Sprintf("r%d", run))
	}
	return ids
}

// before reads the page of messages before the id for the seeded bot.
func (r *reefd) before(t *testing.T, id string) api.History {
	t.Helper()
	var h api.History
	decode(t, r.get(t, fmt.Sprintf("/api/bots/%d/messages?before=%s", r.bot, id)), &h)
	return h
}

// assertMessages compares messages ignoring At, and bot IDs (made by the server).
func assertMessages(t *testing.T, got, want []api.Message) {
	t.Helper()
	norm := func(ms []api.Message) string {
		var b strings.Builder
		for _, m := range ms {
			if m.From == api.FromBot {
				m.ID = ""
			}
			m.At = 0
			fmt.Fprintf(&b, "%+v\n", m)
		}
		return b.String()
	}
	if norm(got) != norm(want) {
		t.Fatalf("messages:\n%s\nwant:\n%s", norm(got), norm(want))
	}
}

// said is the owner's words in each model call's prompt, which come after its [Now: …] line.
func said(prompts []string) []string {
	out := make([]string, len(prompts))
	for i, p := range prompts {
		out[i] = p
		if _, rest, ok := strings.Cut("\n"+p, "\n[Now: "); ok {
			_, out[i], _ = strings.Cut(rest, "\n")
		}
	}
	return out
}

// processes lists the running processes whose command line contains s.
func processes(t *testing.T, s string) []string {
	t.Helper()
	// ps, not pgrep: Linux's pgrep -l prints the name alone, macOS's the whole command line.
	out, err := exec.Command("ps", "-Ao", "pid=,args=").Output()
	if err != nil {
		t.Fatal(err)
	}
	var ps []string
	for _, l := range strings.Split(string(out), "\n") {
		if l = strings.TrimSpace(l); strings.Contains(l, s) && !strings.Contains(l, "ps -Ao") {
			ps = append(ps, l)
		}
	}
	return ps
}

func noRedirect(jar http.CookieJar) *http.Client {
	return &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func request(t *testing.T, c *http.Client, method, url, body string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	return do(t, c, req)
}

func do(t *testing.T, c *http.Client, req *http.Request) *http.Response {
	t.Helper()
	res, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = res.Body.Close() })
	return res
}

func decode(t *testing.T, res *http.Response, v any) {
	t.Helper()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("%s: %d", res.Request.URL, res.StatusCode)
	}
	if err := json.NewDecoder(res.Body).Decode(v); err != nil {
		t.Fatal(err)
	}
}

type testWriter struct{ t *testing.T }

func (w testWriter) Write(p []byte) (int, error) {
	w.t.Log(strings.TrimSpace(string(p)))
	return len(p), nil
}

const _signedIn = `{"loggedIn":true,"authMethod":"api_key"}`

const _signedOut = `{"loggedIn":false,"authMethod":"none"}`

const _tooOld = "2.1.300"

// fakeClaude is a `claude` that says its version and sign-in as its files hold, and hands every
// other call to the real one, noting it in its ran file. path is a PATH that finds it and not the
// real one.
type fakeClaude struct {
	dir  string
	path string
}

func newFakeClaude(t *testing.T, version, auth string) *fakeClaude {
	t.Helper()
	return newFakeClaudeIn(t, t.TempDir(), version, auth)
}

func newFakeClaudeIn(t *testing.T, dir, version, auth string) *fakeClaude {
	t.Helper()
	claudePath, err := exec.LookPath("claude")
	if err != nil {
		t.Fatal("claude is not on PATH")
	}
	f := &fakeClaude{dir: dir}
	f.path = "PATH=" + f.dir + ":/usr/bin:/bin"
	writeFile(t, filepath.Join(f.dir, "claude"), `#!/bin/sh
here=$(dirname "$0")
case "$1" in
--version) echo version >> "$here/looks"; [ -e "$here/broken" ] && { echo "disk on fire" >&2; exit 1; }; echo "$(cat "$here/version") (Claude Code)"; exit 0 ;;
auth) cat "$here/auth"; grep -q '"loggedIn":true' "$here/auth" ;;
*) echo ran >> "$here/ran"; exec `+claudePath+` "$@" ;;
esac
`)
	if err := os.Chmod(filepath.Join(f.dir, "claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	f.set(t, version, auth)
	return f
}

// ran is whether an engine started this claude.
func (f *fakeClaude) ran() bool {
	_, err := os.Stat(filepath.Join(f.dir, "ran"))
	return err == nil
}

// starts is how many times an engine has started this claude.
func (f *fakeClaude) starts(t *testing.T) int {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(f.dir, "ran"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return strings.Count(string(b), "ran\n")
}

// looks is how many times `claude --version` has run.
func (f *fakeClaude) looks(t *testing.T) int {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(f.dir, "looks"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return strings.Count(string(b), "version\n")
}

// broke makes `claude --version` exit non-zero, until the next set.
func (f *fakeClaude) broke(t *testing.T) {
	t.Helper()
	writeFile(t, filepath.Join(f.dir, "broken"), "")
}

// set is `claude` updated, or signed in or out, while reefd runs.
func (f *fakeClaude) set(t *testing.T, version, auth string) {
	t.Helper()
	if err := os.Remove(filepath.Join(f.dir, "broken")); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(f.dir, "version"), version+"\n")
	writeFile(t, filepath.Join(f.dir, "auth"), auth+"\n")
}

func (r *reefd) claude(t *testing.T, method, path string) api.Claude {
	t.Helper()
	var c api.Claude
	res := request(t, r.client, method, r.url+path, "")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("%s %s: %d", method, path, res.StatusCode)
	}
	decode(t, res, &c)
	return c
}

func scheduleCall(name, at, prompt string) call {
	return call{"mcp__timers__schedule_followup",
		fmt.Sprintf(`{"name":%q,"at":%q,"prompt":%q}`, name, at, prompt)}
}

// inDays is 09:00 in the bot's zone that many days ahead: the time as the model writes it, and as
// the tools say it back.
func inDays(days int) (at time.Time, written, stamp string) {
	now := time.Now().In(zone())
	at = time.Date(now.Year(), now.Month(), now.Day()+days, 9, 0, 0, 0, zone())
	return at, at.Format("2006-01-02 15:04"), botTime(at)
}

// followups are the bot's follow-ups in the chat snapshot, soonest first.
func followups(s api.Snapshot) []api.Timer {
	return slices.DeleteFunc(slices.Clone(s.Timers), func(t api.Timer) bool { return t.Kind != api.TimerFollowup })
}

// startGitHub starts a fake GitHub for the reefd that will run on home, and returns the env that
// points reefd at it. On macOS the sign-in is a keychain entry named for home, so the test's end
// removes it, and the next run's TestMain when the test was killed first.
func startGitHub(t *testing.T, home string, cfg fakegithub.Config) (*fakegithub.Server, []string) {
	t.Helper()
	gh := fakegithub.New(t, cfg)
	if runtime.GOOS == "darwin" {
		fakeslack.RecordKeychain(t, "Reef", "github:"+home)
	}
	t.Cleanup(func() { _ = connections.DeleteGitHub(home) })
	return gh, []string{"REEF_GITHUB_URL=" + gh.URL(), "REEF_GITHUB_MCP_URL=" + gh.MCPURL()}
}

// github is GitHub's connection as the app lists it.
func (r *reefd) github(t *testing.T) api.Connection {
	t.Helper()
	for _, c := range r.connections(t) {
		if c.Name == connections.GitHub {
			return c
		}
	}
	t.Fatal("GET /api/connections lists no GitHub")
	return api.Connection{}
}

// signInGitHub signs in to the fake GitHub through the API, waits until reefd is signed in, and
// returns the connection as the sign-in started.
func (r *reefd) signInGitHub(t *testing.T) api.Connection {
	t.Helper()
	var started api.Connection
	decode(t, request(t, r.client, http.MethodPost, r.url+"/api/connections/github/sign-in", ""), &started)
	for deadline := time.Now().Add(15 * time.Second); r.github(t).Status != api.ConnectionConnected; {
		if time.Now().After(deadline) {
			t.Fatalf("GitHub is still %+v", r.github(t))
		}
		time.Sleep(100 * time.Millisecond)
	}
	return started
}

// recordEngineInput makes each engine the reefd runs copy what reefd sends it to the returned file.
func (r *reefd) recordEngineInput(t *testing.T) string {
	t.Helper()
	engine := filepath.Join(r.bin, "reef-engine")
	binary, err := os.Readlink(engine)
	if err != nil {
		t.Fatal(err)
	}
	record := filepath.Join(r.bin, "engine-input")
	writeFile(t, record, "")
	if err := os.Remove(engine); err != nil {
		t.Fatal(err)
	}
	writeFile(t, engine, "#!/bin/bash\nexec "+binary+" \"$@\" < <(tee -a "+record+")\n")
	if err := os.Chmod(engine, 0o755); err != nil {
		t.Fatal(err)
	}
	return record
}

// signedInToGitHub checks what a finished sign-in left for home: the first token the fake issued,
// for its owner, asked for with Reef's scope.
func signedInToGitHub(t *testing.T, home string, gh *fakegithub.Server) {
	t.Helper()
	rec, err := connections.ReadGitHub(home)
	if err != nil {
		t.Fatal(err)
	}
	if rec.AccessToken != "gho_1" || rec.RefreshToken != "ghr_1" || rec.Login != fakegithub.Login {
		t.Errorf("the record for %s is %+v, want gho_1, ghr_1 and %s", home, rec, fakegithub.Login)
	}
	if rec.ExpiresAt.IsZero() {
		t.Errorf("the record %+v has no expiry", rec)
	}
	if runtime.GOOS == "darwin" {
		out, err := exec.Command("security", "find-generic-password", "-s", "Reef", "-a", "github:"+home, "-w").Output()
		if err != nil {
			t.Fatalf("no keychain entry Reef, github:%s: %v", home, err)
		}
		held, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(strings.TrimSpace(string(out)), "go-keyring-base64:"))
		if err != nil || !strings.Contains(string(held), `"access_token":"gho_1"`) {
			t.Errorf("the keychain entry does not hold the token gho_1 (%v)", err)
		}
	}
	i := slices.IndexFunc(gh.Requests(), func(r fakegithub.Request) bool { return r.Path == "/login/device/code" })
	if i < 0 {
		t.Fatal("GitHub was never asked for a device code")
	}
	if got := gh.Requests()[i].Form; got.Get("scope") != "repo read:org" || got.Get("client_id") != "Ov23li5N8B8tlXHi1Rza" {
		t.Errorf("the device code was asked for with %v", got)
	}
}

// _bot is in every model call of the bot's own sessions and in none of a job's: it keeps the
// replies a test queues for the bot from being taken by a job that is calling the model at once.
const _bot = "You are a personal bot for Sam"

const _answers = "## Status\nsuccess\n## Answer\nnotes.txt holds one TODO.\n## Notes\nNone."

const _success = "## Status\nsuccess\n## What I did\nAdded a.txt.\n## Verification\nNone.\n## Notes\nNone."

const _findings = "## Status\nsuccess\n## Answer\nFares start at 4,100 rupees.\n## Sources\n- https://example.com/fares\n" +
	"## Not confirmed\nTuesday's fare.\n## Notes\nNone."

const _blocked = "## Status\nblocked\n## What I did\nStopped early.\n## Verification\nNone.\n## Notes\nWhich branch should I use?"

const _reportRule = "Commit your work on the current branch; never push (Reef pushes your branch after the " +
	"verifier passes it). End your final message with a report under exactly these headings: ## Status " +
	"(one of: success, partial, blocked), ## What I did, ## Verification, ## Notes. If you need the " +
	"owner's answer to go on, set Status to blocked and put the question under Notes."

// coder is a bot of the owner Sam whose Coding is code, a git repo with one commit on main, and the
// fake API that scripts the bot and its jobs.
type coder struct {
	t    *testing.T
	r    *reefd
	home string
	fake *fakeapi.Server
	feed *feed
	repo string
	n    int // messages the owner has sent
}

func newCoder(t *testing.T, env ...string) *coder { return newCoderOn(t, api.CodingCode, env...) }

// newCoderOn is newCoder for a bot whose Coding is mode.
func newCoderOn(t *testing.T, mode string, env ...string) *coder {
	t.Helper()
	return newCoderWith(t, mode, nil, env...)
}

// newCoderWith is newCoderOn with Slack on, a fake one set up as cfg says, when cfg is not nil.
func newCoderWith(t *testing.T, mode string, cfg *fakeslack.Config, env ...string) *coder {
	t.Helper()
	fake := fakeapi.New(t)
	if cfg != nil {
		newSlack(t, fake, *cfg)
	}
	home := t.TempDir()
	r := start(t, home, fake, env...)
	if cfg != nil {
		r.connect(t, `["slack"]`)
	}
	if res := request(t, r.client, http.MethodPut, r.url+"/api/owner", `{"name":"Sam"}`); res.StatusCode != http.StatusNoContent {
		t.Fatalf("set owner: %d", res.StatusCode)
	}
	c := &coder{t: t, r: r, home: home, fake: fake, feed: r.watch(t), repo: newRepo(t)}
	c.feed.wait = 90 * time.Second // a job's command sends no view, and on a busy Mac takes up to a minute
	c.coding(mode)
	c.feed.until(t, "the first snapshot", first)
	return c
}

// coding sets the bot's Coding.
func (c *coder) coding(mode string) {
	c.t.Helper()
	if res := c.r.patch(c.t, c.r.bot, `{"coding":"`+mode+`"}`); res.StatusCode != http.StatusOK {
		c.t.Fatalf("coding %s: %d", mode, res.StatusCode)
	}
}

// newRepo makes a git repo with one commit on main.
func newRepo(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return newRepoAt(t, dir)
}

// newRepoAt is newRepo in the folder dir, which exists.
func newRepoAt(t *testing.T, dir string) string {
	t.Helper()
	for _, args := range [][]string{
		{"init", "-q", "-b", "main"}, {"config", "user.name", "Pat"}, {"config", "user.email", "pat@example.com"},
		{"config", "commit.gpgsign", "false"},
	} {
		gitIn(t, dir, args...)
	}
	writeFile(t, filepath.Join(dir, "r.txt"), "r\n")
	gitIn(t, dir, "add", "r.txt")
	gitIn(t, dir, "commit", "-qm", "init")
	return dir
}

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// say sends the owner's message and queues the bot's replies to it: each call, then "Done.".
func (c *coder) say(text string, calls ...call) { c.sayUntil(nil, text, calls...) }

// sayUntil is say with the bot's last reply held until release is closed.
func (c *coder) sayUntil(release <-chan struct{}, text string, calls ...call) {
	c.n++
	for i, k := range calls {
		c.fake.Queue(fakeapi.Reply{Match: _bot, Tool: &fakeapi.ToolUse{
			ID: fmt.Sprintf("toolu_%d_%d", c.n, i), Name: k.name, Input: k.input}})
	}
	c.fake.Queue(fakeapi.Reply{Match: _bot, Text: "Done.", Pause: release})
	c.r.send(c.t, fmt.Sprintf("m%d", c.n), text)
}

// wakes queues the bot's reply to a run its jobs' ends start.
func (c *coder) wakes(text string) {
	c.fake.Queue(fakeapi.Reply{Match: _bot, Text: text})
}

// job queues the model's replies to the job whose goal holds marker.
func (c *coder) job(marker string, replies ...fakeapi.Reply) {
	for _, r := range replies {
		r.Match = "Goal: " + marker
		c.fake.Queue(r)
	}
}

// verifier queues the model's replies to the verifier of the job whose goal holds marker.
func (c *coder) verifier(marker string, replies ...fakeapi.Reply) {
	for _, r := range replies {
		r.Match = "You verify another agent's work on this goal: " + marker
		c.fake.Queue(r)
	}
}

// requests are the model calls whose body holds s.
func (c *coder) requests(s string) []json.RawMessage {
	var out []json.RawMessage
	for _, req := range c.fake.Requests() {
		if bytes.Contains(req, []byte(s)) {
			out = append(out, req)
		}
	}
	return out
}

// results is the tool results the bot's last model call that held any was given.
func (c *coder) results(t *testing.T) []string {
	t.Helper()
	reqs := c.requests(_bot)
	for i := len(reqs) - 1; i >= 0; i-- {
		if got := toolResults(t, reqs[i]); len(got) > 0 {
			return got
		}
	}
	t.Fatal("no model call of the bot held a tool result")
	return nil
}

// heard is what the bot's latest model call was told last, without the time.
func (c *coder) heard(t *testing.T) string {
	t.Helper()
	reqs := c.requests(_bot)
	texts := userTexts(t, reqs[len(reqs)-1])
	return _nowLine.ReplaceAllString(texts[len(texts)-1], "")
}

// jobCalled waits until the job whose goal holds marker has made n model calls and returns them.
func (c *coder) jobCalled(t *testing.T, marker string, n int) []json.RawMessage {
	t.Helper()
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if reqs := c.requests("Goal: " + marker); len(reqs) >= n {
			return reqs
		}
	}
	t.Fatalf("the job %s made fewer than %d model calls", marker, n)
	return nil
}

// ended waits until the chat has n messages and no run: a job's end has woken the bot and it has
// answered.
func (c *coder) ended(t *testing.T, n int) api.Snapshot {
	t.Helper()
	return c.feed.until(t, "the run commits", committed(n))
}

// commits is a job model call that writes a.txt and commits it.
func commits() fakeapi.Reply {
	return bash("toolu_commit", "echo hi > a.txt && git add a.txt && git commit -qm 'Add a.txt'")
}

// bash is a job model call of the Bash tool.
func bash(id, command string) fakeapi.Reply {
	in, _ := json.Marshal(map[string]string{"command": command})
	return fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: id, Name: "Bash", Input: string(in)}}
}

func finishes(report string) fakeapi.Reply { return fakeapi.Reply{Text: report} }

// passes is a verifier's final reply, passing the job; it lists no test, as the test repos have none.
func passes() fakeapi.Reply {
	return finishes("## Checks\nnone\n## Verdict\npass\nIt does what was asked.")
}

// holds is a final report held until release is closed.
func holds(release <-chan struct{}) fakeapi.Reply {
	return fakeapi.Reply{Text: _success, Pause: release}
}

func toolInput(in map[string]any) string {
	b, _ := json.Marshal(in)
	return string(b)
}

// startCall is the bot's start of a code job in repo.
func startCall(goal, repo string) call {
	return call{"mcp__jobs__start", toolInput(map[string]any{"goal": goal, "repo": repo, "kind": "code"})}
}

// exploreCall is the bot's start of an explore job in repo.
func exploreCall(goal, repo string) call {
	return call{"mcp__jobs__start", toolInput(map[string]any{"goal": goal, "repo": repo, "kind": "explore"})}
}

func followUpCall(id, text string) call {
	return call{"mcp__jobs__follow_up", toolInput(map[string]any{"id": id, "text": text})}
}

func stopCall(id string) call { return call{"mcp__jobs__stop", toolInput(map[string]any{"id": id})} }

// jobIDs is the ids of the jobs there are, oldest first.
func jobIDs(t *testing.T, home string) []string {
	t.Helper()
	rows, err := openDB(t, home).Query("SELECT id FROM jobs ORDER BY created_at, rowid")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	return ids
}

// jobState is the job's state and report now.
func jobState(t *testing.T, home, id string) (state, report string) {
	t.Helper()
	err := openDB(t, home).QueryRow("SELECT state, COALESCE(report, '') FROM jobs WHERE id = ?", id).Scan(&state, &report)
	if err != nil {
		t.Fatal(err)
	}
	return state, report
}

// jobIn waits until the job is in state and returns its report.
func jobIn(t *testing.T, home, id, state string) string {
	t.Helper()
	var got, report string
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if got, report = jobState(t, home, id); got == state {
			return report
		}
	}
	log, _ := os.ReadFile(filepath.Join(home, "jobs", id+".log"))
	t.Fatalf("job %s is %s (%s), want %s; its log:\n%s", id, got, report, state, log)
	return ""
}

// jobLog is the job's log.
func jobLog(t *testing.T, home, id string) string {
	t.Helper()
	return readFile(t, filepath.Join(home, "jobs", id+".log"))
}

// soleJob waits until the bot has started one job and returns its id.
func (c *coder) soleJob(t *testing.T) string {
	t.Helper()
	return c.jobsStarted(t, 1)[0]
}

// jobsStarted waits until the bot has started n jobs and returns their ids, oldest first.
func (c *coder) jobsStarted(t *testing.T, n int) []string {
	t.Helper()
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if ids := jobIDs(t, c.home); len(ids) == n {
			return ids
		}
	}
	t.Fatalf("the bot did not start %d jobs: %v", n, jobIDs(t, c.home))
	return nil
}

// jobEvents is the job events there are, oldest first: each is the job and its wake line.
func jobEvents(t *testing.T, home string) []string {
	t.Helper()
	rows, err := openDB(t, home).Query("SELECT source_id || ' ' || (payload->>'text') FROM events WHERE source = 'job' ORDER BY id")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		out = append(out, s)
	}
	return out
}

// research queues the model's replies to the research job whose question holds marker.
func (c *coder) research(marker string, replies ...fakeapi.Reply) {
	for _, r := range replies {
		r.Match = "Question: " + marker
		c.fake.Queue(r)
	}
}

func researchCall(goal string, more map[string]any) call {
	in := map[string]any{"goal": goal, "kind": "research"}
	for k, v := range more {
		in[k] = v
	}
	return call{"mcp__jobs__start", toolInput(in)}
}

// researched waits until the research job whose question holds marker has made n model calls and
// returns them.
func (c *coder) researched(t *testing.T, marker string, n int) []json.RawMessage {
	t.Helper()
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if reqs := c.requests("Question: " + marker); len(reqs) >= n {
			return reqs
		}
	}
	t.Fatalf("the research job %s made fewer than %d model calls", marker, n)
	return nil
}

// folderOf is the folder a research job works in.
func folderOf(t *testing.T, home, id string) string {
	t.Helper()
	resolved, err := filepath.EvalSymlinks(home)
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(resolved, "jobs", id)
}

func folderGone(t *testing.T, dir string) {
	t.Helper()
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if _, err := os.Stat(dir); os.IsNotExist(err) {
			return
		}
	}
	t.Errorf("%s is still there", dir)
}

func wakeEnded(id, state string) string {
	return fmt.Sprintf("[Job %s ended: %s. Read it with jobs before telling Sam.]", id, state)
}

// worktreeOf is the folder of the job's worktree for reefd's home.
func worktreeOf(home, id string) string { return filepath.Join(home+"-worktrees", id) }

// filesDir is the folder a code or explore job is told to leave files for the owner in.
func filesDir(home, id string) string { return filepath.Join(home+"-worktrees", id+"-artifacts") }

// filesRule is what a code or explore job is told about filesDir, after its report rule.
func filesRule(home, id string) string {
	return " Files for the owner (charts, pages, reports, spreadsheets) go in " + filesDir(home, id) +
		"; each becomes an artifact the owner can open. " + viewRule("the owner") + " Prefer it to .html. An " +
		".html page runs sealed with no network: put everything in the one file. For charts it may load Chart.js " +
		`with <script src="/artifact-libs/chart.umd.js">, which Reef ships.`
}

// viewRule is what a bot and a job are told about a page Reef draws, for who it is for.
func viewRule(owner string) string {
	return "When " + owner + " would rather look than read (a dashboard, a chart, a comparison, a plan with " +
		"dates, how something works), write <name>.view.json yourself from what you know or can look up: Reef " +
		`draws it as a page. It is {"title","sub"?,"blocks":[…]}, each block {"type", "title"?} and: text ` +
		"{text: Markdown}; stats {items:[{label,value,note?,tone?}]}; chart {kind: line, bar, stacked or donut, " +
		"labels, series:[{name,values}], unit?}; table {columns, rows of text, numbers or {tag,tone?}}; timeline " +
		"{items:[{when,title,text?,state?: done, now or next}]}; callout {title,text?,tone?}; steps " +
		"{items:[{title,text}]}; flow {nodes:[{id,label,note?,tone?}],edges:[[from,to,label?]]}; row {blocks}, " +
		"side by side; page {file: an .html artifact, height?}. tone is good, warn, bad or info. Put the answer " +
		"first, and only numbers you have."
}

// held is a reply that never finishes: the job is waiting on the model until it is stopped.
func held() fakeapi.Reply { return fakeapi.Reply{Text: _success, Pause: make(chan struct{})} }

// crowd starts four jobs in four repos, whose goals begin mark and a digit from 1: the first three
// run, held on the model, and the 4th is queued. It returns when all three have called the model.
func crowd(t *testing.T, mark string) (*coder, []string) {
	t.Helper()
	c := newCoder(t)
	repos := []string{c.repo, newRepo(t), newRepo(t), newRepo(t)}
	var calls []call
	for i, repo := range repos {
		marker := fmt.Sprintf("%s%d", mark, i+1)
		if i < 3 {
			c.job(marker, held())
		}
		calls = append(calls, startCall(marker+" work", repo))
	}
	c.say("four jobs", calls...)
	c.ended(t, 2)
	ids := c.jobsStarted(t, 4)
	for i := range 3 {
		c.jobCalled(t, fmt.Sprintf("%s%d", mark, i+1), 1)
	}
	return c, ids
}

// blockedJob starts a job whose goal begins marker and which reports it is blocked; the bot has
// answered the wake. The job is then needs_input and its model call is the first of its session.
func blockedJob(t *testing.T, marker string) (*coder, string) {
	t.Helper()
	c := newCoder(t)
	c.job(marker, finishes(_blocked))
	c.say("start", startCall(marker+" x", c.repo))
	c.wakes("It needs an answer.")
	c.ended(t, 3)
	id := c.soleJob(t)
	jobIn(t, c.home, id, "needs_input")
	return c, id
}

// seedRepo saves a repo the way a start with its path would.
func seedRepo(t *testing.T, home, name, path string) {
	t.Helper()
	if _, err := openDB(t, home).Exec("INSERT INTO repos (name, path, created_at) VALUES (?, ?, ?)", name, path, time.Now().UnixMilli()); err != nil {
		t.Fatal(err)
	}
}

// jobTools is the job tools among a request's tools, sorted.
func jobTools(t *testing.T, req json.RawMessage) []string {
	t.Helper()
	got := slices.DeleteFunc(toolNames(t, req), func(n string) bool { return !strings.HasPrefix(n, "mcp__jobs__") })
	slices.Sort(got)
	return got
}

var _allJobTools = []string{"mcp__jobs__follow_up", "mcp__jobs__jobs", "mcp__jobs__start", "mcp__jobs__stop"}

func repoList(t *testing.T, r *reefd) []api.Repo {
	t.Helper()
	var repos []api.Repo
	decode(t, r.get(t, "/api/repos"), &repos)
	return repos
}

type call struct{ name, input string }

// talk is one bot's chat in a test. Each say sends a message, has the scripted model make the calls
// one after another and then answer, and returns the calls' results in order.
type talk struct {
	r    *reefd
	fake *fakeapi.Server
	feed *feed
	n    int // exchanges so far, those the bot had when the test began to talk included
	base int // messages besides those exchanges: a greeting
}

func newTalk(t *testing.T, r *reefd, fake *fakeapi.Server) *talk {
	t.Helper()
	f := r.watch(t)
	ms := f.until(t, "the first snapshot", first).Messages
	n := len(ms) / 2
	return &talk{r: r, fake: fake, feed: f, n: n, base: len(ms) - 2*n}
}

func (c *talk) say(t *testing.T, calls ...call) []string {
	t.Helper()
	c.n++
	for i, tc := range calls {
		id := fmt.Sprintf("toolu_%d_%d", c.n, i)
		c.fake.Queue(fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: id, Name: tc.name, Input: tc.input}})
	}
	c.fake.Queue(fakeapi.Reply{Text: "Done."})
	c.r.send(t, fmt.Sprintf("m%d", c.n), "go")
	c.feed.until(t, "the run commits", committed(c.base+2*c.n))
	reqs := c.fake.Requests()
	return toolResults(t, reqs[len(reqs)-1])
}

// toolResults is the text of each tool_result in a model request's latest turn, in order: a resumed
// session's request carries the earlier turns too.
func toolResults(t *testing.T, req json.RawMessage) []string {
	t.Helper()
	var body struct {
		Messages []struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(req, &body); err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, m := range body.Messages {
		var blocks []struct {
			Type    string          `json:"type"`
			Content json.RawMessage `json:"content"`
		}
		if json.Unmarshal(m.Content, &blocks) != nil {
			continue
		}
		for _, b := range blocks {
			if b.Type == "text" && m.Role == "user" {
				out = nil
			}
			if b.Type != "tool_result" {
				continue
			}
			var s string
			var parts []struct {
				Text string `json:"text"`
			}
			switch {
			case json.Unmarshal(b.Content, &s) == nil:
			case json.Unmarshal(b.Content, &parts) == nil:
				var sb strings.Builder
				for _, p := range parts {
					sb.WriteString(p.Text)
				}
				s = sb.String()
			}
			out = append(out, s)
		}
	}
	return out
}

func remember(file, line string) call {
	return call{"mcp__memory__remember", fmt.Sprintf(`{"file":%q,"line":%q}`, file, line)}
}

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func equal(t *testing.T, what, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("%s:\n%q\nwant:\n%q", what, got, want)
	}
}

func quote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func editMe(old, with string) call {
	return call{"mcp__memory__edit_memory", `{"file":"me.md","old":` + quote(old) + `,"new":` + quote(with) + `}`}
}

// results is the tool results of the model's latest turn.
func (d *deck) results(t *testing.T) []string {
	t.Helper()
	reqs := d.fake.Requests()
	return toolResults(t, reqs[len(reqs)-1])
}

type block struct {
	Text         string `json:"text"`
	CacheControl struct {
		Type string `json:"type"`
	} `json:"cache_control"`
}

var _retryEnv = []string{"CLAUDE_CODE_MAX_RETRIES=0", "REEF_RETRY_WAITS=300ms,600ms,900ms"}

const _routineHeld = `{"status":"pending_approval","action":"routine","visible_to_owner":true}`

// _listTimers is the call that has a run read its routines, which it does before it rewrites one.
var _listTimers = call{"mcp__timers__list_timers", `{}`}

// setRoutine is a call of set_routine; more is further JSON fields, each with its leading comma.
func setRoutine(name, schedule, prompt, more string) call {
	return call{"mcp__routines__set_routine",
		fmt.Sprintf(`{"name":%q,"schedule":%q,"prompt":%q%s}`, name, schedule, prompt, more)}
}

// slot is the first slot after now at hour:minute in the bot's zone, as unix ms.
func slot(weekdaysOnly bool, hour, minute int) *int64 {
	now := time.Now().In(zone())
	for day := 0; ; day++ {
		at := time.Date(now.Year(), now.Month(), now.Day()+day, hour, minute, 0, 0, zone())
		weekend := at.Weekday() == time.Saturday || at.Weekday() == time.Sunday
		if at.After(now) && (!weekdaysOnly || !weekend) {
			ms := at.UnixMilli()
			return &ms
		}
	}
}

// routine is the bot's routine of this name in the chat snapshot, nil when it has none.
func routine(s api.Snapshot, name string) *api.Timer {
	for _, t := range s.Timers {
		if t.Kind == api.TimerRoutine && t.Name == name {
			return &t
		}
	}
	return nil
}

// now is the chat as it stands.
func (d *deck) now(t *testing.T) api.Snapshot {
	t.Helper()
	return d.r.watch(t).until(t, "the chat", first)
}

// wantRoutine wants the chat to list the routine as want says; want's ID is the listed one's.
func (d *deck) wantRoutine(t *testing.T, want api.Timer) {
	t.Helper()
	got := routine(d.now(t), want.Name)
	if got == nil {
		t.Fatalf("no routine %q", want.Name)
	}
	want.Kind, want.ID = api.TimerRoutine, got.ID
	if want.Skills == nil {
		want.Skills = []string{}
	}
	if !reflect.DeepEqual(*got, want) {
		t.Errorf("routine %+v (next %v), want %+v (next %v)", *got, deref(got.Next), want, deref(want.Next))
	}
}

func deref(p *int64) any {
	if p == nil {
		return nil
	}
	return *p
}

// wantCard wants the card to be a pending routine card holding text and this change.
func wantCard(t *testing.T, c api.Card, text string, change api.RoutineChange) {
	t.Helper()
	if change.Skills == nil {
		change.Skills = []string{}
	}
	if change.Old != nil && change.Old.Skills == nil {
		old := *change.Old
		old.Skills = []string{}
		change.Old = &old
	}
	if c.Kind != api.CardRoutine || c.State != api.CardPending || c.Text != text || c.Routine == nil ||
		!reflect.DeepEqual(*c.Routine, change) {
		t.Errorf("card %+v (routine %+v), want a pending routine card for %q holding %+v", c, c.Routine, text, change)
	}
}

// deleteTimer is the owner's Delete routine in Work.
func (d *deck) deleteTimer(t *testing.T, id int64) {
	t.Helper()
	if res := d.r.timerCall(t, http.MethodDelete, fmt.Sprintf("/%d", id), ""); res.StatusCode != http.StatusNoContent {
		t.Fatalf("delete %d: %d", id, res.StatusCode)
	}
}

// set is the owner's click on Set it.
func (d *deck) set(t *testing.T, c api.Card, body string) api.Card {
	t.Helper()
	status, got := d.click(t, c.ID, body)
	if status != http.StatusOK {
		t.Fatalf("click: %d", status)
	}
	return got
}

// _starterKnown is the inside of <known> for a bot whose memory has only its starter files.
const _starterKnown = "<file name=\"me.md\">\n# Me: who the owner is and how they like things\n</file>\n" +
	"Memory files (read with read_memory):\n" +
	"- done.md: Done: closed loops and how they closed\n" +
	"- loops.md: Loops: open promises and people waiting\n" +
	"- people.md: People: who's who and how to reach them"

// The lines in <known> for a source that is off, for a bot with a persona.
const (
	_slackOut  = "\n- Slack: off, signed out; sign in under Settings › Connections, then turn on in this bot's Profile"
	_gitHubOut = "\n- GitHub: off, signed out; sign in under Settings › Connections, then turn on in this bot's Profile"
	_codingOff = "\n- Coding (repo jobs): off; turn on in this bot's Profile"
	_webOff    = "\n- Web: off; turn on in this bot's Profile"
	_allOff    = _slackOut + _gitHubOut + _codingOff + _webOff
)

// unusable is the block in <known> of these lines, for a bot of owner.
func unusable(owner, lines string) string {
	return "\nYou can't use these now. Set no routine or follow-up that needs one, and bring one up only when " +
		owner + " asks for something that needs it; to an answer you have without it, don't add that you couldn't check it:" + lines
}

// chat is one bot's chat in a sessions test. ask sends a message, has the scripted model reply, and
// returns the user messages of the model call it made, oldest first: a resumed session's request
// carries the earlier turns, a new session's holds one message.
type chat struct {
	r    *reefd
	fake *fakeapi.Server
	feed *feed
	sent int // messages sent
	msgs int // messages the chat holds: the owner's and the bot's
}

func newChat(t *testing.T, r *reefd, fake *fakeapi.Server) *chat {
	t.Helper()
	f := r.watch(t)
	msgs := len(f.until(t, "the first snapshot", first).Messages)
	return &chat{r: r, fake: fake, feed: f, sent: msgs / 2, msgs: msgs}
}

func (c *chat) ask(t *testing.T, text string, reply fakeapi.Reply) []string {
	t.Helper()
	c.fake.Queue(reply)
	return c.send(t, text)
}

func (c *chat) send(t *testing.T, text string) []string {
	t.Helper()
	c.sent++
	c.msgs += 2
	c.r.send(t, fmt.Sprintf("m%d", c.sent), text)
	c.feed.until(t, "the run commits", committed(c.msgs))
	reqs := c.fake.Requests()
	return userTexts(t, reqs[len(reqs)-1])
}

func (c *chat) lose(t *testing.T, text string) {
	t.Helper()
	c.fake.Queue(fakeapi.Reply{Status: http.StatusForbidden})
	c.sent++
	c.msgs++
	c.r.send(t, fmt.Sprintf("m%d", c.sent), text)
	c.feed.until(t, "the run fails", func(s api.Snapshot) bool {
		return s.Running == nil && len(s.Messages) == c.msgs && s.Messages[c.msgs-1].Status == api.StatusFailed
	})
}

// hold sends a message that a rate limit puts back to wait: with no reset it stays pending for a
// minute.
func (c *chat) hold(t *testing.T, text string) {
	t.Helper()
	c.fake.Queue(fakeapi.Reply{Status: http.StatusTooManyRequests})
	c.sent++
	c.msgs++
	c.r.send(t, fmt.Sprintf("m%d", c.sent), text)
	c.feed.until(t, "the message waits", func(s api.Snapshot) bool {
		return s.Running == nil && len(s.Messages) == c.msgs && s.Messages[c.msgs-1].RetryAt != 0
	})
}

func (c *chat) cut(t *testing.T, text string) {
	t.Helper()
	c.fake.Queue(fakeapi.Reply{Text: "This goes on and on", Pause: make(chan struct{})})
	c.sent++
	c.msgs++
	call := len(c.fake.Requests()) + 1
	c.r.send(t, fmt.Sprintf("m%d", c.sent), text)
	answering(t, c.fake, call)
	c.r.stop(t, c.feed.until(t, "the run shows", running).Running.RunID)
	c.feed.until(t, "the run ends", func(s api.Snapshot) bool {
		return s.Running == nil && len(s.Messages) == c.msgs && s.Messages[c.msgs-1].Error == "stopped"
	})
}

func userTexts(t *testing.T, req json.RawMessage) []string {
	t.Helper()
	var body struct {
		Messages []struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(req, &body); err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, m := range body.Messages {
		var blocks []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}
		if m.Role != "user" || json.Unmarshal(m.Content, &blocks) != nil {
			continue
		}
		var text strings.Builder
		for _, b := range blocks {
			if b.Type == "text" {
				text.WriteString(b.Text)
			}
		}
		if text.Len() > 0 {
			out = append(out, text.String())
		}
	}
	return out
}

// _nowLine is the time a chat message has right before its words.
var _nowLine = regexp.MustCompile(`(?m)^\[Now: .*\]\n`)

// resumed holds the chat session's message n to said, without its one [Now: …] line, which comes after
// any <known> and <since_last_turn>.
func resumed(t *testing.T, texts []string, n int, said string) {
	t.Helper()
	if len(texts) != n || len(_nowLine.FindAllString(texts[n-1], -1)) != 1 ||
		strings.Contains(texts[n-1][_nowLine.FindStringIndex(texts[n-1])[1]:], "\n</") ||
		_nowLine.ReplaceAllString(texts[n-1], "") != said {
		t.Errorf("want a resumed session's message %d %q with its [Now: …] line before its words, got %d messages: %q",
			n, said, len(texts), texts)
	}
}

// resumedJob holds the job session's message n to said: a job isn't told the time.
func resumedJob(t *testing.T, texts []string, n int, said string) {
	t.Helper()
	if len(texts) != n || texts[n-1] != said {
		t.Errorf("want a resumed job's message %d %q, got %d messages: %q", n, said, len(texts), texts)
	}
}

func newSession(t *testing.T, texts []string, said string) {
	t.Helper()
	if len(texts) != 1 || !strings.HasPrefix(texts[0], "<known>\n") || !strings.HasSuffix(texts[0], "\n"+said) {
		t.Errorf("want a new session whose message ends %q, got %d messages: %q", said, len(texts), texts)
	}
}

// openDB opens the home's database beside reefd, which keeps it open: SQLite lets a second
// connection read and write.
func openDB(t *testing.T, home string) *sql.DB {
	t.Helper()
	uri := url.URL{Scheme: "file", Path: filepath.Join(home, "reef.db"), RawQuery: "_pragma=busy_timeout(5000)"}
	db, err := sql.Open("sqlite", uri.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// ageLastRun moves the end of the last run back by d. A clicked send is a run of its own, stored after
// the chat's, but the chat's idle time counts from its own runs, so it is passed over.
func ageLastRun(t *testing.T, home string, d time.Duration) {
	t.Helper()
	res, err := openDB(t, home).Exec(`UPDATE runs SET ended_at = ended_at - ?
		WHERE id = (SELECT max(id) FROM runs WHERE ended_at IS NOT NULL AND kind != 'send')`, d.Milliseconds())
	if err != nil {
		t.Fatal(err)
	}
	if n, _ := res.RowsAffected(); n != 1 {
		t.Fatalf("aged %d runs, want 1", n)
	}
}

func (r *reefd) owner(t *testing.T) string {
	t.Helper()
	var o api.Owner
	decode(t, r.get(t, "/api/owner"), &o)
	return o.Name
}

func (r *reefd) persona(t *testing.T, id int64) string {
	t.Helper()
	for _, b := range r.bots(t) {
		if b.ID == id {
			return b.Persona
		}
	}
	t.Fatalf("no bot %d", id)
	return ""
}

const _setPersona = "mcp__setup__set_persona"

// sent is what a model request carried: its system prompt and its tools' names.
type sent struct {
	system string
	tools  []string
}

func sentIn(t *testing.T, req json.RawMessage) sent {
	t.Helper()
	var body struct {
		System []block `json:"system"`
		Tools  []struct {
			Name string `json:"name"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(req, &body); err != nil {
		t.Fatal(err)
	}
	s := sent{system: body.System[len(body.System)-1].Text}
	for _, tool := range body.Tools {
		s.tools = append(s.tools, tool.Name)
	}
	return s
}

func (s sent) setup() bool {
	return strings.Contains(s.system, "<persona>\nYou are a new personal bot for Sam, and they have not set your job yet.") &&
		slices.Contains(s.tools, _setPersona)
}

// persona is the bot's persona as the bot list gives it.
func persona(t *testing.T, r *reefd) string {
	t.Helper()
	for _, b := range r.bots(t) {
		if b.ID == r.bot {
			return b.Persona
		}
	}
	t.Fatalf("bot %d not listed", r.bot)
	return ""
}

// skillMD is the SKILL.md the owner or reefd writes for a skill.
func skillMD(name, description, text string) string {
	return "---\nname: " + name + "\ndescription: " + description + "\n---\n" + text + "\n"
}

// skillPath is the SKILL.md of the bot's skill, or with a file the file in its folder.
func skillPath(home string, bot int64, name string, file ...string) string {
	if len(file) == 0 {
		file = []string{"SKILL.md"}
	}
	return filepath.Join(append([]string{home, "bots", strconv.FormatInt(bot, 10), "skills", name}, file...)...)
}

// seedSkill writes a skill into the bot's folder, as the owner would by hand.
func seedSkill(t *testing.T, home string, bot int64, name, description, text string) {
	t.Helper()
	writeFile(t, skillPath(home, bot, name), skillMD(name, description, text))
}

// skillCall calls the bot's skills: path is "" for the collection, else "/<name>".
func (r *reefd) skillCall(t *testing.T, method, path, body string) *http.Response {
	t.Helper()
	return request(t, r.client, method, fmt.Sprintf("%s/api/bots/%d/skills%s", r.url, r.bot, path), body)
}

// startSlack starts reefd with a fake Slack, signed in, and the seeded bot's Slack turned on.
func startSlack(t *testing.T, cfg fakeslack.Config) (*reefd, *fakeapi.Server, *fakeslack.Server) {
	t.Helper()
	fake := fakeapi.New(t)
	slack := newSlack(t, fake, cfg)
	r := start(t, t.TempDir(), fake)
	r.connect(t, `["slack"]`)
	return r, fake, slack
}

// connect sets the seeded bot's connections and wants 200.
func (r *reefd) connect(t *testing.T, names string) {
	t.Helper()
	if res := r.patch(t, r.bot, `{"connections":`+names+`}`); res.StatusCode != http.StatusOK {
		t.Fatalf("connections %s: %d", names, res.StatusCode)
	}
}

func (r *reefd) connections(t *testing.T) []api.Connection {
	t.Helper()
	var got []api.Connection
	decode(t, r.get(t, "/api/connections"), &got)
	return got
}

func slackCall(tool string, input string) call { return call{"mcp__slack__slack_" + tool, input} }

// toolNames is the name of each tool in a model request.
func toolNames(t *testing.T, req json.RawMessage) []string {
	t.Helper()
	var body struct {
		Tools []struct {
			Name string `json:"name"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(req, &body); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range body.Tools {
		names = append(names, tool.Name)
	}
	return names
}

// deferred is the name of each tool a model request leaves out of its tools and only names, in the
// text that tells the model to load them with ToolSearch.
func deferred(t *testing.T, req json.RawMessage) []string {
	t.Helper()
	var body struct {
		Messages []struct {
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(req, &body); err != nil {
		t.Fatal(err)
	}
	for _, m := range body.Messages {
		var text strings.Builder
		var whole string
		var blocks []struct {
			Text string `json:"text"`
		}
		if json.Unmarshal(m.Content, &whole) == nil {
			text.WriteString(whole)
		} else if json.Unmarshal(m.Content, &blocks) == nil {
			for _, b := range blocks {
				text.WriteString(b.Text)
			}
		}
		if _, list, ok := strings.Cut(text.String(), "to load tool schemas before calling them:\n"); ok {
			list, _, _ = strings.Cut(list, "\n\n")
			return strings.Split(list, "\n")
		}
	}
	return nil
}

// offered is the name of each tool a model request has, loaded or deferred.
func offered(t *testing.T, req json.RawMessage) []string {
	t.Helper()
	return slices.Concat(toolNames(t, req), deferred(t, req))
}

const _meHead = "# Me: who the owner is and how they like things\n"

const _peopleHead = "# People: who's who and how to reach them\n"

const _loopsHead = "# Loops: open promises and people waiting\n"

const _doneHead = "# Done: closed loops and how they closed\n"

// tidyBot is the seeded bot with the owner Sam, on a home a test can stop and start again: reefd not
// running is the Mac asleep, and a tidy that comes due meanwhile runs when reefd wakes.
type tidyBot struct {
	t      *testing.T
	home   string
	fake   *fakeapi.Server
	env    []string
	r      *reefd
	nights int       // tidies woken so far
	base   time.Time // each night's slot is a minute before the last one's, so no two share a fire key
}

func newTidyBot(t *testing.T, env ...string) *tidyBot {
	t.Helper()
	fake := fakeapi.New(t)
	b := &tidyBot{t: t, home: t.TempDir(), fake: fake, env: env, base: thisMinute()}
	b.r = start(t, b.home, fake, env...)
	if res := request(t, b.r.client, http.MethodPut, b.r.url+"/api/owner", `{"name":"Sam"}`); res.StatusCode != http.StatusNoContent {
		t.Fatalf("set owner: %d", res.StatusCode)
	}
	return b
}

// sleep stops reefd.
func (b *tidyBot) sleep(t *testing.T) {
	t.Helper()
	b.r.quit(t)
}

// rouse starts reefd with the bot's tidy due, its slot a minute earlier each night.
func (b *tidyBot) rouse(t *testing.T) {
	t.Helper()
	b.nights++
	timer := number(t, b.home, "SELECT id FROM timers WHERE kind = 'system' AND bot_id = ?", b.r.bot)
	setNext(t, b.home, timer, b.base.Add(-time.Duration(b.nights)*time.Minute))
	b.r = start(b.t, b.home, b.fake, b.env...)
}

// finished waits until the tidy has ended.
func (b *tidyBot) finished(t *testing.T) {
	t.Helper()
	timerRunsEnded(t, b.home, b.fake, b.nights)
}

// wake is a night: reefd starts with the tidy due and the tidy runs to its end.
func (b *tidyBot) wake(t *testing.T) {
	t.Helper()
	b.rouse(t)
	b.finished(t)
}

// night is reefd stopped, then woken with the tidy due.
func (b *tidyBot) night(t *testing.T) {
	t.Helper()
	b.sleep(t)
	b.wake(t)
}

func (b *tidyBot) shared(name string) string { return filepath.Join(b.home, "memory", name) }

func (b *tidyBot) own(name string) string {
	return filepath.Join(b.home, "bots", strconv.FormatInt(b.r.bot, 10), "memory", name)
}

// tidied is the last tidy having left these files as they are now: the memory folders' .tidy.json,
// a SHA-256 for each file.
func (b *tidyBot) tidied(t *testing.T, names ...string) {
	t.Helper()
	marks := map[string]map[string]string{}
	for _, name := range names {
		path := b.own(name)
		if name == "me.md" || name == "people.md" {
			path = b.shared(name)
		}
		dir := filepath.Dir(path)
		if marks[dir] == nil {
			marks[dir] = map[string]string{}
		}
		marks[dir][name] = fmt.Sprintf("%x", sha256.Sum256([]byte(readFile(t, path))))
	}
	for dir, saved := range marks {
		body, _ := json.Marshal(saved)
		writeFile(t, filepath.Join(dir, ".tidy.json"), string(body))
	}
}

// nothingInChat wants the chat to show nothing of the tidy: no message, notice or unread mark, and no
// outbox row.
func (b *tidyBot) nothingInChat(t *testing.T, snap api.Snapshot) {
	t.Helper()
	if len(snap.Messages) != 0 || len(snap.Notices) != 0 {
		t.Errorf("the chat has messages %+v and notices %+v, want none", snap.Messages, snap.Notices)
	}
	if n := number(t, b.home, "SELECT count(*) FROM outbox"); n != 0 {
		t.Errorf("%d outbox rows, want none", n)
	}
	if bots := b.r.bots(t); bots[0].LastBrief != 0 || bots[0].Preview != "" {
		t.Errorf("the bot list shows %+v, want no unread mark and no preview", bots[0])
	}
}

const _howToReach = " isn't in the chat: call notify_owner only when there is something worth telling " +
	"them; if nothing changed, finish without calling it.]\n"

// _howToReachDaily is the same of a daily or weekly routine, which says when nothing is new.
const _howToReachDaily = " isn't in the chat: call notify_owner with only what is worth telling them, never " +
	"what they said is done, even if Slack doesn't show it; if nothing is, tell them so in one short line, e.g. \"Nothing new in Slack.\" " +
	"Only when the task below is to tell them if or when something happens, and it didn't, finish without calling it.]\n"

const _queued = "queued for Sam: it reaches them when this run ends."

// shelf is a bot with Slack on and the owner Sam, on a home a test can stop and start again: reefd
// not running is the Mac asleep.
type shelf struct {
	t    *testing.T // the test that made it: a reefd's cleanup is tied to its test, which a subtest's end would trigger
	r    *reefd
	home string
	fake *fakeapi.Server
	tool int // notify_owner calls scripted so far
}

func newShelf(t *testing.T, cfg fakeslack.Config, env ...string) *shelf {
	t.Helper()
	fake := fakeapi.New(t)
	newSlack(t, fake, cfg)
	return newShelfOn(t, fake, env...)
}

// newShelfOn is a shelf on this fake API, with whatever connector it has.
func newShelfOn(t *testing.T, fake *fakeapi.Server, env ...string) *shelf {
	t.Helper()
	s := &shelf{t: t, home: t.TempDir(), fake: fake}
	s.r = start(t, s.home, fake, env...)
	s.r.connect(t, `["slack"]`)
	if res := request(t, s.r.client, http.MethodPut, s.r.url+"/api/owner", `{"name":"Sam"}`); res.StatusCode != http.StatusNoContent {
		t.Fatalf("set owner: %d", res.StatusCode)
	}
	return s
}

// asleepAt is a routine that comes due at slot while reefd isn't running, and reefd running again.
func (s *shelf) asleepAt(t *testing.T, id int64, slot time.Time) {
	t.Helper()
	s.r.quit(t)
	setNext(t, s.home, id, slot)
	s.r = start(s.t, s.home, s.fake)
}

// restart quits reefd and starts it again on the same home.
func (s *shelf) restart(t *testing.T) {
	t.Helper()
	s.r.quit(t)
	s.r = start(s.t, s.home, s.fake)
}

// tell scripts a timer run that calls notify_owner with each text, then ends with a reply no one
// sees. A release holds the run's first model call until it is closed.
func (s *shelf) tell(release <-chan struct{}, texts ...string) {
	for i, text := range texts {
		s.tool++
		input, _ := json.Marshal(map[string]any{"text": text, "items": []any{}})
		reply := fakeapi.Reply{Tool: &fakeapi.ToolUse{
			ID: fmt.Sprintf("toolu_notify_%d", s.tool), Name: "mcp__owner__notify_owner", Input: string(input)}}
		if i == 0 && release != nil {
			reply.Text, reply.Pause = "Reading Slack.", release
		}
		s.fake.Queue(reply)
	}
	s.fake.Queue(fakeapi.Reply{Text: "That is everything."})
}

// quiet scripts a timer run that finds nothing worth telling.
func (s *shelf) quiet() { s.fake.Queue(fakeapi.Reply{Text: "Nothing new."}) }

func setNext(t *testing.T, home string, id int64, at time.Time) {
	t.Helper()
	res, err := openDB(t, home).Exec("UPDATE timers SET next_run_at = ? WHERE id = ?", at.UnixMilli(), id)
	if err != nil {
		t.Fatal(err)
	}
	if n, _ := res.RowsAffected(); n != 1 {
		t.Fatalf("set the slot of %d timers, want 1", n)
	}
}

// nextRun is the timer's next_run_at in the database, 0 when NULL.
func nextRun(t *testing.T, home string, id int64) int64 {
	t.Helper()
	var next sql.NullInt64
	if err := openDB(t, home).QueryRow("SELECT next_run_at FROM timers WHERE id = ?", id).Scan(&next); err != nil {
		t.Fatal(err)
	}
	return next.Int64
}

// timerEvents are the source ids of the timer events, oldest first.
func timerEvents(t *testing.T, home string) []string {
	t.Helper()
	return column(t, home, "SELECT source_id FROM events WHERE source = 'timer' ORDER BY id")
}

// eventsOf are the timer events of one timer.
func eventsOf(t *testing.T, home string, id int64) []string {
	t.Helper()
	prefix := fmt.Sprintf("%d:", id)
	return slices.DeleteFunc(timerEvents(t, home), func(e string) bool { return !strings.HasPrefix(e, prefix) })
}

func column(t *testing.T, home, query string) []string {
	t.Helper()
	rows, err := openDB(t, home).Query(query)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var v sql.NullString
		if err := rows.Scan(&v); err != nil {
			t.Fatal(err)
		}
		out = append(out, v.String)
	}
	return out
}

// addFollowup stores a follow-up straight in the database, at a time a test chooses.
func addFollowup(t *testing.T, home string, bot int64, name, prompt string, next time.Time) int64 {
	t.Helper()
	res, err := openDB(t, home).Exec(`INSERT INTO timers (bot_id, kind, name, prompt, next_run_at,
		created_at, updated_at) VALUES (?, 'followup', ?, ?, ?, ?, ?)`,
		bot, name, prompt, next.UnixMilli(), time.Now().UnixMilli(), time.Now().UnixMilli())
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	return id
}

// runsEnded waits until n runs have ended.
func runsEnded(t *testing.T, home string, n int) {
	t.Helper()
	db := openDB(t, home)
	for end := time.Now().Add(30 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		var got int
		if err := db.QueryRow("SELECT count(*) FROM runs WHERE ended_at IS NOT NULL").Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got == n {
			return
		}
		if got > n || time.Now().After(end) {
			t.Fatalf("%d runs have ended, want %d", got, n)
		}
	}
}

// newRoutine makes a routine over the API and wants 201.
func (r *reefd) newRoutine(t *testing.T, req api.NewRoutine) api.Timer {
	t.Helper()
	body, _ := json.Marshal(req)
	res := r.timerCall(t, http.MethodPost, "", string(body))
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("create %q: %d", req.Name, res.StatusCode)
	}
	var tm api.Timer
	if err := json.NewDecoder(res.Body).Decode(&tm); err != nil {
		t.Fatal(err)
	}
	return tm
}

// timerCall calls the bot's timers: path is "" for the collection, else "/<id>" or "/<id>/run".
func (r *reefd) timerCall(t *testing.T, method, path, body string) *http.Response {
	t.Helper()
	return request(t, r.client, method, fmt.Sprintf("%s/api/bots/%d/timers%s", r.url, r.bot, path), body)
}

func (r *reefd) patchTimer(t *testing.T, id int64, body string) *http.Response {
	t.Helper()
	return r.timerCall(t, http.MethodPatch, fmt.Sprintf("/%d", id), body)
}

func (r *reefd) runNow(t *testing.T, id int64) {
	t.Helper()
	if res := r.timerCall(t, http.MethodPost, fmt.Sprintf("/%d/run", id), ""); res.StatusCode != http.StatusAccepted {
		t.Fatalf("run now %d: %d", id, res.StatusCode)
	}
}

// refused wants a 400 whose error says want.
func refused(t *testing.T, res *http.Response, want string) {
	t.Helper()
	var e api.Error
	if err := json.NewDecoder(res.Body).Decode(&e); err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != http.StatusBadRequest || !strings.Contains(e.Error, want) {
		t.Fatalf("got %d %q, want 400 saying %q", res.StatusCode, e.Error, want)
	}
}

// timers is the Work list the chat's stream carries.
func (r *reefd) timers(t *testing.T) []api.Timer {
	t.Helper()
	return r.watch(t).until(t, "the first snapshot", first).Timers
}

// briefs are the messages a timer run left, oldest first.
func briefs(s api.Snapshot) []api.Message {
	return slices.DeleteFunc(slices.Clone(s.Messages), func(m api.Message) bool { return m.Brief == nil })
}

func hasBriefs(n int) func(api.Snapshot) bool {
	return func(s api.Snapshot) bool { return s.Running == nil && len(briefs(s)) == n }
}

// wantBrief wants the message to be a bot message saying text, under this badge; its Ran must be
// between from and now.
func wantBrief(t *testing.T, m api.Message, from time.Time, text string, want api.Brief) {
	t.Helper()
	if m.From != api.FromBot || m.Text != text || m.Brief == nil {
		t.Fatalf("message %+v, want a bot message saying %q with a brief", m, text)
	}
	got := *m.Brief
	if got.Ran < from.UnixMilli() || got.Ran > time.Now().UnixMilli() {
		t.Errorf("ran %d, want it between %d and now", got.Ran, from.UnixMilli())
	}
	got.Ran = 0
	if !reflect.DeepEqual(got, want) {
		t.Errorf("brief %+v, want %+v", got, want)
	}
}

// _zone is the bot's zone in these tests (reefd runs with TZ set to it): of these zones, one per
// hour with no summer time and all in the browser's list, the one nearest noon when the tests start.
// No test then crosses the bot's midnight, where a new date starts a new session; a fixed
// Asia/Tokyo did, at 15:00 UTC (#250, #251).
var _zone = middayZone(time.Now())

func middayZone(now time.Time) string {
	best, gap := "", 24*time.Hour
	for _, name := range []string{"Pacific/Kiritimati", "Pacific/Tongatapu", "Pacific/Tarawa",
		"Pacific/Noumea", "Australia/Brisbane", "Asia/Tokyo", "Asia/Shanghai", "Asia/Bangkok", "Asia/Dhaka",
		"Asia/Karachi", "Asia/Dubai", "Europe/Istanbul", "Africa/Johannesburg", "Africa/Lagos",
		"Africa/Abidjan", "Atlantic/Cape_Verde", "America/Noronha", "America/Sao_Paulo",
		"America/Santo_Domingo", "America/Panama", "America/Guatemala", "America/Phoenix",
		"Pacific/Pitcairn", "Pacific/Gambier", "Pacific/Honolulu", "Pacific/Niue"} {
		loc, err := time.LoadLocation(name)
		if err != nil {
			panic(err)
		}
		local := now.In(loc)
		noon := time.Date(local.Year(), local.Month(), local.Day(), 12, 0, 0, 0, loc)
		if d := local.Sub(noon).Abs(); d < gap {
			best, gap = name, d
		}
	}
	return best
}

// zone is _zone, loaded.
func zone() *time.Location {
	loc, err := time.LoadLocation(_zone)
	if err != nil {
		panic(err)
	}
	return loc
}

// botTime is at as the bot reads times: "Mon, Jan 2, 2006, 15:04 GMT+9 (Asia/Tokyo)".
func botTime(at time.Time) string { return prompt.Stamp(at, zone()) }

// zoneTail is what botTime writes after the clock time: " GMT+9 (Asia/Tokyo)".
func zoneTail() string {
	now := time.Now()
	return strings.TrimPrefix(botTime(now), now.In(zone()).Format("Mon, Jan 2, 2006, 15:04"))
}

// thisMinute is the start of this minute: the slots in a test are minutes before it.
func thisMinute() time.Time { return time.Now().Truncate(time.Minute) }

// claudeEnvs is the environment of each engine and claude process of this reefd, as ps shows it.
func claudeEnvs(t *testing.T, bin string) string {
	t.Helper()
	var all strings.Builder
	for _, p := range processes(t, bin) {
		pid, _, _ := strings.Cut(p, " ")
		out, _ := exec.Command("ps", "eww", "-p", pid).Output()
		all.Write(out)
	}
	return all.String()
}

func timerIDs(ts []api.Timer) []int64 {
	ids := make([]int64, len(ts))
	for i, t := range ts {
		ids[i] = t.ID
	}
	return ids
}

func (r *reefd) usage(t *testing.T) api.Usage {
	t.Helper()
	var u api.Usage
	decode(t, r.get(t, "/api/usage"), &u)
	return u
}

// _searchType is the server tool claude's WebSearch makes its one extra model call with.
const _searchType = "web_search_20250305"

func (r *reefd) web(t *testing.T, on bool) {
	t.Helper()
	if res := r.patch(t, r.bot, fmt.Sprintf(`{"web":%t}`, on)); res.StatusCode != http.StatusOK {
		t.Fatalf("web %t: %d", on, res.StatusCode)
	}
}

// search has the scripted model call WebSearch next, and claude's search call answer result. Queue
// what follows it (say's calls and answer) after.
func (c *talk) search(query, result string) {
	c.fake.Queue(
		fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: fmt.Sprintf("toolu_web_%d", c.n+1), Name: "WebSearch",
			Input: fmt.Sprintf(`{"query":%q}`, query)}},
		fakeapi.Reply{Match: _searchType, Text: result},
	)
}
