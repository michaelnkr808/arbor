package agentsview

import (
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestAHeldMessageSaysOnlyOnceThatTheInputLineIsNotThere(t *testing.T) {
	other := func(id string, command string, pane func(*State) *[]CodexPane) func(*testing.T) *answerRig {
		return func(t *testing.T) *answerRig {
			t.Helper()
			r, _ := heldRig(t)
			project := r.cursor(t).ProjectID
			codexRun(t, r, 777)
			t.Setenv("FAKE_TMUX_PANEINFO", "ag\t"+command+"\t100\t"+command)
			a := &r.s.agents
			a.Sessions, a.TmuxNames, a.TmuxPanes = nil, map[string]string{}, map[string]string{}
			k := programs.ByID(id)
			*pane(r.s) = []CodexPane{{Name: "ag", Runtime: k.Runtime, State: CodexWorking, PaneID: "%7", Path: "/w", ProjectID: project, Found: true, Created: time.Now()}}
			a.OtherOpen = true
			r.s.PointAgentsAt(k.RowKey("ag"))
			r.cursor(t)
			return r
		}
	}
	codex := func(s *State) *[]CodexPane { return &s.agents.CodexPanes }
	openCode := func(s *State) *[]CodexPane { return &s.agents.OpenCodePanes }
	basic := func(s *State) *[]CodexPane { return &s.agents.BasicPanes }
	for _, c := range []struct {
		name    string
		rig     func(*testing.T) *answerRig
		pane    func(*State) *[]CodexPane
		working func(*testing.T) string
	}{
		{"Claude Code", func(t *testing.T) *answerRig { r, _ := heldRig(t); return r }, nil,
			func(*testing.T) string { return workingClaudeScreen }},
		{"Codex", func(t *testing.T) *answerRig {
			r := other(programs.IDCodex, "codex", codex)(t)
			r.selectFirst(t)
			return r
		}, codex, func(*testing.T) string {
			return "  gpt\n\n• Working (3s • esc to interrupt)\n› Ask Codex to do anything\n"
		}},
		{"OpenCode", other(programs.IDOpenCode, "opencode", openCode), openCode,
			func(t *testing.T) string { return openCodeScreen(t, "working2-120") }},
		{"Grok Build", other(programs.IDGrok, "grok", basic), basic,
			func(t *testing.T) string { return grokRealScreen(t, "turn-thinking") }},
		{"Antigravity", other(programs.IDAntigravity, "agy", basic), basic,
			func(*testing.T) string { return agyBusyScreen }},
		{"Muse Code", other(programs.IDMuse, "muse", basic), basic,
			func(t *testing.T) string { return museScreen(t, "working-120") }},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := c.rig(t)
			r.setScreens(t, "_7", c.working(t))
			cmd, _ := r.key("r")
			r.run(t, cmd)
			r.typeText("look at the tests")
			cmd, _ = r.key("enter")
			r.runHeld(t, cmd)
			e := onlyHeld(t, r.heldFile(t))
			r.s.agents.Answer.Held.tried = map[string]time.Time{}
			if c.pane != nil {
				(*c.pane(r.s))[0].State = CodexIdle
			} else {
				r.s.agents.Sessions[0].State = "idle"
			}
			r.setScreens(t, "_7", "$ \n")
			res := r.tick(t)
			if want := "waiting: " + e.Shown + " is not at its input line"; len(res) == 0 || res[len(res)-1].wait != want {
				t.Errorf("%+v, want %q", res, want)
			}
			if len(r.typed()) != 0 {
				t.Errorf("typed %q", r.typed())
			}
		})
	}
}
