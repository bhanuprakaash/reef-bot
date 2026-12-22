package run

// settings.go is what Settings asks the worker: the owner's name, Claude Code's state, shared
// memory and what runs cost.

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"reefbot/api"
	"reefbot/memory"
	"reefbot/timers"
)

// ErrNoFile is returned for a shared memory file that is not me.md or people.md, ErrChanged for an
// edit of one a bot wrote since it was read.
var (
	ErrNoFile  = memory.ErrNoFile
	ErrChanged = memory.ErrChanged
)

// errNoOwnerName refuses a blank name for the owner, in words for them.
var errNoOwnerName = ownerError("Enter your name. Your bots call you by it.")

// _usageDays is how many days Usage shows, today last.
const _usageDays = 7

// RenameOwner sets the owner's name, trimmed, and with old set puts it in place of old in every
// persona. ErrInvalid for a blank name.
func (wk *Worker) RenameOwner(ctx context.Context, name, old string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errNoOwnerName
	}
	if err := wk.store.RenameOwner(ctx, name, strings.TrimSpace(old)); err != nil {
		return err
	}
	wk.mu.Lock()
	for _, b := range wk.bots {
		b.changed()
	}
	wk.mu.Unlock()
	wk.listChanged()
	return nil
}

// SetOwnerAvatar stores the owner's avatar. ErrInvalid for one that is not in api.Avatars.
func (wk *Worker) SetOwnerAvatar(ctx context.Context, avatar string) error {
	if !slices.Contains(api.Avatars, avatar) {
		return fmt.Errorf("%w: no avatar %q", ErrInvalid, avatar)
	}
	return wk.store.SetOwnerAvatar(ctx, avatar)
}

// SetSidebarWidth stores the sidebar's width in px. ErrInvalid for one outside api's limits.
func (wk *Worker) SetSidebarWidth(ctx context.Context, px int) error {
	if px < api.SidebarLeast || px > api.SidebarMost {
		return fmt.Errorf("%w: a sidebar of %d px", ErrInvalid, px)
	}
	return wk.store.SetSidebarWidth(ctx, px)
}

// Claude is Claude Code's state as last checked.
func (wk *Worker) Claude(ctx context.Context) api.Claude {
	return wk.claude.Status(ctx)
}

// RefreshClaude checks Claude Code again; a run blocked before may start once it works.
func (wk *Worker) RefreshClaude(ctx context.Context) api.Claude {
	return wk.claude.Refresh(ctx)
}

// SharedMemory is me.md and people.md, with how each bot's latest nightly tidy went.
func (wk *Worker) SharedMemory(ctx context.Context) (api.SharedMemory, error) {
	files, err := wk.memory.Shared()
	if err != nil {
		return api.SharedMemory{}, err
	}
	tidies, err := wk.store.Tidies(ctx)
	if err != nil {
		return api.SharedMemory{}, err
	}
	out := api.SharedMemory{Files: make([]api.MemoryFile, 0, len(files)),
		TidyAt: strings.TrimPrefix(timers.TidySchedule, "daily "), Tidies: tidies}
	for _, f := range files {
		out.Files = append(out.Files, api.MemoryFile(f))
	}
	return out, nil
}

// SharedFile is the text of me.md or people.md, with its hash; ErrNoFile for any other name.
func (wk *Worker) SharedFile(name string) (api.SharedFile, error) {
	text, hash, err := wk.memory.SharedText(name)
	return api.SharedFile{Name: name, Text: text, Hash: hash}, err
}

// SetSharedFile writes the owner's edit of me.md or people.md, with no card, when the file still
// has the text whose hash the edit started from; ErrChanged when it doesn't, ErrNoFile for any
// other name.
func (wk *Worker) SetSharedFile(name, text, hash string) error {
	return wk.memory.SetShared(name, text, hash)
}

// Usage is what runs and jobs cost over the last 7 local days, today last.
func (wk *Worker) Usage(ctx context.Context, now time.Time) (api.Usage, error) {
	now = now.Local()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)
	start := today.AddDate(0, 0, 1-_usageDays)
	costs, err := wk.store.Costs(ctx, start)
	if err != nil {
		return api.Usage{}, err
	}
	bots, err := wk.store.Bots(ctx)
	if err != nil {
		return api.Usage{}, err
	}
	out := api.Usage{Days: make([]api.UsageDay, _usageDays), Bots: []api.UsageBot{}}
	for i := range out.Days {
		out.Days[i].Date = start.AddDate(0, 0, i).Format(time.DateOnly)
	}
	perBot, perBotJobs := map[int64]float64{}, map[int64]float64{}
	for _, c := range costs {
		day := c.At.Local().Format(time.DateOnly)
		i := slices.IndexFunc(out.Days, func(d api.UsageDay) bool { return d.Date == day })
		if i < 0 {
			continue
		}
		out.Days[i].USD += c.USD
		out.Week += c.USD
		if i == _usageDays-1 {
			out.Today += c.USD
		}
		if c.Job {
			out.Jobs += c.USD
			perBotJobs[c.Bot] += c.USD
		}
		perBot[c.Bot] += c.USD
	}
	for _, b := range bots {
		if usd := perBot[b.ID]; usd > 0 {
			out.Bots = append(out.Bots, api.UsageBot{ID: b.ID, Name: b.Name, Look: b.Look, Colour: b.Colour, USD: usd,
				Jobs: perBotJobs[b.ID]})
		}
	}
	slices.SortStableFunc(out.Bots, func(a, b api.UsageBot) int { return cmp.Compare(b.USD, a.USD) })
	return out, nil
}
