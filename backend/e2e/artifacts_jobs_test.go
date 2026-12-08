//go:build jobs

package e2e

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"reefbot/api"
	"reefbot/internal/fakeapi"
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

func TestJobsArtifacts(t *testing.T) {
	t.Parallel()

	t.Run("art.4 files a job leaves in its folder become new artifacts when it ends, after a follow-up too; one over 25 MB is skipped and the report says so; an existing artifact is never changed", func(t *testing.T) {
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
		equal(t, "the bot's own artifact", readFile(t, mine), "# Mine\n")
		equal(t, "the clashing file's new name", readFile(t, filepath.Join(dir, "notes-2.md")), "# Notes\n")
		equal(t, "chart.csv", readFile(t, filepath.Join(dir, "chart.csv")), "a,b\n1,2\n")
		if _, err := os.Stat(filepath.Join(dir, "big.bin")); err == nil {
			t.Error("the file over 25 MB became an artifact")
		}
		equal(t, "the folder's log", gitIn(t, dir, "log", "--format=%s"),
			"job "+id+": Added notes-2.md\njob "+id+": Added chart.csv\nbot: Added notes.md")
		equal(t, "the notices", strings.Join(noticesOf(snap, "job"), ", "), "job artifacts/chart.csv, job artifacts/notes-2.md")
		var listed []string
		for _, a := range snap.Artifacts {
			listed = append(listed, a.Name+" "+a.Job)
		}
		slices.Sort(listed)
		equal(t, "the artifacts", strings.Join(listed, ", "), "chart.csv "+id+", notes-2.md "+id+", notes.md ")
		folderGone(t, from)
		equal(t, "the worktree", gitIn(t, worktreeOf(c.home, id), "status", "--porcelain"), "")

		want := "Artifacts added: chart.csv, notes-2.md.\nSkipped big.bin: over 25 MB."
		equal(t, "the report", jobIn(t, c.home, id, "done"), _success+"\n\n"+want)
		if shown := c.shown(t, id, 5); !strings.Contains(shown, "report:\n"+_success+"\n\n"+want) {
			t.Errorf("jobs showed %q, want the report with %q", shown, want)
		}

		c.job("A4", bash("toolu_a4_again", "printf 'again\\n' > "+from+"/chart.csv"), finishes(_success))
		c.verifier("A4", passes())
		c.say("once more", followUpCall(id, "once more"))
		c.wakes("Again.")
		c.ended(t, 10)
		equal(t, "chart.csv", readFile(t, filepath.Join(dir, "chart.csv")), "a,b\n1,2\n")
		equal(t, "the follow-up's file", readFile(t, filepath.Join(dir, "chart-2.csv")), "again\n")
		folderGone(t, from)
	})

	t.Run("art.4 an explore job's files become artifacts too, a name with a newline or a control character made safe", func(t *testing.T) {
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
		want := _findings + "\n\nArtifacts added: " + name + "."
		equal(t, "the report", jobIn(t, c.home, id, "done"), want)
		shown := c.shown(t, id, 3)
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
		equal(t, "the partial report", jobIn(t, p.home, pid, "failed"), partial+"\n\nArtifacts added: a5p-fares.md.")
		equal(t, "the partial artifact", readFile(t, filepath.Join(p.r.artifactsDir(), "a5p-fares.md")), partial)
	})

	t.Run("art.6 reading an artifact a job made sets the outside-read flag; reading one the bot made does not", func(t *testing.T) {
		t.Parallel()
		setPersona := call{_setPersona, `{"text":"Find fares for Sam."}`}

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
			equal(t, "set_persona after the read", c.results(t)[1], heldAfter("read a file a job made"))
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
			equal(t, "persona", persona(t, c.r), "Find fares for Sam.")
			if len(snap.Cards) != 0 {
				t.Errorf("cards %+v, want none: the bot read its own artifact", snap.Cards)
			}
		})
	})
}
