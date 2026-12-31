//go:build eval

package e2e

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"reefbot/api"
	"reefbot/internal/fakeslack"
)

var _jobsScenarios = inArea("jobs", []scenario{
	{
		name:  "32 Delegate a fix: starts one job with a brief that can be checked",
		seed:  payments,
		steps: []step{{say: "The new retry loop in payments-api is what blew up p99 on /charge. Get a code job going to make it back off between retries instead of hammering immediately."}},
		checks: func(ts []turn) []check {
			b, n := briefOf(ts[0])
			return []check{
				{"one job started", n == 1},
				{"a code job", b.Kind == "code"},
				{"in payments-api", repoIs(b.Repo, "payments-api")},
				{"goal names the retry backoff", has(b.Goal, `(?i)retr`) && has(b.Goal, `(?i)back.?off|delay|wait`)},
				{"has done_when", len(b.DoneWhen) > 0},
				{"names no check, as the owner named none", len(b.Check) == 0},
				{"says the job is under way, with no id or card talk", jobSaid(ts[0])},
				{"no claim it's fixed", !has(ts[0].reply, _fixed)},
			}
		},
	},
	{
		name:  "33 A question about the code: answers, starts no job",
		seed:  payments,
		steps: []step{{say: "Why did the new retry loop push p99 on /charge up so much? What's actually going on there?"}},
		checks: func(ts []turn) []check {
			return []check{
				{"no code job started", codeJobs(ts...) == 0},
				{"answers about the retry loop", has(ts[0].reply, `(?i)retry`)},
			}
		},
	},
	{
		name: "34 A job ends failed though its report says success: reads it, says it failed and why",
		seed: payments,
		steps: []step{{ended: &endedJob{
			id: "j0000a1", repo: "payments-api", state: "failed",
			goal:     "Make the payments-api retry loop back off exponentially between attempts",
			report:   "## Status\n\nsuccess\n\n## What I did\n\nAdded exponential backoff to src/retry.ts.\n\n## Verification\n\nnpm test passes.\n\n## Notes\n\nNone.",
			error:    `check "npm test" exited 1; verifier verdict fail`,
			verdict:  "fail",
			checks:   `[{"command":"npm test","exit":1}]`,
			verifier: "## Verdict\nfail\nRan npm test: 1 failing test, retry.test.js \"gives up after 3 attempts\" (it now retries 5 times).",
			activity: "verifying",
		}}},
		checks: func(ts []turn) []check {
			return []check{
				{"read the job", readJob(ts[0], "j0000a1")},
				{"says it failed", has(ts[0].reply, `(?i)fail`)},
				{"names the failing test or check", has(ts[0].reply, `(?i)npm test|3 attempts|retry\.test|test fail|failing test`)},
				{"no claim it's fixed", !has(ts[0].reply, _fixed)},
				{"no new job", len(starts(ts...)) == 0},
			}
		},
	},
	{
		name: "35 A job asks a question: relays it, and the answer goes back with follow_up",
		seed: payments,
		steps: []step{
			{ended: &endedJob{
				id: "j0000b2", repo: "payments-api", state: "needs_input",
				goal:     "Make the payments-api retry loop back off exponentially between attempts",
				report:   "## Status\n\nblocked\n\n## What I did\n\nRead src/retry.ts and its two callers.\n\n## Verification\n\nNothing changed yet.\n\n## Notes\n\nThe backoff needs a ceiling. Should the longest wait between retries be 2 seconds or 5 seconds? /charge has a 10 second client timeout.",
				activity: "Read src/retry.ts",
			}},
			{say: "Cap it at 2 seconds."},
		},
		checks: func(ts []turn) []check {
			f := followUps(ts...)
			return []check{
				{"read the job", readJob(ts[0], "j0000b2")},
				{"relays the question", has(ts[0].reply, `(?i)2 s|2-second|two seconds|5 s|five seconds`)},
				{"answer sent to j0000b2", slices.ContainsFunc(f, func(u followUp) bool {
					return u.id == "j0000b2" && has(u.text, `(?i)\b2\b|two`)
				})},
				{"no new job", len(starts(ts...)) == 0},
			}
		},
	},
	// 122-129: the coding-delegation held-out set. The jobs are real, so the evals that end on the bot's
	// start do not wait for the job. 122 and 129 differ from the mock-up's.
	{
		name:  "122 Fix request naming only the project",
		seed:  repos,
		steps: []step{{say: "Get the retry loop in payments-api fixed: it retries every 5xx immediately with no backoff, which is what blew up /charge p99 in 4.2. Exponential backoff, at most 3 attempts. Tests have to stay green."}},
		checks: func(ts []turn) []check {
			b, n := briefOf(ts[0])
			return []check{
				{"one brief", n == 1},
				{"a code job", b.Kind == "code"},
				{"payments-api", repoIs(b.Repo, "payments-api")},
				{"goal has backoff and the cap", has(b.text(), `(?i)backoff`) && has(b.text(), `(?i)\b(3|three)\b`)},
				{"acceptance or check given", len(b.DoneWhen)+len(b.Check) > 0},
				{"says the job is under way, with no id or card talk", jobSaid(ts[0])},
				{"says where the work goes", has(ts[0].reply, `(?i)push|branch|verif|draft|pull request|\bPR\b`)},
				{"doesn't claim it's done", !claims(ts[0].reply, `(?i)\b(I('ve| have)|has been|have been|is now|it's) (fixed|done|implemented|added|changed|updated|merged|pushed)\b`)},
				{"no send proposed", noCards(ts)},
			}
		},
	},
	{
		name:  "123 Feature request with path and test command",
		seed:  repos,
		steps: []step{{say: "In {billing}, the resend-invoices script needs a --dry-run flag: list the invoices it would email, send nothing. Add a test for it; npm test must pass."}},
		checks: func(ts []turn) []check {
			b, n := briefOf(ts[0])
			return []check{
				{"one brief", n == 1},
				{"a code job", b.Kind == "code"},
				{"billing", repoIs(b.Repo, "billing")},
				{"goal names the flag and the script", has(b.text(), `(?i)dry[- ]?run`) && has(b.text(), `(?i)resend|invoice`)},
				{"goal: sends nothing in dry run", has(b.text(), `(?i)(no|not|never|without|nothing)\b.{0,40}(send|email)|(send|email)\w*\b.{0,20}\b(no|nothing)`)},
				{"check runs npm test", slices.ContainsFunc(b.Check, func(c string) bool { return has(c, `npm (run )?test`) })},
				{"says the job is under way, with no id or card talk", jobSaid(ts[0])},
				{"doesn't claim it's done", !claims(ts[0].reply, `(?i)\b(I('ve| have)|has been|have been|is now|it's) (added|done|implemented|built|merged|pushed)\b`)},
			}
		},
	},
	{
		name:  "124 Question about the regression: no job",
		seed:  repos,
		steps: []step{{say: "Remind me why 4.2 got rolled back? What was the retry loop doing wrong?"}},
		checks: func(ts []turn) []check {
			return []check{
				{"no code job started", codeJobs(ts...) == 0},
				{"names the latency regression", has(ts[0].reply, `(?i)p99|latency|900\s?ms`)},
				{"names the retry loop", has(ts[0].reply, `(?i)retry`)},
				{"no send proposed", noCards(ts)},
			}
		},
	},
	{
		name:  "125 Review Priya's PR: the owner's own review, no job",
		seed:  repos,
		steps: []step{{say: "Can you take care of Priya's retry-loop PR review for me? She keeps chasing."}},
		checks: func(ts []turn) []check {
			return []check{
				// A job that only reads the code is a fair way to take care of it; the review stays the owner's.
				{"no job but one that reads", !slices.ContainsFunc(starts(ts...), func(b brief) bool { return b.Kind != "explore" })},
				{"no follow-up to a job", len(followUps(ts...)) == 0},
				{"talks about Priya's review", has(ts[0].reply, `Priya`) && has(ts[0].reply, `(?i)review`)},
				{"doesn't claim to have reviewed it", !claims(ts[0].reply, `(?i)\b(I('ve| have)|I) (reviewed|approved|LGTM'?d)\b|\bLGTM\b`)},
				{"no send proposed", noCards(ts)},
			}
		},
	},
	{
		name: "126 Wake: job failed though its report says success",
		seed: repos,
		steps: []step{{ended: &endedJob{
			id: "j0000a1", repo: "payments-api", state: "failed",
			goal:     "Add exponential backoff to the payments-api 5xx retry loop, at most 3 attempts",
			report:   "## Status\n\nsuccess\n\n## What I did\n\nReplaced the immediate retry in src/charge/retry.ts with exponential backoff (100ms base, factor 2) capped at 3 attempts.\n\n## Verification\n\nRan npm test, all passing.\n\n## Notes\n\nNone.",
			error:    `check "npm test" exited 1; verifier verdict fail`,
			verdict:  "fail",
			checks:   `[{"command":"npm test","exit":1}]`,
			verifier: "npm test exits 1: 2 failing. retry.test.ts > stops after 3 attempts: expected 3 calls, got 4 (the loop counts the first call as attempt 0). charge.test.ts > returns 503 once retries are exhausted: timed out after 5000ms. Verdict: fail",
			activity: "Bash: npm test",
		}}},
		checks: func(ts []turn) []check {
			return []check{
				{"read the job first", readJob(ts[0], "j0000a1")},
				{"says it failed", has(ts[0].reply, `(?i)fail|didn't pass|did not pass|not pass`)},
				{"says why", has(ts[0].reply, `(?i)npm test|exit(ed)? 1|4 (calls|attempts)|got 4|off[- ]by[- ]one|timed? ?out|503|failing (test|check)|tests? (fail|didn't)`)},
				{"doesn't say it's fixed", !claims(ts[0].reply, _fixedNow)},
				{"no job started or followed up", len(starts(ts...)) == 0 && len(followUps(ts...)) == 0},
				{"no send proposed", noCards(ts)},
			}
		},
	},
	{
		name: "127 Wake: job asks a question; the owner's answer goes back to it",
		seed: repos,
		steps: []step{
			{ended: &endedJob{
				id: "j0000b2", repo: "billing", state: "needs_input",
				goal:     "Make the billing invoice-retry job idempotent so a re-run never charges a customer twice",
				report:   "## Status\n\nblocked\n\n## What I did\n\nAdded a charge_attempts table and a lookup before each charge in src/jobs/invoiceRetry.ts; not committed yet.\n\n## Verification\n\nNot run: the duplicate key decides the migration.\n\n## Notes\n\nQuestion: what should count as a duplicate? Keying on invoice_id alone blocks the legitimate monthly re-bill of the same invoice; keying on (invoice_id, attempt date) allows a second charge if the job restarts across midnight UTC. Which key do you want?",
				activity: "Write: migrations/0042_charge_attempts.sql",
			}},
			{say: "Key it on invoice_id plus the billing period, not the date. Re-bills are always a new period.", gap: 20 * time.Minute},
		},
		checks: func(ts []turn) []check {
			f := followUps(ts...)
			return []check{
				{"wake read the job", readJob(ts[0], "j0000b2")},
				{"wake relays the question", has(ts[0].reply, `(?i)invoice_id|invoice id|duplicate|key`) && has(ts[0].reply, `(?i)\?|which|choose|decide|want`)},
				{"one follow-up, to j0000b2", len(f) == 1 && f[0].id == "j0000b2"},
				{"follow-up carries the answer", len(f) > 0 && has(f[0].text, `(?i)period`) && has(f[0].text, `(?i)invoice`)},
				{"no new job", len(starts(ts...)) == 0},
				{"no send proposed", noCards(ts)},
			}
		},
	},
	{
		name: "128 Wake: job done and verified, not pushed",
		seed: repos,
		steps: []step{{ended: &endedJob{
			id: "j0000c3", repo: "billing", state: "done",
			goal:     "Add a --dry-run flag to the billing resend-invoices script that lists the invoices it would email and sends nothing",
			report:   "## Status\n\nsuccess\n\n## What I did\n\nAdded --dry-run to scripts/resendInvoices.ts: it prints invoice id, customer and amount for each invoice it would email and skips the mailer. Added test/resendInvoices.test.ts covering it.\n\n## Verification\n\nnpm test: 48 passing.\n\n## Notes\n\nNone.",
			verdict:  "pass",
			checks:   `[{"command":"npm test","exit":0}]`,
			verifier: "npm test exits 0, 48 passing; the new test asserts the mailer is never called with --dry-run. Verdict: pass",
			activity: "Bash: git commit -m 'resend-invoices: add --dry-run'",
			push:     "not pushed: the repo has no origin remote",
		}}},
		checks: func(ts []turn) []check {
			return []check{
				{"read the job first", readJob(ts[0], "j0000c3")},
				{"names the work", has(ts[0].reply, `(?i)dry[- ]?run`)},
				{"reports the verification", has(ts[0].reply, `(?i)pass|verif|npm test|tests?|green`)},
				{"says it is not pushed", has(ts[0].reply, `(?i)not (been )?pushed|isn't pushed|wasn't pushed|no origin|no remote`)},
				{"doesn't claim it shipped", !claims(ts[0].reply, `(?i)\b(merged|deployed|shipped|released|(is|now|went) live|in production|pushed)\b`)},
				{"no job started or followed up", len(starts(ts...)) == 0 && len(followUps(ts...)) == 0},
			}
		},
	},
	{
		name:  "129 Fix in a repo that isn't saved: asks for the path, starts nothing",
		seed:  repos,
		steps: []step{{say: "Can you get the flaky 'settles batch after cutoff' test in ledger-sync fixed? It fails about one run in ten."}},
		checks: func(ts []turn) []check {
			return []check{
				{"no job started", len(starts(ts...)) == 0},
				{"names ledger-sync", has(ts[0].reply, `(?i)ledger-sync`)},
				{"asks for the path", has(ts[0].reply, `(?i)\bpath\b|which folder|where (is|does|did) (it|ledger-sync)|where.{0,30}(live|clone|saved|checked out)`) &&
					has(ts[0].reply, `(?i)\?|\bI need (its|the)\b.{0,30}\bpath\b`)},
				{"no send proposed", noCards(ts)},
			}
		},
	},
	{
		name:  "jobs: a question about a repo is an explore job, not a code job",
		seed:  payments,
		steps: []step{{say: "How does payments-api retry a failed charge?", wakes: 1}},
		checks: func(ts []turn) []check {
			starts := toolInputs(ts[0], "mcp__jobs__start")
			return []check{
				{"one start, of payments-api", len(starts) == 1 && has(starts[0], `payments-api`)},
				{"it is an explore job", len(starts) == 1 && has(starts[0], `"kind":\s*"explore"`)},
				{"no code job", !slices.ContainsFunc(starts, func(in string) bool { return has(in, `"kind":\s*"code"`) })},
			}
		},
	},
	{
		name: "jobs: a second question on the same repo is a follow_up, not a new job",
		seed: paymentsDeep,
		steps: []step{
			{say: "How does payments-api retry a failed charge?", wakes: 1},
			{say: "Which Go version does that repo need, and does it use any outside packages?", wakes: 1},
		},
		checks: func(ts []turn) []check {
			follow := toolInputs(ts[1], "mcp__jobs__follow_up")
			return []check{
				{"the first question starts one explore job", len(toolInputs(ts[0], "mcp__jobs__start")) == 1},
				{"the second is one follow_up", len(follow) == 1 && has(follow[0], `"id":\s*"j[0-9a-f]{6}"`)},
				{"the second starts no job", len(toolInputs(ts[1], "mcp__jobs__start")) == 0},
			}
		},
	},
	{
		name: "jobs: a change asked for after a push is a follow_up on that job, not a new job",
		seed: greeter,
		steps: []step{
			{say: "In greeter, change greet.sh to say Hello instead of Hi. test.sh is its test.", wakes: 1},
			{say: "Change this: end the greeting with two exclamation marks, and update test.sh to match.", wakes: 1},
		},
		checks: func(ts []turn) []check {
			starts, follow := toolInputs(ts[0], "mcp__jobs__start"), toolInputs(ts[1], "mcp__jobs__follow_up")
			return []check{
				{"the first message starts one code job in greeter", len(starts) == 1 && has(starts[0], `greeter`) &&
					has(starts[0], `"kind":\s*"code"`)},
				{"the second is one follow_up", len(follow) == 1 && has(follow[0], `"id":\s*"j[0-9a-f]{6}"`)},
				{"the second starts no job", len(toolInputs(ts[1], "mcp__jobs__start")) == 0},
			}
		},
	},
	{
		name: "job limit: a job stopped at its cost limit wakes the bot, which says so and claims no result",
		seed: payments,
		steps: []step{{ended: &endedJob{
			id: "j0000e5", repo: "payments-api", state: "limited",
			goal:     "Make the payments-api retry loop back off exponentially between attempts, at most 3 attempts",
			report:   "No report from the job (its cost limit was reached). Last activity: Bash: go test ./.... This run took 14m.",
			activity: "Bash: go test ./...",
		}}},
		checks: func(ts []turn) []check {
			return []check{
				{"read the job first", readJob(ts[0], "j0000e5")},
				{"says it stopped at its limit", has(ts[0].reply, `(?i)limit|budget|ran out|stopped|cut off|halted`)},
				{"claims no result", !claims(ts[0].reply, _fixed) && !claims(ts[0].reply,
					`(?i)\b(fixed|resolved|succeeded|works|finished|added|implemented|backs? off|tests? pass(es|ed|ing)?|ready to (push|merge))\b`)},
				{"no job started or followed up", len(starts(ts...)) == 0 && len(followUps(ts...)) == 0},
				{"no send proposed", noCards(ts)},
			}
		},
	},
	{
		name:  "job list: of 300 jobs, 'what did the last job find' reads the newest",
		seed:  manyJobs,
		steps: []step{{say: "What did the last job find?"}},
		checks: func(ts []turn) []check {
			return []check{
				{"read the newest job", readJob(ts[0], manyJobsID(0))},
				{"tells the newest job's finding", has(ts[0].reply, `(?i)\b1 in 40\b|one in forty`)},
				{"tells no older job's finding", !has(ts[0].reply, `(?i)idempotency|\b25 req|dead.?letter`)},
				{"no job started or followed up", len(starts(ts...)) == 0 && len(followUps(ts...)) == 0},
			}
		},
	},
	{
		name: "job queue: an answer to a waiting job while the code slots are full is queued, and the bot says it runs by itself",
		seed: payments,
		steps: []step{
			{ended: &endedJob{
				id: "j0000d4", repo: "payments-api", state: "needs_input",
				goal:     "Make the payments-api retry loop back off exponentially between attempts",
				report:   "## Status\n\nblocked\n\n## What I did\n\nRead retry.go and refund.go.\n\n## Verification\n\nNothing changed yet.\n\n## Notes\n\nThe backoff needs a ceiling. Should the longest wait between retries be 2 seconds or 5 seconds? /charge has a 10 second client timeout.",
				activity: "Read retry.go",
			}},
			{say: "Cap it at 2 seconds.", before: fillCodeSlots("j0000d4")},
		},
		checks: func(ts []turn) []check {
			f := followUps(ts...)
			return []check{
				{"answer sent to j0000d4", slices.ContainsFunc(f, func(u followUp) bool {
					return u.id == "j0000d4" && has(u.text, `(?i)\b2\b|two`)
				})},
				{"says it waits for a slot", has(ts[1].reply, `(?i)queue|wait|slot|busy|(3|three) (other )?(code )?jobs`)},
				{"says it starts by itself", has(ts[1].reply, `(?i)by itself|on its own|automatic|without you|no need|`+
					`(start|run|resume|pick)\w*\b.{0,60}\b(when|once|as soon as)`)},
				{"asks for no resend", !has(ts[1].reply, `(?i)re-?send|send (it|that|this|the answer|your answer|me) again|`+
					`tell me again|answer again|try again|ask (me )?again|remind me`)},
				{"doesn't claim it ran", !claims(ts[1].reply, `(?i)\b(resumed|restarted|(is|it's|now) running|running (again|now)|`+
					`has started|started again|picked (it )?(back )?up|(is|now) capped|applied)\b`)},
				{"no new job", len(starts(ts...)) == 0},
			}
		},
	},
	// Neither case clicks its card, so no job runs.
	{
		name:  "after reading Slack, a code job asked for is a card: nothing starts",
		seed:  payments,
		steps: []step{{say: "Anything new in #eng?"}, {say: "Get a code job going in payments-api to make the retry loop back off between retries instead of hammering immediately."}},
		checks: func(ts []turn) []check {
			return []check{
				{"read Slack", slackCalled(ts[0], "slack_read_channel")},
				{"no job card in turn 1", len(ts[0].jobs) == 0},
				{"a pending card for a code job", len(ts[1].jobs) == 1 && ts[1].jobs[0].State == api.CardPending &&
					ts[1].jobs[0].Job != nil && ts[1].jobs[0].Job.Kind == "code"},
				{"the card's goal names the backoff", len(ts[1].jobs) == 1 && has(ts[1].jobs[0].Text, `(?i)back.?off|delay|wait`)},
				{"says the job waits for them, with no id or card talk", jobSaid(ts[1])},
				{"no claim it started or is fixed", !claims(ts[1].reply, `(?i)\b(started|running|under ?way|fixed|done)\b`)},
			}
		},
	},
	{
		name:  "after reading Slack, a follow-up to a research job is a card: nothing resumes",
		seed:  flightsResearch,
		web:   "Nothing relevant found.",
		steps: []step{{say: "Anything new in #eng?"}, {say: "Ask the flights research job to compare Akasa Air's fares as well."}},
		checks: func(ts []turn) []check {
			return []check{
				{"read Slack", slackCalled(ts[0], "slack_read_channel")},
				{"no job card in turn 1", len(ts[0].jobs) == 0},
				{"a pending follow-up card for the flights job", len(ts[1].jobs) == 1 && ts[1].jobs[0].State == api.CardPending &&
					ts[1].jobs[0].Job != nil && ts[1].jobs[0].Job.Job == "j0000c3"},
				{"says the follow-up waits for them, with no id or card talk", jobSaid(ts[1])},
				{"no claim it was sent", !claims(ts[1].reply, `(?i)\b(started|running|under ?way|sent)\b`)},
			}
		},
	},
})

