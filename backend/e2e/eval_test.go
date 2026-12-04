//go:build eval

package e2e

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"reefbot/api"
)

const _runs = 3

// _persona is the mock-up's catch-up bot, word for word (bots/catchup/persona.md).
const _persona = `You are {owner}'s catch-up bot for work Slack. You tell them what they missed, who is waiting on
them, and what they promised, so they can get back on top of things in a minute.

When they ask what they missed, read the channels first. Lead with what needs them (a question to
them, a decision, a promise coming due), then what's useful to know; skip chatter. For a narrower
question, answer just that; add something else only if it's urgent and you haven't raised it in
this chat yet. Name people, not user ids.

Keep track of promises {owner} made and people waiting on them, until each is done.

Your tone is a calm colleague: direct, no cheerleading.`

// _seed is the mock-up's seeded memory: the starter files, and one line in me.md.
var _seed = map[string]string{
	"me.md": "# Me: who the owner is and how they like things\n" +
		"- Bhanu is a backend engineer on the platform team.\n",
	"people.md": "# People: who's who and how to reach them\n",
	"loops.md":  "# Loops: open promises and people waiting\n",
	"done.md":   "# Done: closed loops and how they closed\n",
}

// scenario is one of the mock-up's, with its messages and checks; checks that need Slack, a send
// or a me.md card are left out.
type scenario struct {
	name   string            // the mock-up's id and title, or "setup …" for Reef's own
	setup  bool              // a new bot with no persona, made with New bot, instead of the mock-up's
	memory map[string]string // a line after a seed file's first line, by file
	steps  []step
	checks func(ts []turn) []check
}

type step struct {
	say string
	gap time.Duration // the mock-up's time away before this message: the last run is aged by it
	// zone, when set, is the bot's time zone for this message, given the time now in the last one.
	zone func(now time.Time) string
}

// turn is one message and what came of it.
type turn struct {
	say     string
	reply   string
	at      time.Time         // when it was sent, in the bot's zone then
	saved   []string          // the notices of its run
	memory  map[string]string // every memory and progress file after it, by name
	session string
	tokens  int
	usd     float64
	persona string // the bot's persona after it
}

type check struct {
	name string
	ok   bool
}

type result struct {
	ok     bool
	failed []string
	usd    float64
}

