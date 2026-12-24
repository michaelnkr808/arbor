package agentsview

import (
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestWhatAResizeExcusesAndWhatEndsTheSpell(t *testing.T) {
	type look struct {
		print, pane, size string
	}
	first := look{"a", "%5", "100x20"}
	for name, c := range map[string]struct {
		looks []look
		ends  bool
	}{
		"redrawn at once":                         {[]look{{"b", "%5", "50x20"}, {"b", "%5", "50x20"}}, false},
		"redrawn after the look":                  {[]look{{"a", "%5", "50x20"}, {"b", "%5", "50x20"}, {"b", "%5", "50x20"}}, false},
		"resized twice":                           {[]look{{"b", "%5", "50x20"}, {"c", "%5", "70x20"}, {"c", "%5", "70x20"}}, false},
		"a size that could not be read":           {[]look{{"a", "%5", ""}, {"b", "%5", "50x20"}}, false},
		"new output with no resize":               {[]look{{"b", "%5", "100x20"}}, true},
		"new output two looks after":              {[]look{{"b", "%5", "50x20"}, {"b", "%5", "50x20"}, {"c", "%5", "50x20"}}, true},
		"output that goes on through the resize":  {[]look{{"b", "%5", "50x20"}, {"c", "%5", "50x20"}, {"d", "%5", "50x20"}}, true},
		"another pane of the same name":           {[]look{{"b", "%6", "50x20"}}, true},
		"another pane right after a resize":       {[]look{{"b", "%5", "50x20"}, {"c", "%6", "50x20"}}, true},
		"a changed screen whose size is not read": {[]look{{"b", "%5", ""}}, true},
	} {
		m, _, _, _ := newState(t)
		start := time.Now()
		now := start
		m.agents.QuietAfter, m.agents.Now = 20*time.Minute, func() time.Time { return now }
		quietWorker(m, programs.ByID(programs.IDCodex), "a", "%5")
		events := 0
		see := func(l look, gap time.Duration) {
			now = now.Add(gap)
			events += len(m.ApplyQuiet(QuietResult{Ran: true, Prints: map[string]string{"a": l.print}, Panes: map[string]PaneLook{"a": {ID: l.pane, Size: l.size}}}, now))
		}
		see(first, 0)
		see(first, 23*time.Minute)
		for _, l := range c.looks {
			see(l, time.Second)
		}
		tr := m.agents.Quiet["a"]
		if events != 1 || tr.Marked == c.ends || tr.Changed.Equal(start) == c.ends {
			t.Errorf("%s: %+v, %d events", name, tr, events)
		}
	}
}