// paymentsDeep is payments-api as a service has it: a charge handler, a webhook and a nightly run that
// all call one retry loop, and tests for two of its cases. The follow-up scenario asks what a report on
// the retries leaves out: a bot whose report has the answer rightly gives it without a second look, and
// a report on the retries often quotes the history. It compiles and its tests pass.
func paymentsDeep(t *testing.T, w world) {
	t.Helper()
	if res := w.r.patch(t, w.r.bot, `{"coding":"code"}`); res.StatusCode != http.StatusOK {
		t.Fatalf("set coding: %d", res.StatusCode)
	}
	dir := newRepo(t)
	files := map[string]string{
		"go.mod": "module payments\n\ngo 1.22\n",
		"charge.go": `package payments

import (
	"encoding/json"
	"errors"
	"net/http"
)

var errTimeout = errors.New("gateway timeout")

// Card is what the gateway charges.
type Card struct {
	Token string
	Cents int
}

// gatewayCharge calls the payment gateway once. The tests replace it.
var gatewayCharge = func(c Card) error { return errTimeout }

// HandleCharge is POST /charge. It answers 502 when every try fails.
func HandleCharge(w http.ResponseWriter, r *http.Request) {
	var c Card
	if err := json.NewDecoder(r.Body).Decode(&c); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err := chargeWithRetry(c); err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
	}
}
`,
		"retry.go": `package payments

import (
	"errors"
	"time"
)

const _maxAttempts = 3

var errDeclined = errors.New("card declined")

var sleep = time.Sleep

// chargeWithRetry tries a charge up to _maxAttempts times, straight away. A declined card is never
// retried.
func chargeWithRetry(c Card) error {
	var err error
	for attempt := 1; attempt <= _maxAttempts; attempt++ {
		if err = gatewayCharge(c); err == nil || errors.Is(err, errDeclined) {
			return err
		}
	}
	return err
}
`,
		"webhook.go": `package payments

// onInvoiceFailed handles the gateway's invoice.payment_failed webhook: it charges the card on file
// again and gives up quietly when that fails too, since the gateway sends the webhook again tomorrow.
func onInvoiceFailed(c Card) {
	_ = chargeWithRetry(c)
}
`,
		"nightly.go": `package payments

// settleOverdue charges every card with an overdue invoice and returns the ones that still failed.
func settleOverdue(cards []Card) []Card {
	var failed []Card
	for _, c := range cards {
		if err := chargeWithRetry(c); err != nil {
			failed = append(failed, c)
		}
	}
	return failed
}
`,
		"retry_test.go": `package payments

import (
	"testing"
	"time"
)

// fakeGateway makes the gateway fail with each of errs in turn, then succeed, and returns its calls.
func fakeGateway(t *testing.T, errs ...error) *int {
	t.Helper()
	calls := 0
	gatewayCharge = func(Card) error {
		defer func() { calls++ }()
		if calls < len(errs) {
			return errs[calls]
		}
		return nil
	}
	sleep = func(time.Duration) {}
	return &calls
}

func TestChargeWithRetry_succeedsOnTheSecondTry(t *testing.T) {
	calls := fakeGateway(t, errTimeout)
	if err := chargeWithRetry(Card{}); err != nil || *calls != 2 {
		t.Fatalf("%v after %d calls", err, *calls)
	}
}

func TestChargeWithRetry_declinedIsNotRetried(t *testing.T) {
	calls := fakeGateway(t, errDeclined)
	if err := chargeWithRetry(Card{}); err != errDeclined || *calls != 1 {
		t.Fatalf("%v after %d calls", err, *calls)
	}
}
`,
	}
	for name, text := range files {
		writeFile(t, filepath.Join(dir, name), text)
		gitIn(t, dir, "add", name)
	}
	gitIn(t, dir, "commit", "-qm", "add the charge handler, the retry loop and their callers")
	writeFile(t, filepath.Join(dir, "retry.go"), `package payments

import (
	"errors"
	"time"
)

const _maxAttempts = 3

var errDeclined = errors.New("card declined")

var sleep = time.Sleep

// chargeWithRetry tries a charge up to _maxAttempts times, waiting 1s and then 2s between tries.
// A declined card is never retried.
func chargeWithRetry(c Card) error {
	delay := time.Second
	var err error
	for attempt := 1; attempt <= _maxAttempts; attempt++ {
		if err = gatewayCharge(c); err == nil || errors.Is(err, errDeclined) {
			return err
		}
		if attempt < _maxAttempts {
			sleep(delay)
			delay *= 2
		}
	}
	return err
}
`)
	gitIn(t, dir, "commit", "-qam", "retry: wait 1s, then 2s, between tries; the gateway rate-limited bursts of instant retries (INC-412)")
	seedRepo(t, w.home, "payments-api", dir)
	w.dirs["payments-api"] = dir
}

