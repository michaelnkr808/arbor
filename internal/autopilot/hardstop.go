package autopilot

import (
	"time"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

// The weekly usage hard stop's numbers and rule.
const (
	// DefaultHardCeiling is the weekly usage hard stop in percent when
	// Settings does not say.
	DefaultHardCeiling = 90
	// RefreshEvery is the shortest time between two usage refreshes (one
	// limit for every Arbor window).
	RefreshEvery = 30 * time.Minute
	// FreshFor is how old a usage figure may be and still be trusted.
	FreshFor = 15 * time.Minute
	// futureSlack is how far after now a figure may be stamped and still
	// count: a little clock difference, never a clock that stepped back.
	futureSlack = time.Minute
	// windowWeek is the weekly usage window's name, as Claude Code gives it.
	windowWeek = "seven_day"
)

// figureFresh reports whether a figure can be trusted now: seen, at most
// FreshFor ago and not more than futureSlack in the future, and its window has
// not reset since (a figure from before a reset says nothing about now).
func figureFresh(f workspace.UsageFigure, now time.Time) bool {
	switch {
	case f.SeenAt.IsZero(), now.Sub(f.SeenAt) > FreshFor, f.SeenAt.After(now.Add(futureSlack)):
		return false
	case !f.ResetsAt.IsZero() && f.ResetsAt.Before(now):
		return false
	}
	return true
}

func FigureFresh(f workspace.UsageFigure, now time.Time) bool { return figureFresh(f, now) }

// WeeklyHardStop is the usage hard stop's test: the weekly figure is there and
// fresh and at or above hard percent. A missing or stale figure never says
// stop; isFresh says which it was, so the caller can run the usage refresh.
// used is the weekly figure in percent when it is fresh.
func WeeklyHardStop(figures map[string]workspace.UsageFigure, hard int, now time.Time) (used float64, isFresh, over bool) {
	f, ok := figures[windowWeek]
	if !ok || !figureFresh(f, now) {
		return 0, false, false
	}
	used = f.Used * 100
	return used, true, used >= float64(hard)
}
