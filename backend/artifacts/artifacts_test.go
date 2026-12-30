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

func TestAdd_inPlace(t *testing.T) {
	t.Parallel()
	t.Run("art.21 a name already there is updated in place: one file, a new version in its History", func(t *testing.T) {
		t.Parallel()
		a := New(t.TempDir())
		for _, step := range []struct{ job, body string }{{"7", "one\n"}, {"8", "two\n"}} {
			if got, err := a.Add(1, step.job, "notes.md", strings.NewReader(step.body)); err != nil || got != "notes.md" {
				t.Fatalf("Add = %q, %v; want notes.md", got, err)
			}
		}
		if got := visible(t, a.Dir(1)); got != "notes.md" {
			t.Errorf("files = %q, want notes.md", got)
		}
		if got := string(must(os.ReadFile(filepath.Join(a.Dir(1), "notes.md")))); got != "two\n" {
			t.Errorf("notes.md = %q, want two", got)
		}
		if got, want := subjects(t, a), "job 8: Updated notes.md\njob 7: Added notes.md"; got != want {
			t.Errorf("log:\n%s\nwant:\n%s", got, want)
		}
		d, err := a.Detail(1, "notes.md")
		if err != nil || len(d.History) != 2 {
			t.Errorf("Detail = %+v, %v; want 2 versions", d, err)
		}
	})

	t.Run("art.20 the same bytes added again are one file and one commit", func(t *testing.T) {
		t.Parallel()
		a := New(t.TempDir())
		for range 2 {
			if got, err := a.Add(1, "7", "report.md", strings.NewReader("same\n")); err != nil || got != "report.md" {
				t.Fatalf("Add = %q, %v; want report.md", got, err)
			}
		}
		if got := visible(t, a.Dir(1)); got != "report.md" {
			t.Errorf("files = %q, want report.md", got)
		}
		if got, want := subjects(t, a), "job 7: Added report.md"; got != want {
			t.Errorf("log:\n%s\nwant:\n%s", got, want)
		}
		if entries := must(os.ReadDir(a.Dir(1))); len(entries) != 2 { // .git and the file
			t.Errorf("the folder holds %d entries, want .git and report.md only", len(entries))
		}
	})
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

// visible is the names of the folder's files, without the dotfiles, comma-joined.
func visible(t *testing.T, dir string) string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		if !hidden(e.Name()) {
			names = append(names, e.Name())
		}
	}
	return strings.Join(names, ",")
}

// subjects is the folder's commit subjects, newest first, one a line.
func subjects(t *testing.T, a *Artifacts) string {
	t.Helper()
	out, err := a.git(t.Context(), a.Dir(1), "log", "--format=%s")
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(out))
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

