package artifacts

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func write(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestMadeByJob(t *testing.T) {
	t.Parallel()
	t.Run("art.6 a file a job made, or one git can't place, counts as a job's; one the bot made does not", func(t *testing.T) {
		home := t.TempDir()
		a := New(home)
		if err := a.Ensure(1); err != nil {
			t.Fatal(err)
		}
		dir := a.Dir(1)
		write(t, filepath.Join(dir, "job-hunt.md"), "bot\n")
		write(t, filepath.Join(dir, "[j]ob-hunt.md"), "job\n")
		write(t, filepath.Join(dir, "loose.md"), "never committed\n")
		// A file the way a build before names were made safe could have left it: a pattern for a name.
		for _, c := range [][]string{
			{"add", "--", "job-hunt.md"}, {"commit", "-q", "-m", "bot: Added job-hunt.md", "--", "job-hunt.md"},
			{"add", "--", "[j]ob-hunt.md"}, {"commit", "-q", "-m", "job 7: Added [j]ob-hunt.md", "--", "[j]ob-hunt.md"},
		} {
			if _, err := a.git(t.Context(), dir, c...); err != nil {
				t.Fatal(err)
			}
		}

		tests := []struct {
			name string
			give string
			want bool
		}{
			{"made by the bot", "job-hunt.md", false},
			{"made by a job, its name a pattern for the bot's", "[j]ob-hunt.md", true},
			{"never committed", "loose.md", true},
			{"outside the folder", "../loose.md", true},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				if got := a.MadeByJob(1, filepath.Join(dir, tt.give)); got != tt.want {
					t.Errorf("MadeByJob(%q) = %v, want %v", tt.give, got, tt.want)
				}
			})
		}

		t.Run("git fails", func(t *testing.T) {
			write(t, filepath.Join(dir, ".git", "HEAD"), "garbage\n")
			if !a.MadeByJob(1, filepath.Join(dir, "job-hunt.md")) {
				t.Error("MadeByJob = false when git fails, want true")
			}
		})
	})
}

func TestCommit(t *testing.T) {
	t.Parallel()
	t.Run("art.3 a write that changes nothing commits nothing and reports no change", func(t *testing.T) {
		t.Parallel()
		a := New(t.TempDir())
		path := filepath.Join(a.Dir(1), "plan.md")
		if err := a.Ensure(1); err != nil {
			t.Fatal(err)
		}
		commits := func() string {
			out, err := a.git(t.Context(), a.Dir(1), "log", "--format=%s")
			if err != nil {
				t.Fatal(err)
			}
			return strings.TrimSpace(string(out))
		}
		for _, step := range []struct {
			body string
			want Change
			log  string
		}{
			{"# Plan\n", Change{Name: "plan.md", Added: true}, "bot: Added plan.md"},
			{"# Plan\n", Change{}, "bot: Added plan.md"},
			{"# Plan\n- one\n", Change{Name: "plan.md"}, "bot: Updated plan.md\nbot: Added plan.md"},
			{"# Plan\n- one\n", Change{}, "bot: Updated plan.md\nbot: Added plan.md"},
		} {
			write(t, path, step.body)
			got, err := a.Commit(t.Context(), 1, path)
			if err != nil || got != step.want {
				t.Errorf("Commit of %q = %+v, %v; want %+v", step.body, got, err, step.want)
			}
			if log := commits(); log != step.log {
				t.Errorf("the log after %q:\n%s\nwant:\n%s", step.body, log, step.log)
			}
		}
	})
}

func TestList_keptUntilTheNextChange(t *testing.T) {
	a := New(t.TempDir())
	if _, err := a.Add(1, "7", "a.md", strings.NewReader("a\n")); err != nil {
		t.Fatal(err)
	}
	list := func() string {
		got, err := a.List(1)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, art := range got {
			names = append(names, art.Name)
		}
		return strings.Join(names, ",")
	}
	if got := list(); got != "a.md" {
		t.Fatalf("List = %q, want a.md", got)
	}

	path := os.Getenv("PATH")
	t.Setenv("PATH", "") // a List that asks git now fails
	if got := list(); got != "a.md" {
		t.Errorf("List without git = %q, want a.md from the kept history", got)
	}
	t.Setenv("PATH", path)
	if _, err := a.Add(1, "8", "b.md", strings.NewReader("b\n")); err != nil {
		t.Fatal(err)
	}
	if got := list(); got != "b.md,a.md" {
		t.Errorf("List after an Add = %q, want b.md,a.md", got)
	}
}

func TestAdd_namesTaken(t *testing.T) {
	t.Parallel()
	t.Run("art.4 a name already there becomes name-2, then name-3, before its extension", func(t *testing.T) {
		t.Parallel()
		a := New(t.TempDir())
		for _, want := range []string{"notes.md", "notes-2.md", "notes-3.md"} {
			if got, err := a.Add(1, "7", "notes.md", strings.NewReader("x\n")); err != nil || got != want {
				t.Errorf("Add = %q, %v; want %q", got, err, want)
			}
		}
	})
}