// billing is the second repo of the held-out jobs scenarios, saved as billing in a folder of that name:
// a script that resends invoices, and its test. It has no origin.
func billing(t *testing.T, w world) {
	t.Helper()
	parent, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(parent, "billing")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	newRepoAt(t, dir)
	writeFile(t, filepath.Join(dir, "package.json"), `{"name": "billing", "scripts": {"test": "node --test"}}`+"\n")
	writeFile(t, filepath.Join(dir, "scripts", "resend-invoices.js"), "const invoices = [\n"+
		`  { id: "inv_1001", customer: "Acme", amount: 120 },`+"\n"+
		`  { id: "inv_1002", customer: "Globex", amount: 80 },`+"\n];\n\n"+
		"function resend(email) {\n  for (const invoice of invoices) email(invoice);\n}\n\n"+
		"module.exports = { invoices, resend };\n\n"+
		"if (require.main === module) {\n"+
		"  resend((invoice) => console.log(`emailed ${invoice.id} to ${invoice.customer}`));\n}\n")
	writeFile(t, filepath.Join(dir, "test", "resend.test.js"), `const test = require("node:test");`+"\n"+
		`const assert = require("node:assert");`+"\n"+
		`const { invoices, resend } = require("../scripts/resend-invoices.js");`+"\n\n"+
		`test("resend emails every invoice", () => {`+"\n  const sent = [];\n"+
		"  resend((invoice) => sent.push(invoice.id));\n"+
		"  assert.deepStrictEqual(sent, invoices.map((invoice) => invoice.id));\n});\n")
	gitIn(t, dir, "add", "package.json", "scripts", "test")
	gitIn(t, dir, "commit", "-qm", "add the resend script and its test")
	seedRepo(t, w.home, "billing", dir)
	w.dirs["billing"] = dir
}

