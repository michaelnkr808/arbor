package app

import (
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tokens"
)

// With the cursor on an agent that has catch-up data, the right pane shows it
// instead of the welcome; on a heading, or an agent without data, the welcome stays.
func TestOneScreenRightPaneShowsTheCatchUp(t *testing.T) {
	sc := catchScene(t, 160, 45)
	m := sc.m
	now := m.agents.QuietNow(time.Time{})
	inner := m.agents.Inner()
	for k, up := range inner.CatchUps { // give needy a long recap and more handoffs
		if up.Recap != "" {
			up.Recap = "Waiting on your OK for the migration before touching the schema. Once you approve, the plan is to run it on the staging copy first, check the row counts, and only then repeat it on the real database."
			up.Handoffs = []tokens.Handoff{
				{ID: "a", Other: "lab-a-planning", Text: "Plan for the encoder ablation is ready", At: now.Add(-5 * time.Minute)},
				{ID: "b", Out: true, Other: "lab-b-experiment", Text: "Run the three seed sweep", At: now.Add(-2 * time.Minute)},
			}
			inner.CatchUps[k] = up
		}
	}
	for i := 0; i < 12; i++ {
		if row, ok := m.agents.CursorRow(); ok && row.Name == "needy" && !m.one.onPinned {
			break
		}
		press(m, "j")
	}
	screen := oneScreenText(m)
	for _, want := range []string{"catch-up", "Latest recap · 9m", "Handed to it", "← from lab-a-planning: Plan for the encoder ablation is ready · 5m", "Handed on", "→ to lab-b-experiment: Run the three seed sweep · 2m", "↵ open it", "staging copy first"} {
		if !strings.Contains(screen, want) {
			t.Errorf("no %q:\n%s", want, screen)
		}
	}
	if strings.Contains(screen, "Nothing open yet.") {
		t.Errorf("the welcome is still there:\n%s", screen)
	}
	checkOneGolden(t, "catchup_detail_160x45", strings.ReplaceAll(screen, sc.a.Name, "proj-NNN"))

	// On a heading: the welcome, as before.
	fresh := catchScene(t, 160, 45)
	for i := 0; i < 20; i++ {
		if row, ok := fresh.m.agents.CursorRow(); ok && row.Head {
			break
		}
		press(fresh.m, "k")
	}
	screen = oneScreenText(fresh.m)
	if row, _ := fresh.m.agents.CursorRow(); !row.Head || !strings.Contains(screen, "Nothing open yet.") || strings.Contains(screen, "Latest recap") {
		t.Errorf("on a heading (%q) the welcome should stay:\n%s", row.Name, screen)
	}
	checkOneGolden(t, "catchup_detail_heading_160x45", strings.ReplaceAll(screen, fresh.a.Name, "proj-NNN"))
}
