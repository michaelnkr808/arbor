package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func TestAnAgentArborStartedInAnotherProjectIsDrivenWhileArborIsOpenInThisOne(t *testing.T) {
	for _, what := range []string{"codex", "opencode"} {
		t.Setenv("CODEX_HOME", t.TempDir())
		t.Setenv("HOME", t.TempDir())
		e := newDeskEnv(t)
		canStart(e.m)
		name := "wt-" + what
		wt := filepath.Join(e.ws.Home(), "worktrees", e.b.ID, name)
		if err := os.MkdirAll(wt, 0o755); err != nil {
			t.Fatal(err)
		}
		msg := agentsview.AgentStartedMsg{Name: name, Requested: name, Runtime: tree.RuntimeCodex, Program: tmuxdesk.ProgramCodex, ProjectID: e.b.ID, Model: "gpt-x",
			Wt: &agentsview.WorktreeMade{Path: wt, Branch: "arbor/" + name, Base: "main", Title: "branch: " + name, Pane: "%1", PID: 71000, Start: listedStart, Server: name}}
		pane := codexPaneLineIn(name, "%1", wt)
		if what == "opencode" {
			k := programs.ByID(programs.IDOpenCode)
			msg.Runtime, msg.Program, msg.Model, msg.Conv = k.Runtime, k.Program, "opencode/big-pickle", ocOldID
			pane = ocPaneLineIn(name, "%1", wt)
		}
		e.m.Update(msg)
		e.m.agents.Inner().Polling = false
		e.setSessions(name)
		e.setPanes(pane)
		if what == "opencode" {
			setCapture(t, ocCloseScreen(ocIdleRow, "     earlier work"))
		} else {
			setCapture(t, idleScreen)
		}
		e.listing()
		for i := 0; i < 3; i++ {
			e.poll(t)
		}
		if e.m.project.ID != e.a.ID {
			t.Fatalf("Arbor is open in %q", e.m.project.ID)
		}
		var key string
		for _, r := range e.m.agents.RestartRows() {
			if r.Name == name {
				key = r.Key
			}
		}
		if key == "" {
			t.Fatalf("%s: no row", what)
		}
		e.m.agents.PointAgentsAt(key)
		tg, _, why := e.m.autopilotTarget()
		if why != "" || tg.PanePID != 71000 || tg.ProjectID != e.b.ID {
			t.Errorf("%s: target %+v, why %q", what, tg, why)
		}
		undriven := e.m.cursorUndriven()
		if undriven != "" {
			t.Errorf("%s: called not started by Arbor", what)
		}
		if err := e.m.ws.SetProjectLead(e.b.ID, name); err != nil {
			t.Fatal(err)
		}
		e.poll(t)
		rows := e.m.leadRows()
		if len(rows) != 1 || rows[0].PID != 71000 {
			t.Errorf("%s: lead rows %+v", what, rows)
		}
		if len(rows) == 1 {
			if _, why := autopilotUsable(rows[0], e.m.agents.OwnPane()); why != "" {
				t.Errorf("%s: the nudge's target: %q", what, why)
			}
		}
	}
}