func TestAdd_failedCommitKeepsFile(t *testing.T) {
	t.Parallel()
	t.Run("art.22 a file whose commit fails stays in the folder, and the error says it isn't in History", func(t *testing.T) {
		t.Parallel()
		a := New(t.TempDir())
		if err := a.Ensure(1); err != nil {
			t.Fatal(err)
		}
		dir := a.Dir(1)
		write(t, filepath.Join(dir, ".git", "index.lock"), "") // git can't add while it exists

		got, err := a.Add(1, "7", "report.md", strings.NewReader("x\n"))
		if !errors.Is(err, ErrNotCommitted) || got != "report.md" {
			t.Fatalf("Add = %q, %v; want report.md and ErrNotCommitted", got, err)
		}
		if body, err := os.ReadFile(filepath.Join(dir, "report.md")); err != nil || string(body) != "x\n" {
			t.Errorf("report.md = %q, %v; want it left with its content", body, err)
		}
		if got := visible(t, dir); got != "report.md" {
			t.Errorf("files = %q, want report.md only", got)
		}
	})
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

func TestMadeByJob_sinceRemoval(t *testing.T) {
	t.Parallel()
	t.Run("art.18 a file counts as a job's when a job committed it since it was last deleted, or its file differs from its commit", func(t *testing.T) {
		t.Parallel()
		botWrites := func(t *testing.T, a *Artifacts, name, body string) string {
			t.Helper()
			path := filepath.Join(a.Dir(1), name)
			if err := a.Ensure(1); err != nil {
				t.Fatal(err)
			}
			write(t, path, body)
			if _, err := a.Commit(t.Context(), 1, path); err != nil {
				t.Fatal(err)
			}
			return path
		}
		t.Run("the bot's file the owner removed in Finder and a job made again", func(t *testing.T) {
			t.Parallel()
			a := New(t.TempDir())
			path := botWrites(t, a, "x.md", "bot\n")
			if a.MadeByJob(1, path) {
				t.Error("MadeByJob of the bot's file = true, want false")
			}
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if _, err := a.Add(1, "7", "x.md", strings.NewReader("job\n")); err != nil {
				t.Fatal(err)
			}
			if !a.MadeByJob(1, path) {
				t.Error("MadeByJob after a job made it again = false, want true")
			}
		})
		t.Run("the bot edits a job's file", func(t *testing.T) {
			t.Parallel()
			a := New(t.TempDir())
			if _, err := a.Add(1, "7", "x.md", strings.NewReader("job\n")); err != nil {
				t.Fatal(err)
			}
			path := botWrites(t, a, "x.md", "edited\n")
			if !a.MadeByJob(1, path) {
				t.Error("MadeByJob after the bot's edit = false, want true")
			}
		})
		t.Run("the working file of a bot's file differs from its commit", func(t *testing.T) {
			t.Parallel()
			a := New(t.TempDir())
			path := botWrites(t, a, "x.md", "bot\n")
			write(t, path, "changed by hand\n")
			if !a.MadeByJob(1, path) {
				t.Error("MadeByJob of a dirty file = false, want true")
			}
		})
		t.Run("a job's file the owner deleted and the bot wrote again", func(t *testing.T) {
			t.Parallel()
			a := New(t.TempDir())
			if _, err := a.Add(1, "7", "x.md", strings.NewReader("job\n")); err != nil {
				t.Fatal(err)
			}
			if err := a.Delete(1, "x.md"); err != nil {
				t.Fatal(err)
			}
			path := botWrites(t, a, "x.md", "bot\n")
			if a.MadeByJob(1, path) {
				t.Error("MadeByJob after a delete and the bot's write = true, want false")
			}
			list, err := a.List(1)
			if err != nil || len(list) != 1 || list[0].Job != "" {
				t.Errorf("List = %+v, %v; want one artifact with no job", list, err)
			}
		})
		t.Run("a job's file whose commit failed, which the bot then wrote and committed", func(t *testing.T) {
			t.Parallel()
			a := New(t.TempDir())
			if err := a.Ensure(1); err != nil {
				t.Fatal(err)
			}
			lock := filepath.Join(a.Dir(1), ".git", "index.lock")
			write(t, lock, "")
			if _, err := a.Add(1, "7", "x.md", strings.NewReader("job\n")); !errors.Is(err, ErrNotCommitted) {
				t.Fatalf("Add = %v, want ErrNotCommitted", err)
			}
			if err := os.Remove(lock); err != nil {
				t.Fatal(err)
			}
			path := botWrites(t, a, "x.md", "edited\n")
			if !a.MadeByJob(1, path) {
				t.Error("MadeByJob after the bot's commit over the job's file = false, want true")
			}
			if err := a.Delete(1, "x.md"); err != nil {
				t.Fatal(err)
			}
			path = botWrites(t, a, "x.md", "bot\n")
			if a.MadeByJob(1, path) {
				t.Error("MadeByJob after a delete and the bot's write = true, want false")
			}
		})
	})
}

func TestCommit_otherCase(t *testing.T) {
	t.Parallel()
	t.Run("art.19 a write through another case of an artifact's name is committed under its own name", func(t *testing.T) {
		t.Parallel()
		a := New(t.TempDir())
		dir := a.Dir(1)
		if err := a.Ensure(1); err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(dir, "report.md"), "one\n")
		if _, err := a.Commit(t.Context(), 1, filepath.Join(dir, "report.md")); err != nil {
			t.Fatal(err)
		}
		_, err := os.Stat(filepath.Join(dir, "REPORT.md"))
		insensitive := err == nil // the volume names the same file for both cases
		want := Change{Name: "REPORT.md", Added: true}
		if insensitive {
			want = Change{Name: "report.md"}
		}

		write(t, filepath.Join(dir, "REPORT.md"), "two\n")
		got, err := a.Commit(t.Context(), 1, filepath.Join(dir, "REPORT.md"))
		if err != nil || got != want {
			t.Errorf("Commit through REPORT.md = %+v, %v; want %+v", got, err, want)
		}
		if out, err := exec.Command("git", "-C", dir, "status", "--porcelain").CombinedOutput(); err != nil || len(out) != 0 {
			t.Errorf("git status %q, %v: want nothing", out, err)
		}

		name, err := a.Add(1, "7", "REPORT.md", strings.NewReader("three\n"))
		if err != nil || name != want.Name {
			t.Errorf("Add of REPORT.md = %q, %v; want %q", name, err, want.Name)
		}
		if insensitive && visible(t, dir) != "report.md" {
			t.Errorf("files = %q, want report.md only", visible(t, dir))
		}
	})
}

