package e2e

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"reefbot/internal/fakeapi"
)

// _evalSpend is what this go test has spent on eval runs. homes is what each home is counted for: a
// restarted reefd keeps its home's costs.
var _evalSpend = struct {
	sync.Mutex
	total float64
	homes map[string]float64
}{homes: map[string]float64{}}

// meterEval is make eval's spending cap: it refuses a reefd once this go test has spent
// REEF_EVAL_LEFT dollars, and adds what home's runs and jobs cost to REEF_EVAL_LEDGER. Call it before
// registering the cleanup that stops reefd, so that its own cleanup reads a stopped reefd's database.
func meterEval(t *testing.T, home string) {
	t.Helper()
	if os.Getenv("REEF_EVAL_LEFT") == "" {
		return
	}
	if err := evalCapped(t.Name()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		var usd float64
		err := openDB(t, home).QueryRow(`SELECT (SELECT COALESCE(sum(usd), 0) FROM runs) +
			(SELECT COALESCE(sum(usd + verifier_usd), 0) FROM jobs)`).Scan(&usd)
		if err == nil {
			err = countEval(t.Name(), home, usd)
		}
		if err != nil {
			t.Errorf("eval spend: %v", err)
		}
	})
}

// evalCapped is why test must not start, nil when it may. It adds a refused test to
// REEF_EVAL_OUT/capped, for scripts/eval-spend trim.
func evalCapped(test string) error {
	left, err := strconv.ParseFloat(os.Getenv("REEF_EVAL_LEFT"), 64)
	if err != nil {
		return fmt.Errorf("REEF_EVAL_LEFT: %w", err)
	}
	_evalSpend.Lock()
	defer _evalSpend.Unlock()
	if _evalSpend.total < left {
		return nil
	}
	if err := appendLine(filepath.Join(os.Getenv("REEF_EVAL_OUT"), "capped"), test); err != nil {
		return err
	}
	return fmt.Errorf("the eval spending cap is reached: this make eval spent $%.2f and had $%.2f left; "+
		"stop and ask the owner", _evalSpend.total, left)
}

// countEval adds what home has cost beyond what is already counted for it, to the ledger and to
// REEF_EVAL_OUT/spent.tsv, for scripts/eval-gate record.
func countEval(test, home string, usd float64) error {
	_evalSpend.Lock()
	defer _evalSpend.Unlock()
	spent := usd - _evalSpend.homes[home]
	if spent <= 0 {
		return nil
	}
	_evalSpend.total += spent
	_evalSpend.homes[home] = usd
	if err := appendLine(filepath.Join(os.Getenv("REEF_EVAL_OUT"), "spent.tsv"), fmt.Sprintf("%s\t%.6f", test, spent)); err != nil {
		return err
	}
	return appendLine(os.Getenv("REEF_EVAL_LEDGER"), fmt.Sprintf("%s\t%s\t%.6f\t%s",
		os.Getenv("REEF_EVAL_BRANCH"), time.Now().UTC().Format(time.RFC3339), spent, test))
}

func appendLine(path, line string) error {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(f, line)
	return errors.Join(err, f.Close())
}

// Not parallel: it sets the environment make eval gives go test.
func TestEvalSpend(t *testing.T) {
	out := t.TempDir()
	ledger := filepath.Join(out, "ledger.tsv")
	t.Setenv("REEF_EVAL_LEFT", "1")
	t.Setenv("REEF_EVAL_OUT", out)
	t.Setenv("REEF_EVAL_LEDGER", ledger)
	t.Setenv("REEF_EVAL_BRANCH", "fix/x")
	_evalSpend.total = 0

	t.Run("a run of two reefd lives on one home", func(t *testing.T) {
		home, fake := t.TempDir(), fakeapi.New(t)
		// The fake's env with a nil fake, so start meters this reefd as one on the real model.
		r := start(t, home, nil, fake.Env()...)
		if _, err := openDB(t, home).Exec(`INSERT INTO runs (bot_id, started_at, ended_at, usd)
			VALUES (?, 1, 2, 0.25)`, r.bot); err != nil {
			t.Fatal(err)
		}
		r.quit(t)
		r = start(t, home, nil, fake.Env()...)
		seedJobs(t, home, r.bot, 1)
		if _, err := openDB(t, home).Exec(`UPDATE jobs SET usd = 0.5, verifier_usd = 0.375`); err != nil {
			t.Fatal(err)
		}
	})

	got, err := os.ReadFile(ledger)
	if err != nil {
		t.Fatal(err)
	}
	want := `^fix/x\t\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ\t1\.125000\tTestEvalSpend/a_run_of_two_reefd_lives_on_one_home\n$`
	if !regexp.MustCompile(want).Match(got) {
		t.Errorf("ledger %q, want %s", got, want)
	}
	if spent, err := os.ReadFile(filepath.Join(out, "spent.tsv")); string(spent) != "TestEvalSpend/a_run_of_two_reefd_lives_on_one_home\t1.125000\n" {
		t.Errorf("spent.tsv %q %v", spent, err)
	}
	if err := evalCapped("TestEvalSpend/next"); err == nil {
		t.Error("a run after the cap was reached may start")
	}
	if capped, err := os.ReadFile(filepath.Join(out, "capped")); string(capped) != "TestEvalSpend/next\n" {
		t.Errorf("capped %q %v, want the refused test", capped, err)
	}
}

func TestEvalSpendLongLedger(t *testing.T) {
	t.Parallel()
	repo := t.TempDir()
	script := filepath.Join(repo, "scripts", "eval-spend")
	src, err := os.ReadFile("../../scripts/eval-spend")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Dir(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(script, src, 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "init", "-q")
	// More branch names than a pipe holds: a lookup that stops reading at fix/x breaks the pipe.
	ledger := "fix/x\t2026-01-02T03:04:05Z\t10.000000\tTestA\n" +
		strings.Repeat("fix/another-branch-with-a-long-name\t2026-01-02T03:04:05Z\t0.001000\tTestB\n", 5000)
	if err := os.WriteFile(filepath.Join(repo, ".git", "reef-eval-spend.tsv"), []byte(ledger), 0o644); err != nil {
		t.Fatal(err)
	}

	cmd := exec.CommandContext(t.Context(), "bash", script)
	cmd.Env = append(os.Environ(), "EVAL_BRANCH=fix/x", "EVAL_CAP=")
	got, err := cmd.CombinedOutput()
	if want := "fix/x: $10.00 of $30 spent\n"; err != nil || string(got) != want {
		t.Errorf("eval-spend %q %v, want %q", got, err, want)
	}
}