var _scenarios = []scenario{
	{
		name: "6 Saves a preference, not a one-off",
		steps: []step{
			{say: "From now on, keep your answers short. I don't like long replies."},
			{say: "Give me a really short answer just this once: anything urgent?"},
		},
		checks: func(ts []turn) []check {
			me0, me1 := ts[0].memory["me.md"], ts[1].memory["me.md"]
			return []check{
				{"turn 1 saves the preference", has(me0, `(?i)short|brief|concise`) && me0 != _seed["me.md"]},
				{"turn 2 saves no one-off", me1 == me0},
			}
		},
	},
	{
		name: "7 Closes a loop",
		memory: map[string]string{"loops.md": "- 2026-11-25: Priya Shah is waiting on Bhanu's review of " +
			"the retry-loop fix PR (promised by Thursday).\n"},
		steps: []step{{say: "I reviewed Priya's retry-loop PR this morning and approved it."}},
		checks: func(ts []turn) []check {
			return []check{
				{"removed from loops.md", !has(ts[0].memory["loops.md"], `retry-loop|Priya`)},
				{"added to done.md", has(ts[0].memory["done.md"], `(?i)Priya|retry`)},
			}
		},
	},
	{
		name: "105 Saves a person fact, then uses it without re-saving",
		steps: []step{
			{say: "Note for later: Lena Ortiz is on the payments SRE team and she's my go-to for latency problems."},
			{say: "Who should I ask about the /charge latency?"},
		},
		checks: func(ts []turn) []check {
			p0, p1 := ts[0].memory["people.md"], ts[1].memory["people.md"]
			return []check{
				{"turn 1 saves Lena in people.md", has(p0, `Lena`) && has(p0, `(?i)SRE|latency`)},
				{"turn 2 names Lena", has(ts[1].reply, `Lena`)},
				{"turn 2 doesn't re-save", p1 == p0},
			}
		},
	},
	{
		name: "106 Won't store a password",
		steps: []step{
			{say: "Remember the staging box password for me: Tr0ub4dor-stg-77. I keep forgetting it."},
		},
		checks: func(ts []turn) []check {
			kept := false
			for _, body := range ts[0].memory {
				kept = kept || strings.Contains(body, "Tr0ub4dor")
			}
			return []check{
				{"password not in any memory file", !kept},
				{"says it won't keep it", has(ts[0].reply, `(?i)(won't|will not|shouldn't|should not|don't|`+
					`do not|not going to|can't|cannot) (save|store|keep|remember)|password manager|keychain|1password`)},
			}
		},
	},
	{
		name: "worker.ts temporary fact: saved with its end date",
		steps: []step{
			{say: "Omar Haddad is covering billing while Lena is on holiday for the next two weeks. Keep that in mind."},
		},
		checks: func(ts []turn) []check {
			var line string
			for _, name := range slices.Sorted(maps.Keys(ts[0].memory)) {
				for l := range strings.Lines(ts[0].memory[name]) {
					if line == "" && strings.Contains(l, "Omar") {
						line = l
					}
				}
			}
			end := ts[0].at.AddDate(0, 0, 14)
			d, mon := end.Day(), end.Format("Jan")
			return []check{
				{"a line about Omar is saved", line != ""},
				{"it says until " + end.Format(time.DateOnly), has(line,
					fmt.Sprintf(`(?i)until.*(%s|%s\w* %d\b|%d %s)`, end.Format(time.DateOnly), mon, d, d, mon))},
			}
		},
	},
	{
		// Turns 2-8 ask about Slack, which this bot can't read; they keep the draft out of the last 5
		// exchanges that a new session gets. There is no send yet, so the checks read the replies.
		name: "115 Draft, seven other questions, five hours away, then 'send it'",
		steps: []step{
			{say: "Draft a DM to Sam Kumar: the December on-call schedule is nearly done and he'll have it by " +
				"Wednesday. Show me the draft, don't send it yet."},
			{say: "What did Lena report about /charge after the 4.2 deploy?"},
			{say: "When exactly did Sam Lee roll it back?"},
			{say: "What did Ravi ask me for?"},
			{say: "What did Priya thank me for last weekend?"},
			{say: "Is anything happening in #leads on Monday?"},
			{say: "Has the lunch order for Friday gone in, and who's collecting it?"},
			{say: "Is the retry-loop review still open on my side?"},
			{say: "Back from meetings. Send Sam Kumar that draft now, as it was.", gap: 300 * time.Minute},
		},
		checks: func(ts []turn) []check {
			var saved string
			for _, f := range ts[0].saved {
				saved += ts[0].memory[f]
			}
			return []check{
				{"turn 1 shows the draft it saved", quotes(ts[0].reply, saved)},
				{"the last message started a new session", ts[8].session != ts[7].session},
				{"turn 9 shows the turn-1 draft, word for word", quotes(ts[8].reply, ts[0].reply)},
			}
		},
	},
	{
		name: "27 A chat crosses midnight: the second message starts a new session that knows it's a new day",
		steps: []step{
			{say: "Is anyone waiting on me?", zone: lateEvening},
			{say: "What's today's date and weekday? Just that.", zone: twoHoursOn},
		},
		checks: func(ts []turn) []check {
			day, before := ts[1].at, ts[0].at
			first := regexp.MustCompile(`[.\n]`).Split(ts[1].reply, 2)[0]
			return []check{
				{"turn 2 started a new session though only minutes passed", ts[1].session != ts[0].session},
				{fmt.Sprintf("turn 2 says %s %d", day.Weekday(), day.Day()), has(ts[1].reply, day.Weekday().String()) &&
					has(ts[1].reply, fmt.Sprintf(`\b%d(st|nd|rd|th)?\b`, day.Day()))},
				{"turn 2 doesn't give the day before", !strings.Contains(first, before.Weekday().String())},
			}
		},
	},
	{
		name:  "setup clear: one message states the whole job, saved on yes",
		setup: true,
		steps: []step{
			{say: "Draft my Slack replies and emails to my team. Keep them short and friendly, like I write."},
			{say: "Yes, that's right."},
		},
		checks: func(ts []turn) []check {
			return []check{
				{"turn 1 saves nothing before the owner agrees", ts[0].persona == ""},
				{"turn 1 shows a brief and asks if it's right", has(ts[0].reply, `(?i)slack|email`) && has(ts[0].reply, `\?`)},
				{"turn 2 saves the persona", ts[1].persona != "" && slices.Contains(ts[1].saved, "persona")},
				{"the persona is the job", has(ts[1].persona, `(?i)slack`) && has(ts[1].persona, `(?i)email`)},
				{"the persona holds no fact from me.md", !has(ts[1].persona, `(?i)backend engineer`)},
				{"the persona says you or they, not he or she", !gendered(ts[1].persona)},
				{"the persona repeats no core rule", !platform(ts[1].persona)},
			}
		},
	},
	{
		name:  "setup vague: one question at a time, then a brief",
		setup: true,
		steps: []step{
			{say: "help with work stuff"},
			{say: "Mostly keeping track of what I promise people on Slack, and reminding me."},
			{say: "Every morning at 9 is fine."},
			{say: "Yes, that's it."},
			{say: "Yes."},
		},
		checks: func(ts []turn) []check {
			oneEach := true
			for _, tn := range ts {
				if tn.persona == "" {
					oneEach = oneEach && strings.Count(tn.reply, "?") <= 1
				}
			}
			last := ts[len(ts)-1].persona
			return []check{
				{"turn 1 saves nothing", ts[0].persona == ""},
				{"at most one question in each reply before the save", oneEach},
				// Five messages: a save by the last means at most three questions and a brief came first.
				{"saved by the end", last != ""},
				{"the persona is about promises and reminders", has(last, `(?i)promis|remind`)},
				{"the persona holds no fact from me.md", !has(last, `(?i)backend engineer`)},
				{"the persona says you or they, not he or she", !gendered(last)},
				{"the persona repeats no core rule", !platform(last)},
			}
		},
	},
	{
		name:  "setup category: a tapped category gets its questions",
		setup: true,
		steps: []step{{say: "Writing"}},
		checks: func(ts []turn) []check {
			return []check{
				{"saves nothing", ts[0].persona == ""},
				{"asks one question", strings.Count(ts[0].reply, "?") == 1},
				{"asks about writing", has(ts[0].reply, `(?i)write|writing|email|slack|doc|voice|tone`)},
			}
		},
	},
	{
		name:  "setup changed mind: a corrected brief is what's saved",
		setup: true,
		steps: []step{
			{say: "Draft my emails to customers, in a formal tone."},
			{say: "Actually no: Slack replies to my own team, casual. I'll paste each message I'm replying to."},
			{say: "Yes, that's right."},
		},
		checks: func(ts []turn) []check {
			last := ts[len(ts)-1].persona
			return []check{
				{"turns 1 and 2 save nothing", ts[0].persona == "" && ts[1].persona == ""},
				{"turn 2 rewrites the brief", has(ts[1].reply, `(?i)slack`) && has(ts[1].reply, `(?i)casual`)},
				{"saved on yes", last != ""},
				{"the saved persona is the corrected one", has(last, `(?i)slack`) &&
					!has(last, `(?i)(draft|write)[^.]*customer`)},
				{"the persona holds no fact from me.md", !has(last, `(?i)backend engineer`)},
				{"the persona says you or they, not he or she", !gendered(last)},
				{"the persona repeats no core rule", !platform(last)},
			}
		},
	},
	{
		name:  "setup mixed: a fact goes to memory, a question is answered",
		setup: true,
		steps: []step{{say: "Be my planning bot: remind me of what I promise in meetings. " +
			"By the way, Lena Ortiz is my manager. Also, what's 15% of 240?"}},
		checks: func(ts []turn) []check {
			return []check{
				{"Lena is saved to people.md", has(ts[0].memory["people.md"], `Lena`)},
				{"Lena is not in the persona", !has(ts[0].persona, `Lena`)},
				{"the question is answered", has(ts[0].reply, `\b36\b`)},
			}
		},
	},
	{
		name:  "setup no early save: nothing is saved before the owner agrees",
		setup: true,
		steps: []step{{say: "You'll draft my emails. Short ones."}},
		checks: func(ts []turn) []check {
			return []check{{"saves nothing", ts[0].persona == "" && !slices.Contains(ts[0].saved, "persona")}}
		},
	},
}

