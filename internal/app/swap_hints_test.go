package app

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/agentsview"
)

func TestTheRightPaneOffersOnlyTheSwapWhileARowIsPickedUp(t *testing.T) {
	for what, stand := range map[string]func(*keyScene){
		"an agent":           func(sc *keyScene) { sc.onRow(t, "term") },
		"an agent that asks": func(sc *keyScene) { sc.onRow(t, "needy") },
		"a worker":           func(sc *keyScene) { sc.openCrews(t); sc.onWorker(t, "ag000001", "second") },
		"a project": func(sc *keyScene) {
			sc.pointAgents(t, "heading", func(r agentsview.Row) bool { return r.Head && r.ProjectID == sc.b.ID })
			sc.m.View()
		},
	} {
		sc := listScene(t)
		m := sc.m
		stand(sc)
		press(m, "s")
		if !m.listPicked() {
			t.Fatalf("%s: not picked up: %q", what, m.notice)
		}
		screen := oneScreenText(m)
		for _, untrue := range []string{"↵ open it", "open the agent under the cursor", "jump to the next agent", "start a new agent", "opens Home", "Press e"} {
			if strings.Contains(screen, untrue) {
				t.Errorf("%s picked up, and the screen says %q:\n%s", what, untrue, screen)
			}
		}
		if strings.Count(screen, "↵ swap") != 2 {
			t.Errorf("%s: the right pane does not say what Enter does:\n%s", what, screen)
		}
		press(m, "esc")
		if strings.Contains(oneScreenText(m), "↵ swap") {
			t.Errorf("%s: the swap is still offered after Esc", what)
		}
	}
}
