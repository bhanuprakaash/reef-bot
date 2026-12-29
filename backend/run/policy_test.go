package run

import (
	"testing"
	"time"

	"reefbot/api"
	"reefbot/jobs"
	"reefbot/store"
)

func TestPolicyCheck(t *testing.T) {
	t.Parallel()

	read := store.Reads{store.ReadSlack}
	p := Policy{Coding: api.CodingCode, Web: true}
	tests := []struct {
		name string
		give Action
		read store.Reads
		card bool
	}{
		{"a code follow-up after a read", Action{Kind: _jobFollowUp, Job: jobs.KindCode}, read, true},
		{"a research follow-up after a read", Action{Kind: _jobFollowUp, Job: jobs.KindResearch}, read, true},
		{"an explore follow-up after a read", Action{Kind: _jobFollowUp, Job: jobs.KindExplore}, read, false},
		{"a code follow-up with nothing read", Action{Kind: _jobFollowUp, Job: jobs.KindCode}, nil, false},
	}
	for _, tt := range []struct {
		name string
		read store.Reads
		card bool
	}{
		{"a people.md change after a read", read, true},
		{"a people.md change with nothing read", nil, false},
	} {
		t.Run("cards.49 "+tt.name, func(t *testing.T) {
			t.Parallel()
			want := Verdict{Card: tt.card}
			if got := p.Check(Action{Kind: _peopleChange}, time.Now(), Options{Outside: tt.read}); got != want {
				t.Errorf("Check(a people.md change, read %v) = %+v, want %+v", tt.read, got, want)
			}
		})
	}
	for _, tt := range tests {
		t.Run("cards.48 "+tt.name, func(t *testing.T) {
			t.Parallel()
			want := Verdict{Card: tt.card}
			if got := p.Check(tt.give, time.Now(), Options{Outside: tt.read}); got != want {
				t.Errorf("Check(%+v, read %v) = %+v, want %+v", tt.give, tt.read, got, want)
			}
		})
	}
}