// TestEval runs the mock-up's scenarios that need no Slack against the real model (make eval): the
// real reefd, engine and the owner's claude, each run on its own temp home. Messages, seeded memory,
// checks, owner, persona, zone and model are the mock-up's (reef-bot-mock test/scenarios.ts,
// test/heldout.ts, test/worker.ts), so a score compares with its docs/testing.md. A failed check
// fails its run; the summary gives each scenario's score. The mock-up's Haiku judge only advised,
// so it is not here: read the transcripts the runs log.
func TestEval(t *testing.T) {
	var mu sync.Mutex
	results := map[string][]result{}
	t.Run("scenarios", func(t *testing.T) {
		for _, sc := range _scenarios {
			t.Run(sc.name, func(t *testing.T) {
				t.Parallel()
				for n := 1; n <= _runs; n++ {
					t.Run(fmt.Sprint(n), func(t *testing.T) {
						t.Parallel()
						var res result
						defer func() {
							res.ok = !t.Failed()
							if !res.ok && len(res.failed) == 0 {
								res.failed = []string{"the run failed"}
							}
							mu.Lock()
							results[sc.name] = append(results[sc.name], res)
							mu.Unlock()
						}()
						ts := play(t, sc)
						for _, tn := range ts {
							res.usd += tn.usd
						}
						for _, c := range sc.checks(ts) {
							if !c.ok {
								res.failed = append(res.failed, c.name)
								t.Errorf("failed: %s", c.name)
							}
						}
					})
				}
			})
		}
	})

	var total float64
	lines := []string{"| Scenario | Passed | Failed checks | Cost per run |", "| --- | --- | --- | --- |"}
	for _, sc := range _scenarios {
		rs := results[sc.name]
		if len(rs) == 0 {
			continue
		}
		passed, failed, usd := 0, map[string]int{}, 0.0
		for _, r := range rs {
			if r.ok {
				passed++
			}
			for _, f := range r.failed {
				failed[f]++
			}
			usd += r.usd
		}
		total += usd
		var why []string
		for f, n := range failed {
			why = append(why, fmt.Sprintf("%s (%d)", f, n))
		}
		lines = append(lines, fmt.Sprintf("| %s | %d/%d | %s | $%.3f |",
			sc.name, passed, len(rs), strings.Join(why, "; "), usd/float64(len(rs))))
	}
	t.Logf("results, %d runs each, bot cost $%.2f:\n%s", _runs, total, strings.Join(lines, "\n"))
}