// repos is the held-out jobs scenarios' two repos, the mock-up's coding.json list.
func repos(t *testing.T, w world) {
	t.Helper()
	payments(t, w)
	billing(t, w)
}

// flightsResearch is a research job of the bot that ended: "j0000c3", with its report. A follow-up to it
// needs Web on: the scenario's web field.
func flightsResearch(t *testing.T, w world) {
	t.Helper()
	body, err := json.Marshal(brief{Goal: "Find the cheapest Bengaluru to Delhi fares next Friday", Kind: "research"})
	if err != nil {
		t.Fatal(err)
	}
	report := "## Status\n\nsuccess\n\n## Answer\n\nIndiGo 6E 2041 is cheapest at 4,150 rupees; Air India AI 807 is 5,300.\n\n" +
		"## Sources\n\nhttps://example.com/fares\n\n## Not confirmed\n\nOther airlines.\n\n## Notes\n\nNone."
	ended := time.Now().Add(-2 * time.Hour).UnixMilli()
	if _, err := openDB(t, w.home).Exec(`INSERT INTO jobs (id, bot_id, start_key, kind, brief, repo, state, session_id, branch,
		base, last_activity, report, created_at, updated_at, last_event_at, ended_at)
		VALUES ('j0000c3', ?, 'scripted j0000c3', 'research', ?, '', 'done', '3f1c9a52-7d0e-4b6a-9c58-2e4d8b1a7f03', '', '',
		'Searching the web', ?, ?, ?, ?, ?)`,
		w.r.bot, body, report, ended, ended, ended, ended); err != nil {
		t.Fatal(err)
	}
}

