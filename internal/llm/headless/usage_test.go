package headless

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/llm"
)

// Usage figures from recorded rate_limit_event lines. No real
// turn runs: the fake claude replays these lines.

const (
	// Both windows reported, the weekly one named.
	rateBoth = `{"type":"rate_limit_event","rate_limit_info":{"status":"allowed","resetsAt":1794268800,"rateLimitType":"seven_day","unifiedWindows":{"five_hour":{"utilization":0.12,"resetsAt":1794200000,"status":"allowed"},"seven_day":{"utilization":0.25,"resetsAt":1794268800,"status":"allowed"}}}}`
	// The named window has no utilization, the other one does. Before the fix
	// this event gave no figure at all.
	rateNamedEmpty = `{"type":"rate_limit_event","rate_limit_info":{"status":"allowed","rateLimitType":"five_hour","unifiedWindows":{"five_hour":{"status":"allowed"},"seven_day":{"utilization":0.31,"resetsAt":1794268800,"status":"allowed"}}}}`
	// No window has a figure.
	rateNone = `{"type":"rate_limit_event","rate_limit_info":{"status":"allowed","rateLimitType":"five_hour","unifiedWindows":{"five_hour":{"status":"allowed"}}}}`
)

// usageEvents runs one turn and returns just its usage windows.
func usageEvents(t *testing.T, lines ...string) []llm.UsageWindow {
	t.Helper()
	all := append([]string{initOK, msgStart, textStart, textDelta("hi"), blockStop}, lines...)
	all = append(all, resultOK)
	f := newFake(t, all...)
	var out []llm.UsageWindow
	for _, ev := range f.run(llm.Request{Conversation: userConv("hi")}) {
		if ev.Kind == llm.EventUsage {
			out = append(out, ev.Window)
		}
	}
	return out
}

func TestBothWindowsAreReportedFiveHourFirst(t *testing.T) {
	got := usageEvents(t, rateBoth)
	if len(got) != 2 {
		t.Fatalf("got %d windows, want 2: %+v", len(got), got)
	}
	five, week := got[0], got[1]
	if five.Key != "five_hour" || five.Label != "5 hours" || five.Used != 0.12 || five.ResetsAt.Unix() != 1794200000 {
		t.Errorf("5-hour window = %+v", five)
	}
	if week.Key != "seven_day" || week.Label != "week" || week.Used != 0.25 || week.ResetsAt.Unix() != 1794268800 {
		t.Errorf("weekly window = %+v", week)
	}
}

func TestNamedWindowWithoutFigureStillReportsTheOther(t *testing.T) {
	got := usageEvents(t, rateNamedEmpty)
	if len(got) != 1 || got[0].Key != "seven_day" || got[0].Used != 0.31 {
		t.Errorf("windows = %+v, want only the weekly 0.31", got)
	}
}

func TestEventWithNoFigureGivesNoUsageEvent(t *testing.T) {
	if got := usageEvents(t, rateNone); len(got) != 0 {
		t.Errorf("windows = %+v, want none", got)
	}
	if got := usageEvents(t); len(got) != 0 {
		t.Errorf("a turn with no rate_limit_event gave %+v", got)
	}
}

func TestSingleWindowEventKeepsItsKey(t *testing.T) {
	got := usageEvents(t, rateLimit)
	if len(got) != 1 || got[0].Key != "seven_day" || got[0].Label != "week" || got[0].Used != 0.25 {
		t.Errorf("windows = %+v", got)
	}
}
