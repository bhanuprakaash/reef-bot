//go:build jobs

package e2e

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"reefbot/api"
	"reefbot/internal/fakeapi"
	"reefbot/store"
)

// noticesOf is the notices of the snapshot made by the tool, as "<tool> <file>".
func noticesOf(snap api.Snapshot, tool string) []string {
	var out []string
	for _, n := range snap.Notices {
		if n.Tool == tool {
			out = append(out, n.Tool+" "+n.File)
		}
	}
	return out
}

// notSavedDir is the folder of what a run of the bot's job left that is no artifact.
func notSavedDir(c *coder, id string, run int) string {
	return filepath.Join(c.home, "bots", strconv.FormatInt(c.r.bot, 10), "not-saved", fmt.Sprintf("%s-run%d", id, run))
}

// movedLine is the report's line for the files that were moved to that folder.
func movedLine(c *coder, id string, run int, files string) string {
	return "Not saved as artifacts: " + files + ". They were moved to " + notSavedDir(c, id, run) + ", where they stay for 3 days."
}

// notSavedOf is the job's files not saved, as its detail lists them.
func notSavedOf(t *testing.T, c *coder, id string) (api.JobDetail, string) {
	t.Helper()
	var d api.JobDetail
	decode(t, c.r.get(t, fmt.Sprintf("/api/bots/%d/jobs/%s", c.r.bot, id)), &d)
	var runs []string
	for _, n := range d.NotSaved {
		runs = append(runs, fmt.Sprintf("run %d: %s", n.Run, strings.Join(n.Files, " ")))
	}
	return d, strings.Join(runs, "; ")
}

