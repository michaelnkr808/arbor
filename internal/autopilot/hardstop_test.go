package autopilot

import (
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

// The weekly hard stop only trusts a fresh figure: seen recently, not stamped
// in the future, its window not reset since. A missing or stale one never says
// stop, and says it was not fresh so the caller can refresh the usage.
func TestWeeklyHardStopTrustsOnlyAFreshFigure(t *testing.T) {
	now := time.Date(2026, 11, 18, 22, 0, 0, 0, time.UTC)
	week := func(used float64, seen, resets time.Time) map[string]workspace.UsageFigure {
		return map[string]workspace.UsageFigure{"seven_day": {Used: used, SeenAt: seen, ResetsAt: resets}}
	}
	later := now.Add(48 * time.Hour)
	for name, c := range map[string]struct {
		figures     map[string]workspace.UsageFigure
		hard        int
		fresh, over bool
		used        float64
	}{
		"no figure":          {nil, 90, false, false, 0},
		"under":              {week(0.50, now.Add(-time.Minute), later), 90, true, false, 50},
		"at the stop":        {week(0.90, now.Add(-time.Minute), later), 90, true, true, 90},
		"over":               {week(0.95, now.Add(-time.Minute), later), 90, true, true, 95},
		"too old":            {week(0.99, now.Add(-FreshFor-time.Minute), later), 90, false, false, 0},
		"from the future":    {week(0.99, now.Add(time.Hour), later), 90, false, false, 0},
		"window has reset":   {week(0.99, now.Add(-time.Minute), now.Add(-time.Second)), 90, false, false, 0},
		"never seen":         {week(0.99, time.Time{}, later), 90, false, false, 0},
		"only the 5h":        {map[string]workspace.UsageFigure{"five_hour": {Used: 0.99, SeenAt: now}}, 90, false, false, 0},
		"a hard stop of 100": {week(0.95, now.Add(-time.Minute), later), 100, true, false, 95},
	} {
		used, fresh, over := WeeklyHardStop(c.figures, c.hard, now)
		if fresh != c.fresh || over != c.over || (c.fresh && used != c.used) {
			t.Errorf("%s: used %v fresh %v over %v, want used %v fresh %v over %v", name, used, fresh, over, c.used, c.fresh, c.over)
		}
	}
}
