package run

import (
	"sync"
	"time"
)

// limits is the models Claude refuses for now. A limit can be one model's alone, and can end before
// its reset (a new plan, extra usage), so each model has its own and an answer ends it. The zero value
// has none.
type limits struct {
	mu sync.Mutex
	by map[string]modelLimit
}

type modelLimit struct{ hit, until time.Time }

// hit records that the model was refused at now, until until. An earlier until doesn't shorten a later one.
// until loses its monotonic reading, which stops while the Mac sleeps, so the wall clock ends it.
func (l *limits) hit(model string, now, until time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.by == nil {
		l.by = map[string]modelLimit{}
	}
	m := l.by[model]
	m.hit = now
	if until = until.Round(0); until.After(m.until) {
		m.until = until
	}
	l.by[model] = m
}

// until is when the model's limit ends, zero when it has none.
func (l *limits) until(model string) time.Time {
	l.mu.Lock()
	defer l.mu.Unlock()
	if m := l.by[model]; time.Now().Before(m.until) {
		return m.until
	}
	return time.Time{}
}

// answered ends the model's limit, when the run that Claude answered started after it was hit: one
// from before says nothing of it. It reports whether there was one.
func (l *limits) answered(model string, started time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	m, ok := l.by[model]
	if !ok || !started.After(m.hit) {
		return false
	}
	delete(l.by, model)
	return time.Now().Before(m.until)
}
