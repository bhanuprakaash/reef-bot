package run

import (
	"context"
	"errors"
	"slices"
	"testing"
	"testing/synctest"
	"time"
)

// taker is one acquire in progress.
type taker struct {
	done    chan struct{}
	release func()
	err     error
	at      time.Time
}

func take(ctx context.Context, p *pool, background bool) *taker {
	k := &taker{done: make(chan struct{})}
	go func() {
		k.release, k.err = p.acquire(ctx, background, nil)
		k.at = time.Now()
		close(k.done)
	}()
	synctest.Wait() // it has an engine slot or is queued, so takes queue in the order they are made
	return k
}

func (k *taker) has() bool {
	select {
	case <-k.done:
		return k.err == nil
	default:
		return false
	}
}

// wantHeld wants exactly these takers to hold an engine slot, once everything that can run has.
func wantHeld(t *testing.T, held map[string]*taker, want ...string) {
	t.Helper()
	synctest.Wait()
	for name, k := range held {
		got := k.has()
		if wanted := slices.Contains(want, name); got != wanted {
			t.Errorf("%s has a slot: %t, want %t", name, got, wanted)
		}
	}
}

// drop gives the taker's engine slot back and forgets it.
func drop(held map[string]*taker, name string) {
	held[name].release()
	delete(held, name)
}

func TestPool(t *testing.T) {
	t.Parallel()

	t.Run("at most 4 slots, at most 2 of them background", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			var p pool
			ctx := t.Context()
			held := map[string]*taker{}
			for _, n := range []string{"b1", "b2", "b3"} {
				held[n] = take(ctx, &p, true)
			}
			wantHeld(t, held, "b1", "b2") // two engine slots are free, but only two are background
			for _, n := range []string{"i1", "i2", "i3"} {
				held[n] = take(ctx, &p, false)
			}
			wantHeld(t, held, "b1", "b2", "i1", "i2") // the fourth engine slot is the last

			drop(held, "i1")
			wantHeld(t, held, "b1", "b2", "i2", "i3")
			drop(held, "b1")
			wantHeld(t, held, "b2", "i2", "i3", "b3")
		})
	})

	t.Run("a released slot goes to a queued interactive waiter before an older background one", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			var p pool
			ctx := t.Context()
			held := map[string]*taker{}
			for _, n := range []string{"i1", "i2", "i3", "i4"} {
				held[n] = take(ctx, &p, false)
			}
			synctest.Wait()
			held["b1"] = take(ctx, &p, true)
			synctest.Wait()
			held["i5"] = take(ctx, &p, false)
			wantHeld(t, held, "i1", "i2", "i3", "i4")

			drop(held, "i1")
			wantHeld(t, held, "i2", "i3", "i4", "i5")
			drop(held, "i2")
			wantHeld(t, held, "i3", "i4", "i5", "b1")
		})
	})

	t.Run("a cooldown keeps background waiters out until the reset and a random while after, not interactive ones", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			var p pool
			ctx := t.Context()
			begun := time.Now()
			reset := begun.Add(10 * time.Second)
			p.cool(reset)
			p.cool(begun.Add(3 * time.Second)) // an earlier reset doesn't shorten it
			held := map[string]*taker{"b1": take(ctx, &p, true), "i1": take(ctx, &p, false)}
			wantHeld(t, held, "i1")

			time.Sleep(9 * time.Second)
			wantHeld(t, held, "i1")
			time.Sleep(time.Second + _spread)
			wantHeld(t, held, "i1", "b1")
			if held["b1"].at.Before(reset) {
				t.Errorf("admitted at +%s, before the reset at +10s", held["b1"].at.Sub(begun))
			}
		})
	})

	t.Run("a cooldown set while a background run waits for a slot holds it back too", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			var p pool
			ctx := t.Context()
			held := map[string]*taker{}
			for _, n := range []string{"b1", "b2", "b3"} {
				held[n] = take(ctx, &p, true)
			}
			wantHeld(t, held, "b1", "b2")

			begun := time.Now()
			p.cool(begun.Add(10 * time.Second))
			drop(held, "b1")
			time.Sleep(9 * time.Second)
			wantHeld(t, held, "b2")
			time.Sleep(time.Second + _spread)
			wantHeld(t, held, "b2", "b3")
			if held["b3"].at.Before(begun.Add(10 * time.Second)) {
				t.Errorf("admitted at +%s, before the reset at +10s", held["b3"].at.Sub(begun))
			}
		})
	})

	t.Run("chat.60 a timer run held back by a cooldown starts within 10 s of the reset passing by the wall clock, also after the Mac slept", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			var p pool
			held := map[string]*taker{}
			p.cool(time.Now().Add(time.Hour))
			held["b1"] = take(t.Context(), &p, true)
			wantHeld(t, held)

			// The Mac slept through the hour: its timers stopped, but the wall clock moved on.
			p.mu.Lock()
			p.cooling = time.Now()
			for _, w := range p.timers {
				w.notBefore = time.Now()
			}
			p.mu.Unlock()
			time.Sleep(_poll)
			wantHeld(t, held, "b1")
		})
	})

	t.Run("a waiter whose ctx ends returns at once with the cause and leaves no engine slot taken", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			var p pool
			held := map[string]*taker{}
			for _, n := range []string{"i1", "i2", "i3", "i4"} {
				held[n] = take(t.Context(), &p, false)
			}
			ctx, cancel := context.WithCancelCause(t.Context())
			errGone := errors.New("gone")
			waiting := take(ctx, &p, false)
			synctest.Wait()
			if waiting.has() {
				t.Fatal("a fifth slot was granted")
			}

			cancel(errGone)
			synctest.Wait()
			select {
			case <-waiting.done:
			default:
				t.Fatal("the waiter is still waiting after its ctx ended")
			}
			if !errors.Is(waiting.err, errGone) {
				t.Errorf("err = %v, want %v", waiting.err, errGone)
			}

			for _, n := range []string{"i1", "i2", "i3", "i4"} {
				drop(held, n)
			}
			for _, n := range []string{"j1", "j2", "j3", "j4", "j5"} {
				held[n] = take(t.Context(), &p, false)
			}
			wantHeld(t, held, "j1", "j2", "j3", "j4")
		})
	})

	t.Run("a slot granted as the waiter's ctx ends is given back", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			var p pool
			for range 100 {
				full := map[string]*taker{}
				for _, n := range []string{"i1", "i2", "i3", "i4"} {
					full[n] = take(t.Context(), &p, false)
				}
				ctx, cancel := context.WithCancel(t.Context())
				waiting := take(ctx, &p, false)
				cancel()
				drop(full, "i1") // a grant and the end of ctx together: the waiter takes either
				synctest.Wait()
				if waiting.err == nil {
					waiting.release()
				}
				for n := range full {
					drop(full, n)
				}
			}
			held := map[string]*taker{}
			for _, n := range []string{"j1", "j2", "j3", "j4"} {
				held[n] = take(t.Context(), &p, false)
			}
			wantHeld(t, held, "j1", "j2", "j3", "j4")
		})
	})
}
