package app

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/tokens"
)

// catchScene is the one screen with a catch-up for three of its agents: a
// recap on "needy", a handoff out on "bg-one", a handoff in on
// "arbor-live-one", and nothing for "term".
func catchScene(t *testing.T, w, h int) *keyScene {
	t.Helper()
	sc := oneScene(t, w, h)
	m := sc.m
	now := m.agents.QuietNow(time.Time{})
	byName := map[string]string{}
	for _, r := range m.agents.AgentRows() {
		if oneIsAgent(r) {
			byName[r.Name] = r.Key
		}
	}
	for _, name := range []string{"needy", "bg-one", "arbor-live-one", "term"} {
		if byName[name] == "" {
			t.Fatalf("the scene has no agent %q (rows %v)", name, byName)
		}
	}
	m.agents.Inner().CatchUps = map[string]tokens.CatchUp{
		byName["needy"]: {Recap: "Waiting on your OK for the migration before touching the schema.", RecapAt: now.Add(-9 * time.Minute)},
		byName["bg-one"]: {Handoffs: []tokens.Handoff{
			{ID: "o1", Out: true, Other: "lab-b-experiment", Text: "Run the three seed sweep", At: now.Add(-2 * time.Minute)},
		}},
		byName["arbor-live-one"]: {Handoffs: []tokens.Handoff{
			{ID: "i1", Other: "lab-a-planning", Text: "Plan for the encoder ablation is ready", At: now.Add(-5 * time.Minute)},
		}},
	}
	return sc
}

// Roomy: every agent row has its line under it. Tight: only the selected row.
func TestOneScreenCatchUpLinesRoomyAndTight(t *testing.T) {
	roomy := catchScene(t, 80, 24)
	screen := oneScreenText(roomy.m)
	for _, want := range []string{"recap: Waiting o…", "→ to lab-b-exper…", "← from lab-a-pla…", "· 2m", "· 5m", "· 9m"} {
		if !strings.Contains(screen, want) {
			t.Errorf("roomy: no %q:\n%s", want, screen)
		}
	}
	for i, l := range strings.Split(screen, "\n") {
		if ansi.StringWidth(l) > 80 {
			t.Errorf("roomy: row %d is %d wide", i, ansi.StringWidth(l))
		}
	}
	checkOneGolden(t, "catchup_roomy_80x24", strings.ReplaceAll(screen, roomy.a.Name, "proj-NNN"))

	tight := catchScene(t, 80, 12)
	screen = oneScreenText(tight.m)
	// Only the left list counts: the right pane may repeat the selected row's text.
	var left []string
	for _, l := range strings.Split(screen, "\n") {
		if i := strings.Index(l, "││"); i >= 0 {
			l = l[:i]
		}
		left = append(left, l)
	}
	list := strings.Join(left, "\n")
	if got := strings.Count(list, "recap:") + strings.Count(list, "→ to ") + strings.Count(list, "← from"); got != 1 {
		t.Errorf("tight: %d catch-up lines, want only the selected row's:\n%s", got, screen)
	}
	checkOneGolden(t, "catchup_tight_80x12", strings.ReplaceAll(screen, tight.a.Name, "proj-NNN"))

	// Moving the cursor to an agent with a handoff moves the one line there.
	m := tight.m
	m.agents.SetCursorKey(m.agents.AgentRows()[0].Key) // from the first project's heading
	for i := 0; i < 12; i++ {
		if row, ok := m.agents.CursorRow(); ok && row.Name == "bg-one" {
			break
		}
		press(m, "j")
	}
	if row, _ := m.agents.CursorRow(); row.Name != "bg-one" {
		t.Fatalf("the cursor is on %q, not bg-one", row.Name)
	}
	if screen = oneScreenText(m); !strings.Contains(screen, "→ to lab-b-exp") || strings.Contains(screen, "recap:") {
		t.Errorf("tight, cursor on bg-one:\n%s", screen)
	}
}
