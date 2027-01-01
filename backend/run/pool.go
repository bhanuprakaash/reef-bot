package run

import (
	"context"
	"slices"
	"sync"
)

const (
	// _engines is how many engines the runs of all bots have at once: each is a process of some 290
	// MB.
	_engines = 4
	// _background is how many of them may be timer runs, so a chat run or a card click always finds
	// an engine slot.
	_background = 2
)

// pool hands out the engine slots. A chat run or a Send is interactive, a timer run is background.
// The zero value is a pool with every engine slot free.
type pool struct {
	mu          sync.Mutex
	total       int       // engine slots in use
	background  int       // of those, in use by timer runs
	interactive []*waiter // oldest first
	timers      []*waiter // oldest first
}

// waiter is an acquire that is queued. granted is guarded by pool.mu.
type waiter struct {
	background bool
	ready      chan struct{} // closed when it has its engine slot
	granted    bool
}

// acquire waits for an engine slot and returns what gives it back, which a caller makes once its
// engine and everything of it is gone. Interactive waiters are served before background ones. When
// there is no engine slot at once it calls queued, if not nil, before it waits. The error is ctx's
// cause, and then no engine slot is held.
func (p *pool) acquire(ctx context.Context, background bool, queued func()) (release func(), err error) {
	w := &waiter{background: background, ready: make(chan struct{})}
	p.mu.Lock()
	if background {
		p.timers = append(p.timers, w)
	} else {
		p.interactive = append(p.interactive, w)
	}
	p.grant()
	waits := !w.granted
	p.mu.Unlock()
	if waits && queued != nil {
		queued()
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
	}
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
// when fewer than _background are in use. pool.mu is held.
func (p *pool) grant() {
	for p.total < _engines {
		var w *waiter
		switch {
		case len(p.interactive) > 0:
			w = p.interactive[0]
			p.interactive = slices.Delete(p.interactive, 0, 1)
		case p.background < _background && len(p.timers) > 0:
			w = p.timers[0]
			p.timers = slices.Delete(p.timers, 0, 1)
			p.background++
		default:
			return
		}
		p.total++
		w.granted = true
		close(w.ready)
	}
}
