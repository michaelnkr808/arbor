package app

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// Review fixes: these tests draw the one screen (or press the keys of
// the one screen), not the old Agents list.

// ---- the usage figure kept between runs ----

// ---- a paused agent is a row ----

func TestAPausedAgentIsADimRowAndWAndPWorkFromIt(t *testing.T) {
	sc := oneScene(t, 120, 40)
	m := sc.m
	n, err := m.tree.AddAgentNode(tree.RootID, "paused-one", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.Paused = true
	screen := oneScreenText(m)
	if !strings.Contains(screen, "paused-one") || !strings.Contains(screen, "paused") {
		t.Fatalf("the paused agent is not in the list:\n%s", screen)
	}
	key := agentsview.NodeRowKey(m.project.ID, n.ID)
	if got := m.oneNodeFor(key); got != n.ID {
		t.Fatalf("oneNodeFor(%q) = %q, want the paused node", key, got)
	}
	m.agents.PointAgentsAt(key)
	for _, k := range []string{"w", "P"} {
		m.notice = ""
		press(m, k)
		if strings.Contains(m.notice, "nothing to act on") || strings.Contains(m.notice, "Move onto") {
			t.Errorf("%s on the paused row: notice %q", k, m.notice)
		}
	}
}

// ---- the node view says how to get back ----

// ---- the claude-missing note is in the bottom line ----

func TestClaudeMissingNoteIsOnTheBottomLine(t *testing.T) {
	sc := oneScene(t, 120, 40)
	sc.m.agents.Inner().Found = false
	lines := strings.Split(oneScreenText(sc.m), "\n")
	if last := lines[len(lines)-1]; !strings.Contains(last, "wasn't found on PATH") {
		t.Fatalf("bottom line = %q", last)
	}
	sc.m.agents.Inner().Found = true
	sc.m.agents.Inner().PollErr = "claude timed out"
	lines = strings.Split(oneScreenText(sc.m), "\n")
	last := lines[len(lines)-1]
	if !strings.Contains(last, "Couldn't refresh the Claude list") {
		t.Errorf("bottom line = %q", last)
	}
}