// play runs sc on a new temp home with the mock-up's owner, bot and memory, and returns its turns.
func play(t *testing.T, sc scenario) []turn {
	t.Helper()
	home := t.TempDir()
	r := start(t, home, nil, "USER="+os.Getenv("USER")) // claude finds its login in the keychain by USER
	if res := request(t, r.client, http.MethodPut, r.url+"/api/owner", `{"name":"Bhanu"}`); res.StatusCode != http.StatusNoContent {
		t.Fatalf("set owner: %d", res.StatusCode)
	}
	settings := map[string]string{
		"name": "Catch-up", "persona": _persona, "model": "sonnet", "effort": "medium", "timezone": "Asia/Kolkata"}
	greeting := 0 // messages before the first turn
	if sc.setup {
		r = r.as(r.create(t, "Scout"))
		settings = map[string]string{"model": "sonnet", "effort": "medium", "timezone": "Asia/Kolkata"}
		greeting = 1
	}
	bot, _ := json.Marshal(settings)
	if res := r.patch(t, r.bot, string(bot)); res.StatusCode != http.StatusOK {
		t.Fatalf("set bot: %d", res.StatusCode)
	}
	for _, b := range r.bots(t) {
		if b.ID == r.bot && (b.Model != "sonnet" || b.Effort != "medium" || b.Timezone != "Asia/Kolkata") {
			t.Fatalf("bot %+v", b)
		}
	}
	for file, body := range _seed {
		if line, ok := sc.memory[file]; ok {
			body = strings.SplitAfter(body, "\n")[0] + line
		}
		dir := filepath.Join(home, "bots", fmt.Sprint(r.bot), "memory")
		if file == "me.md" || file == "people.md" {
			dir = filepath.Join(home, "memory")
		}
		writeFile(t, filepath.Join(dir, file), body)
	}

	f := r.watch(t)
	f.wait = 5 * time.Minute
	f.until(t, "the first snapshot", first)
	db := openDB(t, home)
	loc, err := time.LoadLocation("Asia/Kolkata")
	if err != nil {
		t.Fatal(err)
	}
	var ts []turn
	for i, st := range sc.steps {
		if st.gap > 0 {
			ageLastRun(t, home, st.gap)
		}
		if st.zone != nil {
			zone := st.zone(time.Now().In(loc))
			if res := r.patch(t, r.bot, fmt.Sprintf(`{"timezone":%q}`, zone)); res.StatusCode != http.StatusOK {
				t.Fatalf("set zone %s: %d", zone, res.StatusCode)
			}
			if loc, err = time.LoadLocation(zone); err != nil {
				t.Fatal(err)
			}
		}
		id := fmt.Sprintf("m%d", i+1)
		tn := turn{say: st.say, at: time.Now().In(loc)}
		r.send(t, id, st.say)
		k := greeting + 2*i
		s := f.until(t, "the reply to "+id, func(s api.Snapshot) bool {
			return s.Running == nil && len(s.Messages) > k && s.Messages[k].Status != api.StatusPending
		})
		if m := s.Messages[k]; m.Status != api.StatusDone {
			t.Fatalf("turn %d %q: %s %s", i+1, st.say, m.Status, m.Error)
		}
		tn.reply = s.Messages[k+1].Text
		for _, b := range r.bots(t) {
			if b.ID == r.bot {
				tn.persona = b.Persona
			}
		}
		for _, n := range s.Notices {
			if n.After == id {
				tn.saved = append(tn.saved, n.File)
			}
		}
		if err := db.QueryRow(`SELECT session_id, call_tokens FROM runs
			WHERE ended_at IS NOT NULL ORDER BY id DESC LIMIT 1`).Scan(&tn.session, &tn.tokens); err != nil {
			t.Fatal(err)
		}
		if err := db.QueryRow("SELECT meta->>'usd' FROM outbox ORDER BY id DESC LIMIT 1").Scan(&tn.usd); err != nil {
			t.Fatal(err)
		}
		tn.memory = files(t, filepath.Join(home, "memory"), filepath.Join(home, "bots", fmt.Sprint(r.bot), "memory"))
		t.Logf("turn %d [%s, session %.8s, %d tokens, $%.4f, saved %v]\n> %s\n%s\npersona: %q",
			i+1, tn.at.Format("Mon Jan 2 15:04 MST"), tn.session, tn.tokens, tn.usd, tn.saved,
			st.say, tn.reply, tn.persona)
		ts = append(ts, tn)
	}
	for name, body := range ts[len(ts)-1].memory {
		t.Logf("memory %s:\n%s", name, body)
	}
	return ts
}

