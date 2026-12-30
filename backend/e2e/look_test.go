package e2e

import (
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// webSources maps each of web/src's code files, a path relative to web/src, to its text.
func webSources(t *testing.T) map[string]string {
	t.Helper()
	src := filepath.Join("..", "..", "web", "src")
	code := regexp.MustCompile(`\.(tsx?|css)$`)
	files := map[string]string{}
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !code.MatchString(path) || strings.HasSuffix(path, ".gen.ts") {
			return err
		}
		text, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		files[filepath.ToSlash(rel)] = string(text)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestLook(t *testing.T) {
	t.Parallel()

	t.Run("look.2 no source uses rounded-[…] or transition-all, and rounded-full only on chips, tags, avatars, dots and round buttons", func(t *testing.T) {
		t.Parallel()
		files := webSources(t)
		banned := regexp.MustCompile(`rounded-\[|transition-all|transition:\s*all`)
		for path, text := range files {
			if banned.MatchString(text) {
				t.Errorf("%s uses %q", path, banned.FindString(text))
			}
		}
		// Each file's round shapes, reviewed: chips, tags, avatars, dots, the switch, round buttons and
		// pills. A new one fails here until it is reviewed and listed.
		want := map[string]int{
			"components/avatar.tsx":                       2, // the avatar and its picker ring
			"components/button.tsx":                       1, // the round buttons
			"components/claude-state.tsx":                 2, // state pill and its dot
			"components/skill-chips.tsx":                  1, // skill chip
			"components/switch.tsx":                       2, // track and knob
			"components/tag.tsx":                          1, // the tag
			"components/wave.tsx":                         1, // thinking dots
			"modules/artifacts/components/chart.tsx":      1, // the donut's focus ring
			"modules/artifacts/components/view.tsx":       1, // a timeline's dots
			"modules/bots/components/bot-header.tsx":      1, // the island pill
			"modules/bots/components/creature-picker.tsx": 3, // look dots, colour dots
			"modules/bots/components/routine-dialog.tsx":  1, // minute and skill chips
			"modules/bots/components/side-panel.tsx":      1, // a loading job's creature
			"modules/bots/components/sidebar.tsx":         2, // the unread or needs-you dot, a loading row's creature
			"modules/bots/components/skill-dialog.tsx":    1, // routine chip
			"modules/chat/components/bubble.ts":           1, // brief badge chip
			"modules/chat/components/card.tsx":            2, // the card's state tag
			"modules/chat/components/setup-question.tsx":  3, // check circles
			"modules/onboarding/components/first-run.tsx": 1, // step dots
			"modules/settings/components/page.tsx":        2, // state pill and its dot
		}
		got := map[string]int{}
		for path, text := range files {
			if n := strings.Count(text, "rounded-full"); n > 0 {
				got[path] = n
			}
		}
		if !maps.Equal(got, want) {
			t.Errorf("rounded-full per file = %v, want %v", got, want)
		}
	})

	t.Run("look.3 every icon comes from the shared set at stroke 1.75; only creatures, logos, the crab, avatars, charts and flows draw their own svg", func(t *testing.T) {
		t.Parallel()
		files := webSources(t)
		want := []string{
			"components/avatar.tsx",
			"components/crab.tsx",
			"components/creature.tsx",
			"components/icons.tsx",
			"components/logos.tsx",
			"modules/artifacts/components/chart.tsx",
			"modules/artifacts/components/flow.tsx",
		}
		var got []string
		for path, text := range files {
			if strings.Contains(text, "<svg") {
				got = append(got, path)
			}
		}
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("files with <svg> = %v, want %v", got, want)
		}
		stroke := regexp.MustCompile(`strokeWidth=("[^"]*"|\{[^}]*\})`)
		if got, want := stroke.FindAllString(files["components/icons.tsx"], -1), []string{`strokeWidth="1.75"`}; !slices.Equal(got, want) {
			t.Errorf("icons.tsx stroke widths = %v, want %v", got, want)
		}
	})
}
