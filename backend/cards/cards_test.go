package cards

import (
	"testing"

	"reefbot/store"
)

func TestReadWords(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		give []string // in the order the session read them
		want string
	}{
		{"Slack, GitHub and the web", []string{store.ReadWeb, store.ReadGitHub, store.ReadSlack},
			"read Slack and GitHub and searched the web"},
		{"three names", []string{store.ReadArtifact, store.ReadResearch, store.ReadSlack},
			"read Slack, a research job's report and a file a job made"},
	}
	for _, tt := range tests {
		t.Run("cards.26 a held card names "+tt.name+" in order", func(t *testing.T) {
			t.Parallel()
			var read store.Reads
			for _, source := range tt.give {
				read = read.With(source)
			}
			if got := readWords(read); got != tt.want {
				t.Errorf("readWords(%v) = %q, want %q", read, got, tt.want)
			}
		})
	}
}