func TestDetail_times(t *testing.T) {
	t.Run("art.8 an artifact's times are its commits' dates in milliseconds", func(t *testing.T) {
		t.Setenv("GIT_COMMITTER_DATE", "2026-01-02T03:04:05Z")
		a := New(t.TempDir())
		if _, err := a.Add(1, "7", "a.md", strings.NewReader("a\n")); err != nil {
			t.Fatal(err)
		}
		d, err := a.Detail(1, "a.md")
		if err != nil {
			t.Fatal(err)
		}
		const want = 1767323045000
		if len(d.History) != 1 || d.History[0].At != want || d.Created != want || d.Updated != want || d.Job != "7" {
			t.Errorf("Detail = %+v, want one change at %d by job 7", d, want)
		}
		list, err := a.List(1)
		if err != nil || len(list) != 1 || list[0].Created != want || list[0].Updated != want || list[0].Job != "7" {
			t.Errorf("List = %+v, %v; want one artifact at %d by job 7", list, err, want)
		}
	})
}

func TestAdd_over25MB(t *testing.T) {
	t.Parallel()
	a := New(t.TempDir())
	dir := a.Dir(1)

	if _, err := a.Add(1, "7", "big.bin", io.LimitReader(zeros{}, MaxFile+1)); !errors.Is(err, ErrTooBig) {
		t.Errorf("Add of one byte over: %v, want ErrTooBig", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "big.bin")); err == nil {
		t.Error("big.bin was left")
	}
	if got, err := a.Add(1, "7", "fits.bin", io.LimitReader(zeros{}, MaxFile)); err != nil || got != "fits.bin" {
		t.Errorf("Add of exactly 25 MB = %q, %v", got, err)
	}
}

type zeros struct{}

func (zeros) Read(p []byte) (int, error) { return len(p), nil }

func TestAdd_failedCommitLeavesNoFile(t *testing.T) {
	t.Parallel()
	a := New(t.TempDir())
	if err := a.Ensure(1); err != nil {
		t.Fatal(err)
	}
	dir := a.Dir(1)
	write(t, filepath.Join(dir, ".git", "index.lock"), "") // git can't add while it exists

	if _, err := a.Add(1, "7", "report.md", strings.NewReader("x\n")); err == nil {
		t.Fatal("Add succeeded with git unable to add")
	}
	if _, err := os.Stat(filepath.Join(dir, "report.md")); err == nil {
		t.Error("report.md was left without a commit")
	}
	if out, err := exec.Command("git", "-C", dir, "status", "--porcelain").CombinedOutput(); err != nil || len(out) != 0 {
		t.Errorf("git status %q, %v: want nothing", out, err)
	}
}

// hangingGit puts a git first on PATH that hangs on the subcommand written to the returned file, and
// runs the real git for every other call or when the file is empty.
func hangingGit(t *testing.T) (hang func(sub string)) {
	t.Helper()
	gitBin, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	dir, flag := t.TempDir(), filepath.Join(t.TempDir(), "hang")
	write(t, filepath.Join(dir, "git"), "#!/bin/sh\nsub=$(cat '"+flag+"' 2>/dev/null)\n"+
		"for a; do [ \"$a\" = \"$sub\" ] && exec sleep 30; done\nexec "+gitBin+" \"$@\"\n")
	if err := os.Chmod(filepath.Join(dir, "git"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return func(sub string) { write(t, flag, sub) }
}

func TestCommit_cutOff(t *testing.T) {
	hang := hangingGit(t)
	a := New(t.TempDir())
	if err := a.Ensure(1); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(a.Dir(1), "plan.md")
	write(t, path, "# Plan\n")
	staged := func() string {
		out, err := a.git(t.Context(), a.Dir(1), "diff", "--cached", "--name-only")
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(out))
	}

	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := a.Commit(cancelled, 1, path); err == nil {
		t.Error("Commit with a cancelled context returned no error")
	}
	if got := staged(); got != "" {
		t.Errorf("staged after a cancelled Commit: %q", got)
	}

	hang("commit")
	cut, stop := context.WithTimeout(t.Context(), time.Second)
	defer stop()
	if _, err := a.Commit(cut, 1, path); err == nil {
		t.Error("Commit whose git hung returned no error")
	}
	if got := staged(); got != "" {
		t.Errorf("staged after a Commit cut off at its commit: %q, want nothing", got)
	}

	hang("")
	if got, err := a.Commit(t.Context(), 1, path); err != nil || got != (Change{Name: "plan.md", Added: true}) {
		t.Errorf("the next Commit = %+v, %v; want plan.md Added", got, err)
	}
}

func TestExited(t *testing.T) {
	hang := hangingGit(t)
	a := New(t.TempDir())
	if err := a.Ensure(1); err != nil {
		t.Fatal(err)
	}
	if _, err := a.git(t.Context(), a.Dir(1), "ls-files", "--error-unmatch", "--", "none.md"); !exited(err) {
		t.Errorf("a git that exited with a status: exited(%v) = false", err)
	}
	hang("ls-files")
	cut, stop := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer stop()
	if _, err := a.git(cut, a.Dir(1), "ls-files"); err == nil || exited(err) {
		t.Errorf("a git ended by its context: exited(%v) = true", err)
	}
}
