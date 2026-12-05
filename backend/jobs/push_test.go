package jobs

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestGitHubAccount(t *testing.T) {
	// A gh that has a token for the account bhanupotteri only.
	dir := t.TempDir()
	script := "#!/bin/sh\nwhile [ $# -gt 0 ]; do [ \"$1\" = --user ] && user=$2; shift; done\n" +
		"[ \"$user\" = bhanupotteri ] && { echo token-of-bhanupotteri; exit 0; }\nexit 1\n"
	if err := os.WriteFile(filepath.Join(dir, "gh"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	t.Run("jobs.34 the GitHub account is the remote's owner when that is a gh account, else the active one", func(t *testing.T) {
		for _, tt := range []struct {
			remote string
			want   []string
		}{
			{"git@github.com:bhanupotteri/repo-from-bot.git", []string{"GH_TOKEN=token-of-bhanupotteri"}},
			{"https://github.com/bhanupotteri/repo-from-bot", []string{"GH_TOKEN=token-of-bhanupotteri"}},
			{"https://github.com/acme/widgets.git", nil},
		} {
			slug := _github.FindStringSubmatch(tt.remote)
			if slug == nil {
				t.Fatalf("%s is not a GitHub remote", tt.remote)
			}
			got := ghAs(context.Background(), slug[1])
			if !slices.Equal(got, tt.want) {
				t.Errorf("%s: environment %q, want %q", tt.remote, got, tt.want)
			}
		}
	})
}