func TestJobsArtifacts(t *testing.T) {
	t.Parallel()

	t.Run("art.21 files a job leaves in its folder become artifacts when it ends, after a follow-up too; a name already there is updated in place, not copied; one over 25 MB is skipped and the report says so", func(t *testing.T) {
		t.Parallel()
		c := newCoder(t)
		dir := c.r.artifactsDir()
		mine := filepath.Join(dir, "notes.md")
		c.say("keep notes", writeFileCall(mine, "# Mine\n"))
		c.ended(t, 2)

		hold := make(chan struct{})
		c.job("A4", fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: "toolu_a4_wait", Name: "Bash",
			Input: toolInput(map[string]any{"command": "true"})}, Pause: hold})
		c.say("make a chart", startCall("A4 chart", c.repo))
		c.wakes("The files are in.")
		id := c.soleJob(t)
		from := filesDir(c.home, id)
		c.job("A4",
			fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: "toolu_a4_notes", Name: "Write",
				Input: toolInput(map[string]any{"file_path": filepath.Join(from, "notes.md"), "content": "# Notes\n"})}},
			bash("toolu_a4_csv", "printf 'a,b\\n1,2\\n' > "+from+"/chart.csv && truncate -s 26M "+from+"/big.bin"),
			commits(), finishes(_success))
		c.verifier("A4", passes())
		close(hold)
		snap := c.ended(t, 5)

		if first := userTexts(t, c.jobCalled(t, "A4", 1)[0])[0]; !strings.HasSuffix(first, "\n\n"+_reportRule+filesRule(c.home, id)) {
			t.Errorf("the job's first message %q, want it to end with the report rule and where to leave files", first)
		}
		equal(t, "the artifact the job's file clashes with", readFile(t, mine), "# Notes\n")
		if _, err := os.Stat(filepath.Join(dir, "notes-2.md")); err == nil {
			t.Error("the clashing file was copied under a new name")
		}
		equal(t, "chart.csv", readFile(t, filepath.Join(dir, "chart.csv")), "a,b\n1,2\n")
		if _, err := os.Stat(filepath.Join(dir, "big.bin")); err == nil {
			t.Error("the file over 25 MB became an artifact")
		}
		equal(t, "the folder's log", gitIn(t, dir, "log", "--format=%s"),
			"job "+id+": Updated notes.md\njob "+id+": Added chart.csv\nbot: Added notes.md")
		equal(t, "the notices", strings.Join(noticesOf(snap, "job"), ", "), "job artifacts/chart.csv, job artifacts/notes.md")
		var detail api.ArtifactDetail
		decode(t, c.r.get(t, fmt.Sprintf("/api/bots/%d/artifacts/notes.md", c.r.bot)), &detail)
		if len(detail.History) != 2 || detail.History[0].Change != "Updated notes.md" ||
			detail.History[1].Change != "Added notes.md" {
			t.Errorf("notes.md's History %+v, want the job's update and the bot's first version", detail.History)
		}
		var listed []string
		for _, a := range snap.Artifacts {
			listed = append(listed, a.Name+" "+a.Job)
		}
		slices.Sort(listed)
		equal(t, "the artifacts", strings.Join(listed, ", "), "chart.csv "+id+", notes.md "+id)
		folderGone(t, from)
		equal(t, "the worktree", gitIn(t, worktreeOf(c.home, id), "status", "--porcelain"), "")

		want := "Artifacts added or updated: chart.csv, notes.md.\nSkipped big.bin: over 25 MB.\n" + movedLine(c, id, 1, "big.bin")
		equal(t, "the report", jobIn(t, c.home, id, "done"), _success+"\n\n"+want)
		if shown := c.shown(t, id, 5); !strings.Contains(shown, "report:\n"+_success+"\n\n"+want) {
			t.Errorf("jobs showed %q, want the report with %q", shown, want)
		}

		c.job("A4", bash("toolu_a4_again", "printf 'again\\n' > "+from+"/chart.csv"), finishes(_success))
		c.verifier("A4", passes())
		c.say("once more", followUpCall(id, "once more"))
		c.wakes("Again.")
		c.ended(t, 10)
		equal(t, "the follow-up's file updates chart.csv", readFile(t, filepath.Join(dir, "chart.csv")), "again\n")
		if _, err := os.Stat(filepath.Join(dir, "chart-2.csv")); err == nil {
			t.Error("the follow-up's file was copied under a new name")
		}
		equal(t, "chart.csv's log", gitIn(t, dir, "log", "--format=%s", "--", "chart.csv"),
			"job "+id+": Updated chart.csv\njob "+id+": Added chart.csv")
		folderGone(t, from)
	})

	t.Run("art.15 an explore job's file with a newline or control character in its name becomes an artifact under a safe name", func(t *testing.T) {
		t.Parallel()
		c := newCoderOn(t, api.CodingExplore)
		hold := make(chan struct{})
		c.job("A4x", fakeapi.Reply{Tool: &fakeapi.ToolUse{ID: "toolu_a4x_wait", Name: "Bash",
			Input: toolInput(map[string]any{"command": "true"})}, Pause: hold})
		c.say("chart the todos", exploreCall("A4x chart", c.repo))
		c.wakes("The chart is in.")
		id := c.soleJob(t)
		from := filesDir(c.home, id)
		c.job("A4x", bash("toolu_a4x_csv", "printf 'todo\\n1\\n' > "+from+"/todos.csv && printf 'x\\n' > "+
			from+"/$'bad\\nname\\001.csv'"), finishes(_answers))
		close(hold)
		c.ended(t, 3)

		equal(t, "todos.csv", readFile(t, filepath.Join(c.r.artifactsDir(), "todos.csv")), "todo\n1\n")
		equal(t, "the file with an unsafe name", readFile(t, filepath.Join(c.r.artifactsDir(), "bad-name-.csv")), "x\n")
		equal(t, "the folder's log", gitIn(t, c.r.artifactsDir(), "log", "--format=%s"),
			"job "+id+": Added todos.csv\njob "+id+": Added bad-name-.csv")
		folderGone(t, from)
	})

	t.Run("art.21 a job that ends blocked, failed, limited or stuck moves its files into artifacts too; one the owner stopped moves none", func(t *testing.T) {
		t.Parallel()
		leave := bash("toolu_leave", `printf 'note\n' > "$PWD-artifacts/note.md"`)
		movedFiles := func(t *testing.T, c *coder, snap api.Snapshot, id, state, prefix string) {
			t.Helper()
			report := jobIn(t, c.home, id, state)
			if !strings.HasPrefix(report, prefix) || !strings.HasSuffix(report, "\n\nArtifacts added or updated: note.md.") {
				t.Errorf("the report %q, want it to start with %q and end with the added artifact", report, prefix)
			}
			equal(t, "note.md", readFile(t, filepath.Join(c.r.artifactsDir(), "note.md")), "note\n")
			equal(t, "the folder's log", gitIn(t, c.r.artifactsDir(), "log", "--format=%s"), "job "+id+": Added note.md")
			equal(t, "the notices", strings.Join(noticesOf(snap, "job"), ", "), "job artifacts/note.md")
			folderGone(t, filesDir(c.home, id))
		}

		for _, tt := range []struct {
			name, state string
			env         []string
			end         fakeapi.Reply
			report      string
		}{
			{"blocked", "needs_input", nil, finishes(_blocked), _blocked},
			{"failed", "failed", nil, finishes("It gave up."),
				"No report from the job (it ended without the report headings). Last activity: "},
			{"limited", "limited", []string{"CLAUDE_CODE_MAX_RETRIES=0"}, fakeapi.Reply{Status: http.StatusTooManyRequests},
				"No report from the job (the rate limit was reached). Last activity: "},
		} {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()
				c := newCoder(t, tt.env...)
				marker := "K4" + tt.name
				c.job(marker, leave, tt.end)
				c.say("go", startCall(marker+" x", c.repo))
				c.wakes("It ended.")
				snap := c.ended(t, 3)
				movedFiles(t, c, snap, c.soleJob(t), tt.state, tt.report)
			})
		}

		t.Run("stuck", func(t *testing.T) {
			t.Parallel()
			// The 2s clock also runs while claude runs the Bash tool, so under load it could stop the job before
			// it writes the file: the job leaves its file under the default clock, then reefd restarts with 2s.
			c := newCoder(t)
			c.job("K4stuck", leave, held())
			c.say("go", startCall("K4stuck x", c.repo))
			c.wakes("It ended.")
			c.ended(t, 2)
			id := c.soleJob(t)
			c.jobCalled(t, "K4stuck", 2)

			c.r.kill(t)
			c.job("K4stuck", held())
			c.r = start(t, c.home, c.fake, "REEF_JOB_STUCK=2s")
			c.feed = c.r.watch(t)
			snap := c.ended(t, 3)
			movedFiles(t, c, snap, id, "stuck",
				"No report from the job (no message for 2s, so it was stopped). Last activity: ")
		})

		t.Run("stopped", func(t *testing.T) {
			t.Parallel()
			c := newCoder(t)
			c.job("K4s", leave, held())
			c.say("go", startCall("K4s x", c.repo))
			c.ended(t, 2)
			id := c.soleJob(t)
			from := filesDir(c.home, id)
			c.jobCalled(t, "K4s", 2) // the file is left and the job waits on the model
			equal(t, "the file the job left", readFile(t, filepath.Join(from, "note.md")), "note\n")

			c.say("stop it", stopCall(id))
			c.ended(t, 4)
			jobIn(t, c.home, id, "stopped")
			folderGone(t, from)
			var page api.ArtifactPage
			decode(t, c.r.get(t, fmt.Sprintf("/api/bots/%d/artifacts", c.r.bot)), &page)
			if len(page.Artifacts) != 0 {
				t.Errorf("the artifacts %+v, want none from a stopped job", page.Artifacts)
			}
			snap := c.r.watch(t).until(t, "the first snapshot", first)
			if got := noticesOf(snap, "job"); len(got) != 0 {
				t.Errorf("notices %q, want none from a stopped job", got)
			}
		})
	})

	t.Run("art.5 a research job's report, done or partial, is saved as an artifact named for its question, and the job-end reply links it", func(t *testing.T) {
		t.Parallel()
		c := newResearcher(t, api.CodingOff)
		c.research("A5", finishes(_findings))
		c.say("find fares", researchCall("A5 fares from Bengaluru to Delhi in March?", nil))
		c.wakes("The report is saved.")
		snap := c.ended(t, 3)
		id := c.soleJob(t)
		name := "a5-fares-from-bengaluru-to-delhi-in-march.md"

		equal(t, "the artifact", readFile(t, filepath.Join(c.r.artifactsDir(), name)), _findings)
		equal(t, "the folder's log", gitIn(t, c.r.artifactsDir(), "log", "--format=%s"), "job "+id+": Added "+name)
		equal(t, "the notices", strings.Join(noticesOf(snap, "job"), ", "), "job artifacts/"+name)
		if len(snap.Artifacts) != 1 || snap.Artifacts[0].Name != name || snap.Artifacts[0].Job != id {
			t.Errorf("the snapshot's artifacts %+v, want %s made by %s", snap.Artifacts, name, id)
		}
		want := _findings + "\n\nArtifacts added or updated: " + name + "."
		equal(t, "the report", jobIn(t, c.home, id, "done"), want)
		shown := unwrap(c.shown(t, id, 3))
		if !strings.Contains(shown, "report:\n"+want) {
			t.Errorf("jobs showed %q, want the report with its artifact", shown)
		}
		if tail := "\nThe report is saved as " + name + ". Give the owner a short answer, not the whole report, " +
			"and point to it by name: the notice in chat opens it."; !strings.HasSuffix(shown, tail) {
			t.Errorf("jobs showed %q, want it to end with %q", shown, tail)
		}

		partial := strings.Replace(_findings, "success", "partial", 1)
		p := newResearcher(t, api.CodingOff)
		p.research("A5p", finishes(partial))
		p.say("find fares", researchCall("A5p fares?", nil))
		p.wakes("Only part of it.")
		p.ended(t, 3)
		pid := p.soleJob(t)
		equal(t, "the partial report", jobIn(t, p.home, pid, "failed"), partial+"\n\nArtifacts added or updated: a5p-fares.md.")
		equal(t, "the partial artifact", readFile(t, filepath.Join(p.r.artifactsDir(), "a5p-fares.md")), partial)
	})

	t.Run("art.5 a research job that is blocked or errored saves no report; a follow-up's report updates it in place", func(t *testing.T) {
		t.Parallel()

		for _, tt := range []struct {
			name, state, reply string
			want               string
		}{
			{"blocked", "needs_input", strings.Replace(_findings, "success", "blocked", 1), ""},
			{"errored", "failed", "I could not find any fares.",
				"No report from the job (it ended without the report headings). Last activity: "},
		} {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()
				c := newResearcher(t, api.CodingOff)
				marker := "A5" + tt.name
				c.research(marker, finishes(tt.reply))
				c.say("find fares", researchCall(marker+" fares", nil))
				c.wakes("It did not finish.")
				snap := c.ended(t, 3)
				id := c.soleJob(t)

				report := jobIn(t, c.home, id, tt.state)
				if tt.want == "" {
					equal(t, "the report", report, tt.reply)
				} else if !strings.HasPrefix(report, tt.want) || strings.Contains(report, "Artifacts added") {
					t.Errorf("the report %q, want it to start with %q and add no artifact", report, tt.want)
				}
				if len(snap.Artifacts) != 0 || len(noticesOf(snap, "job")) != 0 {
					t.Errorf("artifacts %+v and notices %+v, want none", snap.Artifacts, snap.Notices)
				}
				folderGone(t, folderOf(t, c.home, id))
			})
		}

		t.Run("follow-up", func(t *testing.T) {
			t.Parallel()
			c := newResearcher(t, api.CodingOff)
			c.research("A5f", finishes(_findings))
			c.say("find fares", researchCall("A5f fares", nil))
			c.wakes("The report is saved.")
			c.ended(t, 3)
			id := c.soleJob(t)

			again := strings.Replace(_findings, "4,100", "3,900", 1)
			c.research("A5f", finishes(again))
			c.say("and Tuesday?", followUpCall(id, "Check Tuesday too."))
			c.wakes("The new report is saved.")
			snap := c.ended(t, 6)

			equal(t, "the follow-up's report", readFile(t, filepath.Join(c.r.artifactsDir(), "a5f-fares.md")), again)
			if _, err := os.Stat(filepath.Join(c.r.artifactsDir(), "a5f-fares-2.md")); err == nil {
				t.Error("the follow-up's report was copied under a new name")
			}
			equal(t, "the folder's log", gitIn(t, c.r.artifactsDir(), "log", "--format=%s"),
				"job "+id+": Updated a5f-fares.md\njob "+id+": Added a5f-fares.md")
			equal(t, "the notices", strings.Join(noticesOf(snap, "job"), ", "),
				"job artifacts/a5f-fares.md, job artifacts/a5f-fares.md")
			_, report := jobState(t, c.home, id)
			equal(t, "the follow-up's report", report, again+"\n\nArtifacts added or updated: a5f-fares.md.")
		})
	})

	t.Run("art.6 reading an artifact a job made sets the outside-read flag; reading one the bot made does not", func(t *testing.T) {
		t.Parallel()
		setPersona := call{_setPersona, `{"text":"You find fares for Sam."}`}

		t.Run("made by a job", func(t *testing.T) {
			t.Parallel()
			c := newResearcher(t, api.CodingOff)
			clearPersona(t, c)
			c.research("A6", finishes(_findings))
			c.say("find fares", researchCall("A6 fares", nil))
			c.wakes("The report is saved.")
			c.ended(t, 3)
			ageLastRun(t, c.home, 2*time.Hour)
			c.say("show me", readFileCall(filepath.Join(c.r.artifactsDir(), "a6-fares.md")), setPersona)
			snap := c.ended(t, 5)
			equal(t, "set_persona after the read", c.results(t)[1], heldAfter(store.ReadArtifact))
			equal(t, "persona", persona(t, c.r), "")
			if len(snap.Cards) != 1 || snap.Cards[0].Kind != api.CardPersona || snap.Cards[0].State != api.CardPending {
				t.Errorf("cards %+v, want one pending persona card", snap.Cards)
			}
		})

		t.Run("made by the bot", func(t *testing.T) {
			t.Parallel()
			c := newResearcher(t, api.CodingOff)
			clearPersona(t, c)
			own := filepath.Join(c.r.artifactsDir(), "own.md")
			c.say("keep this", writeFileCall(own, "# Own\n"), readFileCall(own), setPersona)
			snap := c.ended(t, 2)
			equal(t, "set_persona, no read named", c.results(t)[2], _personaHeld)
			equal(t, "persona", persona(t, c.r), "")
			if len(snap.Cards) != 1 || snap.Cards[0].Kind != api.CardPersona || snap.Cards[0].State != api.CardPending {
				t.Errorf("cards %+v, want one pending persona card: the bot read its own artifact", snap.Cards)
			}
		})
	})

	t.Run("jobs.102 what a job leaves that is no artifact is moved to the run's folder and named in the report and the detail", func(t *testing.T) {
		t.Parallel()
		c := newCoder(t)
		if _, err := openDB(t, c.home).Exec("INSERT INTO settings (key, value) VALUES ('artifact_budget', '20')"); err != nil {
			t.Fatal(err)
		}
		c.job("N102", bash("toolu_n102", `D="$PWD-artifacts"; echo ok > $D/good.md; mkdir $D/site; echo page > $D/site/index.html; `+
			`ln -s /etc/hosts $D/link.md; echo seed > $D/.seed; ln $D/.seed $D/hard.csv; truncate -s 26M $D/big.bin; `+
			`echo 'more than twenty bytes' > $D/wide.txt`), commits(), finishes(_success))
		c.verifier("N102", passes())
		c.say("go", startCall("N102 x", c.repo))
		c.wakes("It ended.")
		c.ended(t, 3)
		id := c.soleJob(t)

		report := _success + "\n\nArtifacts added or updated: good.md.\nSkipped big.bin: over 25 MB.\nNot saved: hard.csv.\n" +
			"Skipped wide.txt: artifacts full.\n" + movedLine(c, id, 1, ".seed, big.bin, hard.csv, link.md, site, wide.txt")
		equal(t, "the report", jobIn(t, c.home, id, "done"), report)
		_, listed := notSavedOf(t, c, id)
		equal(t, "the detail's files not saved", listed, "run 1: .seed big.bin hard.csv link.md site wide.txt")
		dir := notSavedDir(c, id, 1)
		equal(t, "the file in the subfolder", readFile(t, filepath.Join(dir, "site", "index.html")), "page\n")
		equal(t, "the dotfile", readFile(t, filepath.Join(dir, ".seed")), "seed\n")
		equal(t, "the hard link", readFile(t, filepath.Join(dir, "hard.csv")), "seed\n")
		equal(t, "the file over the budget", readFile(t, filepath.Join(dir, "wide.txt")), "more than twenty bytes\n")
		if to, err := os.Readlink(filepath.Join(dir, "link.md")); err != nil || to != "/etc/hosts" {
			t.Errorf("link.md leads to %q, %v; want the link itself, to /etc/hosts", to, err)
		}
		if info, err := os.Stat(filepath.Join(dir, "big.bin")); err != nil || info.Size() != 26<<20 {
			t.Errorf("big.bin: %v, %v; want its 26 MB", info, err)
		}
		folderGone(t, filesDir(c.home, id))

		show := fmt.Sprintf("%s/api/bots/%d/jobs/%s/not-saved/", c.r.url, c.r.bot, id)
		if res := request(t, c.r.client, http.MethodPost, show+"1/show", ""); res.StatusCode != http.StatusNoContent {
			t.Errorf("show run 1: %d, want 204", res.StatusCode)
		}
		for _, path := range []string{show + "2/show", show + "x/show",
			fmt.Sprintf("%s/api/bots/%d/jobs/j000000/not-saved/1/show", c.r.url, c.r.bot),
		} {
			if res := request(t, c.r.client, http.MethodPost, path, ""); res.StatusCode != http.StatusNotFound {
				t.Errorf("POST %s: %d, want 404", path, res.StatusCode)
			}
		}
		equal(t, "what was opened", readFile(t, filepath.Join(c.r.bin, "opened")), dir+"\n")
	})

	t.Run("jobs.102 what a job the owner stopped left is moved, named in its report, and makes no artifact", func(t *testing.T) {
		t.Parallel()
		c := newCoder(t)
		c.job("N102s", bash("toolu_n102s", `D="$PWD-artifacts"; echo note > $D/note.md; mkdir $D/site; echo page > $D/site/index.html`), held())
		c.say("go", startCall("N102s x", c.repo))
		c.ended(t, 2)
		id := c.soleJob(t)
		c.jobCalled(t, "N102s", 2)

		stop := fmt.Sprintf("%s/api/bots/%d/jobs/%s/stop", c.r.url, c.r.bot, id)
		if res := request(t, c.r.client, http.MethodPost, stop, ""); res.StatusCode != http.StatusNoContent {
			t.Fatalf("stop: %d", res.StatusCode)
		}
		d, listed := notSavedOf(t, c, id) // at once, as the panel reads it
		equal(t, "the detail's files not saved", listed, "run 1: note.md site")
		if !strings.HasPrefix(d.Report, "No report from the job (the owner stopped it).") ||
			!strings.HasSuffix(d.Report, "\n\n"+movedLine(c, id, 1, "note.md, site")) {
			t.Errorf("the report %q, want our words for a stopped job and then the files kept", d.Report)
		}
		equal(t, "note.md", readFile(t, filepath.Join(notSavedDir(c, id, 1), "note.md")), "note\n")
		equal(t, "the file in the subfolder", readFile(t, filepath.Join(notSavedDir(c, id, 1), "site", "index.html")), "page\n")
		folderGone(t, filesDir(c.home, id))
		if _, err := os.Stat(filepath.Join(c.r.artifactsDir(), "note.md")); err == nil {
			t.Error("the stopped job's file became an artifact")
		}
	})

	t.Run("jobs.102 a bot that stops a job and reads it at once is told where what it left is", func(t *testing.T) {
		t.Parallel()
		c := newCoder(t)
		c.job("N102t", bash("toolu_n102t", `echo note > "$PWD-artifacts/note.md"`), held())
		c.say("go", startCall("N102t x", c.repo))
		c.ended(t, 2)
		id := c.soleJob(t)
		c.jobCalled(t, "N102t", 2)

		c.say("stop it", stopCall(id), jobsCall(map[string]any{"id": id}))
		c.ended(t, 4)
		if shown := c.results(t)[1]; !strings.Contains(shown, movedLine(c, id, 1, "note.md")) {
			t.Errorf("jobs showed %q, want where note.md is", shown)
		}
	})

	t.Run("jobs.103 a follow-up that leaves a file of the same name keeps both, a row for each run", func(t *testing.T) {
		t.Parallel()
		c := newCoder(t)
		leaves := func(body string) fakeapi.Reply {
			return bash("toolu_n103_"+body, `mkdir "$PWD-artifacts/site" && echo `+body+` > "$PWD-artifacts/site/index.html"`)
		}
		c.job("N103", leaves("one"), commits(), finishes(_success))
		c.verifier("N103", passes())
		c.say("go", startCall("N103 x", c.repo))
		c.wakes("It ended.")
		c.ended(t, 3)
		id := c.soleJob(t)
		jobIn(t, c.home, id, "done")

		c.job("N103", leaves("two"), finishes(_success))
		c.verifier("N103", passes())
		c.say("again", followUpCall(id, "again"))
		c.wakes("Again.")
		c.ended(t, 6)
		equal(t, "the follow-up's report", jobIn(t, c.home, id, "done"), _success+"\n\n"+movedLine(c, id, 2, "site"))
		_, listed := notSavedOf(t, c, id)
		equal(t, "the detail's files not saved", listed, "run 2: site; run 1: site")
		for run, want := range map[int]string{1: "one\n", 2: "two\n"} {
			equal(t, fmt.Sprintf("run %d's file", run), readFile(t, filepath.Join(notSavedDir(c, id, run), "site", "index.html")), want)
		}
	})

	t.Run("jobs.104 files not saved stay over a restart, a killed stopped job's too, until the tidy 3 days after the job ended", func(t *testing.T) {
		t.Parallel()
		c := newCoder(t)
		// An explore job holds no worktree: the tidy picks it for these files alone. It works in the repo,
		// so it finds its files folder, the only one yet, by its place.
		c.job("N104", bash("toolu_n104", "cd "+c.home+"-worktrees/j*-artifacts && mkdir site && echo page > site/index.html"),
			finishes(_answers))
		c.say("look", exploreCall("N104 x", c.repo))
		c.wakes("It ended.")
		c.ended(t, 3)
		id := c.soleJob(t)
		jobIn(t, c.home, id, "done")
		file := filepath.Join(notSavedDir(c, id, 1), "site", "index.html")

		c.job("N104b", bash("toolu_n104b", `echo note > "$PWD-artifacts/note.md"`), held())
		c.say("go", startCall("N104b x", c.repo))
		c.ended(t, 5)
		killed := c.jobsStarted(t, 2)[1]
		c.jobCalled(t, "N104b", 2)
		c.r.kill(t)
		// As a reefd killed between Stop's write and the move leaves the job.
		if _, err := openDB(t, c.home).Exec("UPDATE jobs SET state = 'stopped', report = 'Cut off.', ended_at = ? WHERE id = ?",
			time.Now().UnixMilli(), killed); err != nil {
			t.Fatal(err)
		}
		c.r = start(t, c.home, c.fake)
		c.feed = c.r.watch(t)
		equal(t, "a file not saved after a restart", readFile(t, file), "page\n")
		equal(t, "the killed job's file", readFile(t, filepath.Join(notSavedDir(c, killed, 1), "note.md")), "note\n")
		_, report := jobState(t, c.home, killed)
		equal(t, "the killed job's report", report, "Cut off.\n\n"+movedLine(c, killed, 1, "note.md"))
		folderGone(t, filesDir(c.home, killed))

		c.fake.Queue(fakeapi.Reply{Text: "Nothing to tidy."}) // the first night's memory pass
		night := func(endedAgo time.Duration, slot time.Time, ran int) {
			c.r.quit(t)
			if _, err := openDB(t, c.home).Exec("UPDATE jobs SET ended_at = ? WHERE id = ?", time.Now().Add(-endedAgo).UnixMilli(), id); err != nil {
				t.Fatal(err)
			}
			setNext(t, c.home, number(t, c.home, "SELECT id FROM timers WHERE kind = 'system' AND bot_id = ?", c.r.bot), slot)
			c.r = start(t, c.home, c.fake)
			timerRunsEnded(t, c.home, c.fake, ran)
		}
		base := thisMinute()
		night(3*24*time.Hour-time.Hour, base.Add(-time.Minute), 1)
		equal(t, "a file not saved of a job that ended 2 days 23 hours ago", readFile(t, file), "page\n")
		night(3*24*time.Hour+time.Hour, base.Add(-2*time.Minute), 2)
		if _, err := os.Stat(notSavedDir(c, id, 1)); !os.IsNotExist(err) {
			t.Errorf("the run's folder of a job that ended 3 days 1 hour ago: %v, want it removed", err)
		}
		equal(t, "the file of the job that just ended", readFile(t, filepath.Join(notSavedDir(c, killed, 1), "note.md")), "note\n")
	})

	t.Run("jobs.106 deleting a bot while its job runs moves what the job left to deleted/", func(t *testing.T) {
		t.Parallel()
		c := newCoder(t)
		c.job("N106", bash("toolu_n106", `echo note > "$PWD-artifacts/note.md"`), held())
		c.say("go", startCall("N106 x", c.repo))
		c.ended(t, 2)
		id := c.soleJob(t)
		c.jobCalled(t, "N106", 2)
		c.r.create(t, "Other")

		del := fmt.Sprintf("%s/api/bots/%d", c.r.url, c.r.bot)
		if res := request(t, c.r.client, http.MethodDelete, del, ""); res.StatusCode != http.StatusNoContent {
			t.Fatalf("delete: %d", res.StatusCode)
		}
		moved, err := filepath.Glob(filepath.Join(c.home, "deleted", fmt.Sprintf("%d-*-artifacts", c.r.bot), "(not saved)",
			id+"-run1", "note.md"))
		if err != nil || len(moved) != 1 {
			t.Fatalf("note.md in deleted/: %q, %v; want it there once", moved, err)
		}
		equal(t, "note.md", readFile(t, moved[0]), "note\n")
		if _, err := os.Stat(filepath.Join(c.home, "bots", strconv.FormatInt(c.r.bot, 10))); !os.IsNotExist(err) {
			t.Errorf("the deleted bot's folder: %v, want it gone", err)
		}
	})
}
