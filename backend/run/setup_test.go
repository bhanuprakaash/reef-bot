package run

import (
	"cmp"
	"fmt"
	"slices"
	"testing"

	"reefbot/store"
)

func TestSetupBrief(t *testing.T) {
	t.Run("setup.25 a brief must begin with You and use only the gendered words its owner wrote", func(t *testing.T) {
		const begin = `Not proposed: the brief must begin with "You", addressed to you, the bot: never "I", "my" or ` +
			`anything else. Rewrite it and call set_persona again.`
		say := func(word string) string {
			return `Not proposed: it says "` + word + `", a word Sam hasn't written recently. Use their name or ` +
				`"they" instead, then propose it again.`
		}
		for _, tt := range []struct {
			name, text string
			said       []string
			want       string
		}{
			{"you", "You draft Sam's emails, short and warm.", nil, ""},
			{"you are", "You're Sam's scribe.", nil, ""},
			{"I", "I draft Sam's emails.", nil, begin},
			{"My", "My job is Sam's emails.", nil, begin},
			{"Your", "Your job is Sam's emails.", nil, begin},
			{"Youth", "Youth work for Sam.", nil, begin},
			{"lower case", "you draft Sam's emails.", nil, begin},
			{"no subject", "Draft Sam's emails.", nil, begin},
			{"her", "You remind her on Fridays.", nil, say("her")},
			{"He", "You tell Sam when He is late.", nil, say("He")},
			{"hers", "You file what is hers.", nil, say("hers")},
			{"himself", "You keep Dana to himself.", nil, say("himself")},
			{"herself", "You keep Dana to herself.", nil, say("herself")},
			{"his", "You track his reports.", nil, say("his")},
			{"him", "You write to him.", nil, say("him")},
			{"she", "You chase Dana: she is slow.", nil, say("she")},
			{"the first one not said", "You tell him that she is late.", []string{"she is late"}, say("him")},
			{"said by the owner", "You remind her on Fridays.", []string{"Dana sends it, remind her"}, ""},
			{"another case", "You remind Her on Fridays.", []string{"remind her"}, ""},
			{"another word", "You remind she on Fridays.", []string{"remind her"}, say("she")},
			{"words that hold one", "You help them there, where the other one is: Hershey and Sheffield.", nil, ""},
			{"an apostrophe", "You tell Sam when she's late.", nil, say("she")},
		} {
			t.Run(tt.name, func(t *testing.T) {
				if got := cmp.Or(badBrief(tt.text), badPronoun("Sam", tt.text, tt.said)); got != tt.want {
					t.Errorf("a brief %q, said %q: %q, want %q", tt.text, tt.said, got, tt.want)
				}
			})
		}
	})
}

func TestOwnerSaid(t *testing.T) {
	t.Run("setup.25 what the owner said is their chat messages, not the card or job lines of a run's prompt", func(t *testing.T) {
		wk, bot := worker(t)
		ctx := t.Context()
		if err := wk.store.AddMessage(ctx, bot, "m1", "Dana sends me reports on Fridays."); err != nil {
			t.Fatal(err)
		}
		c, err := wk.store.Claim(ctx, bot, store.KindChat)
		if err != nil {
			t.Fatal(err)
		}
		prompt := "[Update: Sam sent your message to Dana: \"Remind her on Fridays\"]\nDana sends me reports on Fridays."
		if err := wk.store.Commit(ctx, c.RunID, prompt, "Which ones?", store.Meta{}, store.Session{}); err != nil {
			t.Fatal(err)
		}
		if err := wk.store.AddMessage(ctx, bot, "m2", "The Friday ones."); err != nil {
			t.Fatal(err)
		}
		c, err = wk.store.Claim(ctx, bot, store.KindChat)
		if err != nil {
			t.Fatal(err)
		}
		got, err := wk.ownerSaid(ctx, c)
		if err != nil {
			t.Fatal(err)
		}
		if want := []string{"Dana sends me reports on Fridays.", "The Friday ones."}; !slices.Equal(got, want) {
			t.Errorf("ownerSaid = %q, want %q", got, want)
		}
	})

	t.Run("setup.25 what the owner said is the last 20 exchanges and this run's message", func(t *testing.T) {
		wk, bot := worker(t)
		ctx := t.Context()
		var want []string
		for i := 1; i <= 21; i++ {
			text := fmt.Sprintf("Said %d.", i)
			if err := wk.store.AddMessage(ctx, bot, fmt.Sprintf("m%d", i), text); err != nil {
				t.Fatal(err)
			}
			c, err := wk.store.Claim(ctx, bot, store.KindChat)
			if err != nil {
				t.Fatal(err)
			}
			if err := wk.store.Commit(ctx, c.RunID, text, "Noted.", store.Meta{}, store.Session{}); err != nil {
				t.Fatal(err)
			}
			if i > 1 {
				want = append(want, text)
			}
		}
		if err := wk.store.AddMessage(ctx, bot, "m22", "Said now."); err != nil {
			t.Fatal(err)
		}
		c, err := wk.store.Claim(ctx, bot, store.KindChat)
		if err != nil {
			t.Fatal(err)
		}
		got, err := wk.ownerSaid(ctx, c)
		if err != nil {
			t.Fatal(err)
		}
		want = append(want, "Said now.")
		if !slices.Equal(got, want) {
			t.Errorf("ownerSaid = %q, want the 2nd to 21st exchange and %q", got, "Said now.")
		}
	})
}
