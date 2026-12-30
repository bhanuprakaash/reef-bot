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
	for _, tt := range tests {
		t.Run("cards.48 "+tt.name, func(t *testing.T) {
			t.Parallel()
			want := Verdict{Card: tt.card}
			if got := p.Check(tt.give, time.Now(), Options{Outside: tt.read}); got != want {
				t.Errorf("Check(%+v, read %v) = %+v, want %+v", tt.give, tt.read, got, want)
			}
		})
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
}

func TestPolicyCheck_undo(t *testing.T) {
	t.Parallel()

	p := Policy{Connections: []string{"slack"}}
	read := store.Reads{store.ReadSlack}
	asked := Options{Owner: true}
	card, undo := Verdict{Card: true}, Verdict{Undo: true}
	type check struct {
		name string
		give Action
		o    Options
		want Verdict
	}
	tests := []check{
		{"a first persona the owner asked for", Action{Kind: api.CardPersona, First: true}, asked, card},
		{"a send the owner asked for", Action{Kind: api.CardSend}, asked, card},
	}
	for _, kind := range []string{api.CardMemory, api.CardPersona, api.CardRoutine, api.CardFollowup,
		api.CardSkill} {
		tests = append(tests,
			check{kind + " the owner asked for", Action{Kind: kind}, asked, undo},
			check{kind + " after an outside read", Action{Kind: kind}, Options{Owner: true, Outside: read}, card},
			check{kind + " with no message of the owner's", Action{Kind: kind}, Options{}, card})
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := p.Check(tt.give, time.Now(), tt.o); got != tt.want {
				t.Errorf("Check(%+v, %+v) = %+v, want %+v", tt.give, tt.o, got, tt.want)
			}
		})
	}
}