func TestDelete(t *testing.T) {
	t.Parallel()
	t.Run("art.25 a delete removes the file with a commit; a name made again has only the versions that hold it", func(t *testing.T) {
		t.Parallel()
		a := New(t.TempDir())
		dir := a.Dir(1)
		if _, err := a.Add(1, "7", "x.md", strings.NewReader("old\n")); err != nil {
			t.Fatal(err)
		}
		before, err := a.Detail(1, "x.md")
		if err != nil || len(before.History) != 1 {
			t.Fatalf("Detail = %+v, %v", before, err)
		}
		oldVersion := before.History[0].Version

		if err := a.Delete(1, "x.md"); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(dir, "x.md")); err == nil {
			t.Error("x.md is still there")
		}
		if got, want := subjects(t, a), "owner: Removed x.md\njob 7: Added x.md"; got != want {
			t.Errorf("log:\n%s\nwant:\n%s", got, want)
		}
		if _, err := a.Detail(1, "x.md"); !errors.Is(err, ErrNoArtifact) {
			t.Errorf("Detail after the delete: %v, want ErrNoArtifact", err)
		}

		path := filepath.Join(dir, "x.md")
		write(t, path, "new\n")
		if _, err := a.Commit(t.Context(), 1, path); err != nil {
			t.Fatal(err)
		}
		d, err := a.Detail(1, "x.md")
		if err != nil || len(d.History) != 1 || d.History[0].Change != "Added x.md" || d.Job != "" {
			t.Errorf("Detail after making it again = %+v, %v; want one version, Added x.md, no job", d, err)
		}
		if _, err := a.Content(1, "x.md", oldVersion); !errors.Is(err, ErrNoArtifact) {
			t.Errorf("Content of the version before the delete: %v, want ErrNoArtifact", err)
		}
		if body, err := a.Content(1, "x.md", d.History[0].Version); err != nil || string(body) != "new\n" {
			t.Errorf("Content of the new version = %q, %v; want new", body, err)
		}

		if err := a.Delete(1, "none.md"); !errors.Is(err, ErrNoArtifact) {
			t.Errorf("Delete of an unknown name: %v, want ErrNoArtifact", err)
		}
		write(t, filepath.Join(dir, "loose.md"), "never committed\n")
		if err := a.Delete(1, "loose.md"); err != nil {
			t.Errorf("Delete of an uncommitted file: %v", err)
		}
		if got := visible(t, dir); got != "x.md" {
			t.Errorf("files = %q, want x.md only", got)
		}
		if got, want := subjects(t, a), "bot: Added x.md\nowner: Removed x.md\njob 7: Added x.md"; got != want {
			t.Errorf("log:\n%s\nwant:\n%s", got, want)
		}
	})
}