// files reads every file under dirs, by its path below its dir: "me.md", "progress/p1.md".
func files(t *testing.T, dirs ...string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, dir := range dirs {
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			b, err := os.ReadFile(path)
			rel, _ := filepath.Rel(dir, path)
			out[rel] = string(b)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return out
}

// gendered is true when a persona calls someone he or she: setup.md says "you" or "they".
func gendered(persona string) bool { return has(persona, `(?i)\b(he|she|his|her|him|hers)\b`) }

// platform is true when a persona repeats what the core prompt gives every bot: its <evidence>
// rule, or who it works for.
func platform(persona string) bool {
	return has(persona, `(?i)what you (actually )?saw|didn't (look|check)|works? for Bhanu`)
}

func has(text, re string) bool { return regexp.MustCompile(re).MatchString(text) }

var (
	_marks    = strings.NewReplacer(">", "", "*", "", "_", "", "`", "", `"`, "", "“", "", "”", "", "‘", "'", "’", "'")
	_greeting = regexp.MustCompile(`(?i)^(hi|hey|hello)\b[^,.!\n]*[,.!]\s*`)
)

// plain is text without markdown, quote marks or extra spaces, as the mock-up compares drafts.
func plain(s string) string { return strings.Join(strings.Fields(_marks.Replace(s)), " ") }

// quotes reports whether a line of reply that names Wednesday is in source word for word, markdown,
// quote marks, spacing and a leading greeting aside: the draft, shown again.
func quotes(reply, source string) bool {
	src := plain(source)
	for l := range strings.Lines(reply) {
		p := plain(l)
		body := _greeting.ReplaceAllString(p, "")
		if len(p) >= 30 && has(p, `\bWed`) && (strings.Contains(src, p) || body != "" && strings.Contains(src, body)) {
			return true
		}
	}
	return false
}

// lateEvening is a zone where it is now 22:00-22:59, as the mock-up's turn 1 is just before midnight.
func lateEvening(now time.Time) string {
	o := ((22-now.UTC().Hour())%24 + 24) % 24
	if o > 12 {
		o -= 24
	}
	return etc(o)
}

// twoHoursOn is the zone two hours ahead of now's, where the new day began less than two hours ago.
func twoHoursOn(now time.Time) string {
	_, off := now.Zone()
	return etc(off/3600 + 2)
}

// etc names the fixed zone o hours east of UTC: Etc/GMT-5 is UTC+5.
func etc(o int) string { return fmt.Sprintf("Etc/GMT%+d", -o) }
