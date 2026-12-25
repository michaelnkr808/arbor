package agentsview

import (
	"strconv"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestAnAgentThatPrintsIsNeverQuietWhateverItsPaneDoes(t *testing.T) {
	for _, k := range programs.All() {
		m, _, _, _ := newState(t)
		now := time.Now()
		m.agents.QuietAfter, m.agents.Now = time.Minute, func() time.Time { return now }
		quietWorker(m, k, "a", "%5")
		see := func(print, pane, size string) bool {
			now = now.Add(30 * time.Second)
			evs := m.ApplyQuiet(QuietResult{Ran: true, Prints: map[string]string{"a": print}, Panes: map[string]PaneLook{"a": {ID: pane, Size: size}}}, now)
			return len(evs) > 0 || m.agents.Quiet["a"].Marked
		}
		see("start", "%5", "100x20")
		for i, size := range []string{"50x20", "50x20", "100x20", "50x20", "70x20", "70x20", "70x20"} {
			if see("line "+strconv.Itoa(i), "%5", size) {
				t.Errorf("%s: it printed at every read and is marked quiet at read %d", k.Name, i)
			}
		}
		see("still", "%5", "70x20")
		see("still", "%5", "70x20")
		if !see("still", "%5", "70x20") {
			t.Errorf("%s: a screen that stood still is not marked", k.Name)
		}
		if see("still", "%6", "70x20") {
			t.Errorf("%s: a new pane of the same name starts out quiet", k.Name)
		}
	}
}