func TestPeek(t *testing.T) {
	for _, c := range []struct{ name, file, body, want string }{
		{"art.31 a short file whole", "a.md", "# A\r\n\r\none\r\n", "# A\r\n\r\none"},
		{"art.31 a long file ends at a whole line", "a.csv", strings.Repeat("Lima,410\n", 500), strings.TrimSpace(strings.Repeat("Lima,410\n", 227))},
		{"art.31 a line cut inside a character drops what is left of it", "a.csv", strings.Repeat("▇", 1000), strings.Repeat("▇", 682)},
		{"art.31 a plain text file", "a.TXT", "plain\nwords\n", "plain\nwords"},
		{"art.31 none for a kind with nothing to draw from text", "a.html", "<p>page</p>\n", ""},
		{"art.31 none for a text file that is no text", "a.txt", "PK\x03\x04\x00", ""},
		{"art.31 none for a file that is no text", "a.csv", "PK\x03\x04\x00", ""},
		{"art.31 none for bytes that are no characters", "a.md", "ab\xff\xfecd", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			a := New(t.TempDir())
			if _, err := a.Add(1, "7", c.file, strings.NewReader(c.body)); err != nil {
				t.Fatal(err)
			}
			if got := a.Peek(1, c.file); got != c.want {
				t.Errorf("Peek = %q, want %q", got, c.want)
			}
		})
	}
	t.Run("art.31 none for a link out of the folder", func(t *testing.T) {
		a := New(t.TempDir())
		if err := a.Ensure(1); err != nil {
			t.Fatal(err)
		}
		out := filepath.Join(t.TempDir(), "secret")
		if err := os.WriteFile(out, []byte("secret"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(out, filepath.Join(a.Dir(1), "a.md")); err != nil {
			t.Fatal(err)
		}
		if got := a.Peek(1, "a.md"); got != "" {
			t.Errorf("Peek = %q, want none", got)
		}
	})
}

func TestAdd_overEdit(t *testing.T) {
	t.Parallel()
	add := func(t *testing.T, a *Artifacts, job, name, body string) error {
		t.Helper()
		_, err := a.Add(1, job, name, strings.NewReader(body))
		return err
	}
	// history is each change of name, newest first, as "<words>: <content>".
	history := func(t *testing.T, a *Artifacts, name string) string {
		t.Helper()
		d, err := a.Detail(1, name)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, v := range d.History {
			body, err := a.Content(1, name, v.Version)
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, v.Change+": "+string(body))
		}
		return strings.Join(out, "")
	}

	t.Run("art.40 the owner's edit, and a file they made, are committed before a job replaces them", func(t *testing.T) {
		t.Parallel()
		a := New(t.TempDir())
		if err := add(t, a, "7", "notes.md", "first\n"); err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(a.Dir(1), "notes.md"), "edited\n")
		write(t, filepath.Join(a.Dir(1), "mine.md"), "by hand\n")
		for _, name := range []string{"notes.md", "mine.md"} {
			if err := add(t, a, "8", name, "second\n"); err != nil {
				t.Fatal(err)
			}
			if got := string(must(a.Content(1, name, ""))); got != "second\n" {
				t.Errorf("%s = %q, want the job's", name, got)
			}
		}
		if got, want := history(t, a, "notes.md"), "Updated notes.md: second\nYou updated notes.md: edited\n"+
			"Added notes.md: first\n"; got != want {
			t.Errorf("notes.md's History:\n%s\nwant:\n%s", got, want)
		}
		if got, want := history(t, a, "mine.md"), "Updated mine.md: second\nYou added mine.md: by hand\n"; got != want {
			t.Errorf("mine.md's History:\n%s\nwant:\n%s", got, want)
		}
	})

	t.Run("art.40 a job's file whose commit failed is committed as no edit of the owner's", func(t *testing.T) {
		t.Parallel()
		a := New(t.TempDir())
		if err := a.Ensure(1); err != nil {
			t.Fatal(err)
		}
		lock := filepath.Join(a.Dir(1), ".git", "index.lock")
		write(t, lock, "")
		if err := add(t, a, "7", "report.md", "one\n"); !errors.Is(err, ErrNotCommitted) {
			t.Fatalf("Add = %v, want ErrNotCommitted", err)
		}
		if err := os.Remove(lock); err != nil {
			t.Fatal(err)
		}
		if err := add(t, a, "8", "report.md", "two\n"); err != nil {
			t.Fatal(err)
		}
		if got, want := history(t, a, "report.md"), "Updated report.md: two\nAdded report.md: one\n"; got != want {
			t.Errorf("History:\n%s\nwant:\n%s", got, want)
		}
	})

	t.Run("art.18 the same bytes again, after a job was cut off before its commit or its commit failed, are the job's", func(t *testing.T) {
		t.Parallel()
		for _, failed := range []bool{false, true} {
			a := New(t.TempDir())
			if err := a.Ensure(1); err != nil {
				t.Fatal(err)
			}
			path, lock := filepath.Join(a.Dir(1), "report.md"), filepath.Join(a.Dir(1), ".git", "index.lock")
			if failed {
				write(t, lock, "")
				if err := add(t, a, "7", "report.md", "one\n"); !errors.Is(err, ErrNotCommitted) {
					t.Fatalf("Add = %v, want ErrNotCommitted", err)
				}
				if err := os.Remove(lock); err != nil {
					t.Fatal(err)
				}
			} else {
				write(t, path, "one\n")
			}
			if err := add(t, a, "8", "report.md", "one\n"); err != nil {
				t.Fatal(err)
			}
			if got, want := history(t, a, "report.md"), "Added report.md: one\n"; got != want {
				t.Errorf("commit failed %v: History %q, want %q", failed, got, want)
			}
			if !a.MadeByJob(1, path) {
				t.Errorf("commit failed %v: the file no longer counts as a job's", failed)
			}
		}
	})

	t.Run("art.40 when the edit can't be committed the owner's file stays", func(t *testing.T) {
		t.Parallel()
		a := New(t.TempDir())
		if err := add(t, a, "7", "notes.md", "first\n"); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(a.Dir(1), "notes.md")
		write(t, path, "edited\n")
		write(t, filepath.Join(a.Dir(1), ".git", "index.lock"), "")

		err := add(t, a, "8", "notes.md", "second\n")
		if err == nil || errors.Is(err, ErrNotCommitted) {
			t.Errorf("Add = %v, want a failure that isn't ErrNotCommitted", err)
		}
		if got := string(must(os.ReadFile(path))); got != "edited\n" {
			t.Errorf("notes.md = %q, want the owner's edit", got)
		}
		if entries := must(os.ReadDir(a.Dir(1))); len(entries) != 2 { // .git and the file
			t.Errorf("the folder holds %d entries, want .git and notes.md only", len(entries))
		}
	})
}

