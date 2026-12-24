package run

import (
	"context"
	"math/rand/v2"
	"slices"
	"sync"
	"time"
)

const (
	// _engines is how many engines the runs of all bots have at once: each is a process of some 290
	// MB, and one account's rate limit is shared by every bot.
	_engines = 4
	// _background is how many of them may be timer runs, so a chat run or a card click always finds
	// an engine slot.
	_background = 2
	// _spread is how long after a rate limit resets that the waiting timer runs start, at random,
	// so they don't all hit the limit again together.
	_spread = 5 * time.Second
)

// pool hands out the engine slots. A chat run or a Send is interactive, a timer run is background.
// The zero value is a pool with every engine slot free.
type pool struct {
	mu          sync.Mutex
	total       int // engine slots in use
	background  int // of those, in use by timer runs
	cooling     time.Time
	interactive []*waiter // oldest first
	timers      []*waiter // oldest first
}

// waiter is an acquire that is queued. granted and notBefore are guarded by pool.mu.
type waiter struct {
	background bool
	ready      chan struct{} // closed when it has its engine slot
	poke       chan struct{} // cap 1: notBefore moved
	granted    bool
	notBefore  time.Time // a timer run is not granted before this
}

// acquire waits for an engine slot and returns what gives it back, which a caller makes once its
// engine and everything of it is gone. Interactive waiters are served before background ones, and a
// background one waits out the rate-limit cooldown. It looks again at least every _poll: a Go timer
// stops while the Mac sleeps, so only the wall clock says that the cooldown has passed. When there is
// no engine slot at once it calls queued, if not nil, before it waits. The error is ctx's cause, and
// then no engine slot is held.
func (p *pool) acquire(ctx context.Context, background bool, queued func()) (release func(), err error) {
	w := &waiter{background: background, ready: make(chan struct{}), poke: make(chan struct{}, 1)}
	p.mu.Lock()
	if !background {
		p.interactive = append(p.interactive, w)
	} else {
		p.timers = append(p.timers, w)
		if time.Now().Before(p.cooling) {
			w.notBefore = p.cooling.Add(rand.N(_spread))
		}
	}
	p.grant()
	waits := !w.granted
	p.mu.Unlock()
	if waits && queued != nil {
		queued()
	}
	for {
		p.mu.Lock()
		wait := time.Until(w.notBefore)
		p.mu.Unlock()
		var wake <-chan time.Time
		if wait > 0 {
			wake = time.After(min(wait, _poll))
		}
		select {
		case <-w.ready:
			return func() {
				p.mu.Lock()
				defer p.mu.Unlock()
				p.give(background)
			}, nil
		case <-ctx.Done():
			p.leave(w)
			return nil, context.Cause(ctx)
		case <-w.poke:
		case <-wake:
			p.mu.Lock()
			p.grant()
			p.mu.Unlock()
		}
	}
}

// cool keeps timer runs from starting until until, the reset of a rate limit, and for a random while
// after it. A later cooldown replaces an earlier one; an earlier one doesn't shorten a later. until
// loses its monotonic reading, which stops while the Mac sleeps, so the wall clock ends the cooldown.
func (p *pool) cool(until time.Time) {
	until = until.Round(0)
	p.mu.Lock()
	defer p.mu.Unlock()
	if !until.After(p.cooling) {
		return
	}
	p.cooling = until
	for _, w := range p.timers {
		w.notBefore = until.Add(rand.N(_spread))
		select {
		case w.poke <- struct{}{}:
		default:
		}
	}
}

// cooldown is when the cooldown ends, zero when there is none.
func (p *pool) cooldown() time.Time {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !time.Now().Before(p.cooling) {
		return time.Time{}
	}
	return p.cooling
}

// give gives an engine slot back. pool.mu is held.
func (p *pool) give(background bool) {
	p.total--
	if background {
		p.background--
	}
	p.grant()
}

// leave takes a waiter whose ctx is done out of the queue, or gives back the engine slot a grant raced
// to it.
func (p *pool) leave(w *waiter) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if w.granted {
		p.give(w.background)
		return
	}
	p.interactive = slices.DeleteFunc(p.interactive, func(x *waiter) bool { return x == w })
	p.timers = slices.DeleteFunc(p.timers, func(x *waiter) bool { return x == w })
	p.grant()
}

// grant gives free engine slots to the queues: an interactive waiter whenever one is queued, a timer run
// when fewer than _background are in use and the cooldown is over. pool.mu is held.
func (p *pool) grant() {
	now := time.Now()
	for p.total < _engines {
		var w *waiter
		switch {
		case len(p.interactive) > 0:
			w = p.interactive[0]
			p.interactive = slices.Delete(p.interactive, 0, 1)
		case p.background < _background && !now.Before(p.cooling):
			i := slices.IndexFunc(p.timers, func(w *waiter) bool { return !now.Before(w.notBefore) })
			if i < 0 {
				return
			}
			w = p.timers[i]
			p.timers = slices.Delete(p.timers, i, i+1)
			p.background++
		default:
			return
		}
		p.total++
		w.granted = true
		close(w.ready)
	}
}