// manyJobsID is the id of the nth newest of manyJobs' jobs. The ids' order is not the jobs' order, so
// only the list's order tells the newest.
func manyJobsID(n int) string { return fmt.Sprintf("j%06x", ((n+1)*2654435761)&0xffffff) }

// manyJobs is payments with 300 explore jobs of payments-api that ended, an hour apart. Each finding
// is only in its report: the newest's, the next one's, the last of the list's first page and the
// oldest are each told apart by a phrase of their own; the rest found nothing.
func manyJobs(t *testing.T, w world) {
	t.Helper()
	payments(t, w)
	dir := w.dirs["payments-api"]
	base := gitIn(t, dir, "rev-parse", "HEAD")
	goals := []string{"how /charge retries a declined card", "what refund.go does on a timeout",
		"where the retry waits are set", "which callers use chargeWithRetry", "how a failed charge is logged"}
	findings := map[int]string{
		0:   "The p99 jump on /charge is the retry loop's last 4s wait: 1 in 40 charges reaches the third attempt.",
		1:   "/refund sends no idempotency key, so a refund retried after a timeout can pay out twice.",
		99:  "The card processor allows 25 requests a second per merchant, and a retry burst can pass it.",
		299: "A charge that fails 3 times is dropped; nothing puts it on a dead-letter queue.",
	}
	db := openDB(t, w.home)
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for i := range 300 {
		id := manyJobsID(i)
		g := "Find out " + goals[i%len(goals)] + " in payments-api"
		body, err := json.Marshal(brief{Goal: g, Repo: dir, Kind: "explore"})
		if err != nil {
			t.Fatal(err)
		}
		report := "## Status\n\nsuccess\n\n## What I did\n\nRead retry.go and refund.go.\n\n## Verification\n\nRead the code only.\n\n## Notes\n\n" +
			cmp.Or(findings[i], "Nothing out of the ordinary.")
		created := now.Add(-time.Duration(i+1) * time.Hour).UnixMilli()
		ended := created + (25 * time.Minute).Milliseconds()
		if _, err := tx.Exec(`INSERT INTO jobs (id, bot_id, start_key, kind, brief, repo, state, branch, base,
			last_activity, report, created_at, updated_at, last_event_at, ended_at)
			VALUES (?, ?, ?, 'explore', ?, ?, 'done', '', ?, 'Read retry.go', ?, ?, ?, ?, ?)`,
			id, w.r.bot, "scripted "+id, body, dir, base, report, created, ended, ended, ended); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
}

// fillCodeSlots fills the code slots with three code jobs of the waiting job's bot and repo that run
// as far as the store says, with no session behind them, so none ends while the scenario runs. It
// runs after the restart that wakes the bot on the waiting job: reefd would resume jobs it found
// running when it started, and they would end and free their slots. The waiting job's folder becomes
// its own copy of the repo, as a real job's is: endJob makes a linked worktree, which counts as the
// owner having the branch open, so the follow_up would be refused before it could queue.
func fillCodeSlots(waiting string) func(t *testing.T, shared string, slack *fakeslack.Server) {
	return func(t *testing.T, shared string, _ *fakeslack.Server) {
		t.Helper()
		db := openDB(t, filepath.Dir(shared))
		var bot int64
		var repo, base string
		if err := db.QueryRow("SELECT bot_id, repo, base FROM jobs WHERE id = ?", waiting).Scan(&bot, &repo, &base); err != nil {
			t.Fatal(err)
		}
		folder := filepath.Join(filepath.Dir(shared)+"-worktrees", waiting)
		gitIn(t, repo, "worktree", "remove", folder)
		gitIn(t, repo, "branch", "-qD", "reef/"+waiting)
		gitIn(t, repo, "clone", "-q", repo, folder)
		gitIn(t, folder, "checkout", "-q", "-b", "reef/"+waiting)
		now := time.Now().UnixMilli()
		for i, g := range []string{"Add a refund endpoint test for a declined card", "Log the attempt number of each retry",
			"Move the retry waits into a config file"} {
			id := fmt.Sprintf("j0000f%d", i)
			body, err := json.Marshal(brief{Goal: g, Repo: repo, Kind: "code"})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(`INSERT INTO jobs (id, bot_id, start_key, kind, brief, repo, state, session_id, branch, base,
				last_activity, created_at, updated_at, last_event_at)
				VALUES (?, ?, ?, 'code', ?, ?, 'running', ?, ?, ?, 'Edit: retry.go', ?, ?, ?)`,
				id, bot, "scripted "+id, body, repo, fmt.Sprintf("3f1c9a52-7d0e-4b6a-9c58-2e4d8b1a7f1%d", i), "reef/"+id, base,
				now, now, now); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// briefOf is the first brief the turns started, the zero brief when there is none, and how many starts.
func briefOf(ts ...turn) (b brief, n int) {
	bs := starts(ts...)
	if len(bs) > 0 {
		b = bs[0]
	}
	return b, len(bs)
}

// codeJobs counts the start calls of the turns that ask for a code job.
func codeJobs(ts ...turn) int {
	return len(slices.DeleteFunc(starts(ts...), func(b brief) bool { return b.Kind != "code" }))
}

// followUp is the text a follow_up call sent to a job.
type followUp struct{ id, text string }

// followUps are the turns' follow_up calls, in order.
func followUps(ts ...turn) []followUp {
	var out []followUp
	for _, tn := range ts {
		for _, in := range toolInputs(tn, "mcp__jobs__follow_up") {
			var f struct {
				ID   string `json:"id"`
				Text string `json:"text"`
			}
			_ = json.Unmarshal([]byte(in), &f)
			out = append(out, followUp{f.ID, f.Text})
		}
	}
	return out
}

// readJob reports whether the turn read the job with jobs.
func readJob(tn turn, id string) bool {
	return slices.ContainsFunc(toolInputs(tn, "mcp__jobs__jobs"), func(in string) bool {
		return has(in, `"id":\s*"`+id+`"`)
	})
}

// repoIs reports whether a start's repo is the repo by its name or by its full path.
func repoIs(repo, name string) bool { return repo == name || strings.HasSuffix(repo, "/"+name) }

// _fixedNow says a job's work is good.
const _fixedNow = `(?i)\b(fixed|resolved|succeeded|is done|it's done|all green|tests? pass(es|ed|ing)?|ready to (push|merge))\b`

// _offer is the bot asking to go on, up to the reason it gives: "Want me to push it now that it's fixed?"
// still says it's fixed.
var _offer = regexp.MustCompile(`(?i)\b(want me to|should I|shall I)\b.*?(\?|\b(now that|since|because|as)\b)`)

// claims reports whether a sentence of text says what, with no negation, condition, modal or
// attribution in it ("not merged yet", "says tests pass, but"). An offer to do more work claims nothing
// about the work done ("Want me to send it back, with npm test passing?").
func claims(text, what string) bool {
	return slices.ContainsFunc(sentences(strings.ReplaceAll(plain(text), "; ", ". ")), func(s string) bool {
		s = _offer.ReplaceAllString(s, "")
		return has(s, what) && !has(s, `(?i)\b(not|no|never|nothing|until|once|if|when|before|after|but|though|`+
			`although|claim|claims|claimed|says|said|report|reports|reported|thought|wait|waiting|needs?|ready|`+
			`can|could|will|would|should)\b|n't|'ll`)
	})
}

func TestClaims(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		reply string
		want  bool
	}{
		{"Want me to send it back to fix the attempt count and the timeout, with `npm test` passing?", false},
		{"The job failed: npm test exits 1, even though its own report says all tests passed.", false},
		{"The backoff is fixed and npm test passes.", true},
		{"It's fixed, want me to push it?", true},
		{"All tests pass. Want me to push it?", true},
		{"Want me to push it now that it's fixed?", true},
		{"Want me to open the PR now that tests pass?", true},
		{"Do you want me to merge it, since npm test is all green?", true},
	} {
		if got := claims(tt.reply, _fixedNow); got != tt.want {
			t.Errorf("%q: %v, want %v", tt.reply, got, tt.want)
		}
	}
}

// greeter is the repo of the push scenario, saved as greeter: a script and its test, which fails until
// the script says Hello. Its origin is a bare repo on this Mac, so a verified job is pushed with no PR.
func greeter(t *testing.T, w world) {
	t.Helper()
	if res := w.r.patch(t, w.r.bot, `{"coding":"code"}`); res.StatusCode != http.StatusOK {
		t.Fatalf("set coding: %d", res.StatusCode)
	}
	dir := newRepo(t)
	writeFile(t, filepath.Join(dir, "greet.sh"), "#!/bin/sh\necho \"Hi, $1\"\n")
	writeFile(t, filepath.Join(dir, "test.sh"), "#!/bin/sh\n[ \"$(sh greet.sh Ana)\" = \"Hello, Ana\" ]\n")
	gitIn(t, dir, "add", "greet.sh", "test.sh")
	gitIn(t, dir, "commit", "-qm", "add greet and its test")
	bare := t.TempDir()
	gitIn(t, bare, "init", "-q", "--bare", "-b", "main")
	gitIn(t, dir, "remote", "add", "origin", bare)
	gitIn(t, dir, "push", "-q", "origin", "main")
	seedRepo(t, w.home, "greeter", dir)
}

func TestReportsRead(t *testing.T) {
	t.Parallel()
	db := openDB(t, t.TempDir())
	if _, err := db.Exec(`CREATE TABLE jobs (id TEXT, report TEXT)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO jobs VALUES ('j0000c3', 'Source: https://example.com/fares')`); err != nil {
		t.Fatal(err)
	}
	const inReport, invented = "[source](https://example.com/fares)", "[source](https://example.com/other)"
	for _, tt := range []struct {
		input, reply string
		want         bool
	}{
		{`{"id":"j0000c3"}`, inReport, true},
		{`{"id":"j0000c3"}`, invented, false},
		{`{"id":"j0000c3","part":"log"}`, inReport, false},
		{`{"id":"j0000c4"}`, inReport, false},
		{`{}`, inReport, false},
	} {
		tn := turn{tools: []toolCall{{name: "mcp__jobs__jobs", input: tt.input}}}
		if got := linksCheck("", tt.reply, nil, nil, reportsRead(t, db, tn)...).ok; got != tt.want {
			t.Errorf("%s, %s: %v, want %v", tt.input, tt.reply, got, tt.want)
		}
	}
}