func TestRetire_notSaved(t *testing.T) {
	t.Parallel()
	t.Run("jobs.106 a bot with no artifacts folder still takes its files not saved to deleted/", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		left := filepath.Join(NotSaved(home, 1), "j1-run1")
		if err := os.MkdirAll(left, 0o700); err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(left, "note.md"), "note\n")

		if err := New(home).Retire(1, time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)); err != nil {
			t.Fatal(err)
		}
		moved := filepath.Join(home, "deleted", "1-20260102T030405Z-artifacts", "(not saved)", "j1-run1", "note.md")
		if got := string(must(os.ReadFile(moved))); got != "note\n" {
			t.Errorf("note.md = %q, want it in deleted/", got)
		}
		if _, err := os.Stat(filepath.Join(home, "bots", "1")); err == nil {
			t.Error("the bot's folder is still there")
		}
	})
}

// It sets HOME, so it can't run in parallel.
func TestAdd_ownersGitIgnore(t *testing.T) {
	t.Run("art.40 a file the owner made is committed first though their own git ignores its kind", func(t *testing.T) {
		config := t.TempDir()
		t.Setenv("XDG_CONFIG_HOME", config)
		if err := os.MkdirAll(filepath.Join(config, "git"), 0o700); err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(config, "git", "ignore"), "*.log\n")
		a := New(t.TempDir())
		if err := a.Ensure(1); err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(a.Dir(1), "run.log"), "by hand\n")
		if _, err := a.Add(1, "8", "run.log", strings.NewReader("second\n")); err != nil {
			t.Fatal(err)
		}
		d := must(a.Detail(1, "run.log"))
		if len(d.History) != 2 || d.History[1].Change != "You added run.log" {
			t.Errorf("History %+v, want the owner's file and then the job's", d.History)
		}
	})
}

func TestBlock_webOnly(t *testing.T) {
	t.Parallel()
	got, err := New(t.TempDir()).Block("Sam", 1, false, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"never use them to look for a repo, a file or data elsewhere: a job can. When Sam would rather look than read",
		"only numbers you have. A research job writes a long report and nothing else: no page, PDF or " +
			"spreadsheet. Make small text artifacts yourself, and say so for what neither of you can make. " +
			"You can't delete an artifact",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("<artifacts> lacks %q:\n%s", want, got)
		}
	}
}
