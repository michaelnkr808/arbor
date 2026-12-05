package app

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/agentsview"
)

// "File under another project" (the m key) through the real key handler: the
// list opens over the screen, a choice moves the agent under that project,
// Esc cancels, and an agent Arbor started refuses.

// headingOf is the project id the named agent row sits under ("" for Other).
func headingOf(sc *keyScene, name string) string {
	for _, r := range sc.m.agents.AgentRows() {
		if r.Name == name {
			return r.ProjectID
		}
	}
	return "?"
}

func TestMOnAnOtherAgentOpensTheListAndFilesIt(t *testing.T) {
	sc := newKeyScene(t)
	sc.pointAgents(t, "far agent", func(r agentsview.Row) bool { return r.Name == "far-one" })
	if got := headingOf(sc, "far-one"); got != "" {
		t.Fatalf("far-one starts under %q, want Other", got)
	}

	press(sc.m, "m")
	screen := ansi.Strip(sc.m.View())
	if !strings.Contains(screen, "File under a project") || !strings.Contains(screen, sc.a.Name) || !strings.Contains(screen, sc.b.Name) {
		t.Fatalf("the list is not drawn:\n%s", screen)
	}
	// Esc cancels and changes nothing
	press(sc.m, "esc")
	if strings.Contains(ansi.Strip(sc.m.View()), "File under a project") || headingOf(sc, "far-one") != "" {
		t.Fatal("Esc did not cancel")
	}

	// open it again and pick the other project (the open project is the first line)
	press(sc.m, "m")
	press(sc.m, "j")
	press(sc.m, "enter")
	if got := headingOf(sc, "far-one"); got != sc.b.ID {
		t.Fatalf("far-one is under %q after the choice, want %q (notice %q)", got, sc.b.ID, sc.m.notice)
	}
	if saved, err := sc.ws.AgentFilings(); err != nil || saved["far-one"].ProjectID != sc.b.ID {
		t.Errorf("saved = %+v %v", saved, err)
	}

	// m again: the last line goes back to automatic
	press(sc.m, "m")
	press(sc.m, "j")
	press(sc.m, "j")
	press(sc.m, "enter")
	if got := headingOf(sc, "far-one"); got != "" {
		t.Errorf("after back to automatic far-one is under %q", got)
	}
}

func TestMOnAnAgentArborStartedOpensTheProjectList(t *testing.T) {
	sc := newKeyScene(t)
	sc.pointAgents(t, "tmux agent", func(r agentsview.Row) bool { return r.TmuxName == "arbor-live-one" || r.Name == "one" })
	// Arbor started this tmux session in this run
	sc.m.agents.Inner().Started = map[string]agentsview.StartedAgent{"arbor-live-one": {}}
	press(sc.m, "m")
	if !strings.Contains(ansi.Strip(sc.m.View()), "File under a project") {
		t.Fatalf("the list did not open: notice %q", sc.m.notice)
	}
}
