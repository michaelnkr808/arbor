package agentsview

import (
	"os"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func openCodeHeldRig(t *testing.T) *answerRig {
	t.Helper()
	r, _ := heldRig(t)
	codexRun(t, r, 777)
	t.Setenv("FAKE_TMUX_PANEINFO", "ag\topencode\t100\topencode --standalone")
	a := &r.s.agents
	a.Sessions, a.TmuxNames, a.TmuxPanes = nil, map[string]string{}, map[string]string{}
	a.OpenCodePanes = []CodexPane{{Name: "ag", State: CodexWorking, PaneID: "%7", Path: "/w"}}
	a.OtherOpen = true
	r.s.PointAgentsAt(programs.ByID(programs.IDOpenCode).RowKey("ag"))
	if row := r.cursor(t); !programs.ByRuntime(row.Runtime).IsOpenCode() {
		t.Fatalf("cursor row %+v", row)
	}
	return r
}

func openCodeScreen(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/opencode/" + name + ".txt")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestROnAWorkingOpenCodeAgentHoldsTheMessageWithItsLineBreaks(t *testing.T) {
	r := openCodeHeldRig(t)
	r.setScreens(t, "_7", openCodeScreen(t, "working2-120"))
	cmd, _ := r.key("r")
	r.run(t, cmd)
	lines := r.s.ReplyLines()
	if !r.s.ReplyOpen() || r.s.agents.Answer.Reply.Hold != holdNew || !strings.HasPrefix(lines[0], "Hold for ") || lines[2] != "Ctrl+J or Alt+Enter: new line" {
		t.Fatalf("open %v lines %q notice %q", r.s.ReplyOpen(), lines, r.h.notice)
	}
	r.typeText("one")
	r.s.HandleKey(tea.KeyMsg{Type: tea.KeyCtrlJ})
	r.typeText("two")
	cmd, _ = r.key("enter")
	r.runHeld(t, cmd)
	e := onlyHeld(t, r.heldFile(t))
	if e.Text != "one\ntwo" || e.Program != tmuxdesk.ProgramOpenCode || e.Pane != "%7" || e.Process == "" {
		t.Errorf("held %+v", e)
	}
	if held, _ := r.s.HeldOf(r.cursor(t)); !held {
		t.Error("the row shows no held message")
	}
	if len(r.typed()) != 0 {
		t.Errorf("typed %q", r.typed())
	}
}

func TestAHeldMessageWaitsForOpenCodeToBeIdleAtItsBox(t *testing.T) {
	r := openCodeHeldRig(t)
	r.setScreens(t, "_7", openCodeScreen(t, "working2-120"))
	cmd, _ := r.key("r")
	r.run(t, cmd)
	r.typeText("look at the tests")
	cmd, _ = r.key("enter")
	r.runHeld(t, cmd)
	r.s.agents.Answer.Held.tried = map[string]time.Time{}
	r.s.agents.OpenCodePanes[0].State = CodexIdle
	r.setScreens(t, "_7", openCodeScreen(t, "working2-120"))
	res := r.tick(t)
	if len(res) == 0 || res[len(res)-1].wait != "sent when ag is at rest" {
		t.Errorf("tick %+v", res)
	}
	if e := onlyHeld(t, r.heldFile(t)); e.Stopped != "" {
		t.Errorf("held %+v", e)
	}
	if len(r.typed()) != 0 {
		t.Errorf("typed %q", r.typed())
	}
}

func TestOpenCodeKeepsLineBreaksAndCodexAndAntigravityGetOneLine(t *testing.T) {
	for program, want := range map[string]bool{tmuxdesk.ProgramClaude: true, tmuxdesk.ProgramOpenCode: true, tmuxdesk.ProgramCodex: false, "agy": false} {
		if keepsLines(program) != want {
			t.Errorf("%s: keeps lines %v", program, !want)
		}
		if l := replyLimit(program, true); (l == tmuxdesk.MaxMessageRunes) != want {
			t.Errorf("%s: limit %d", program, l)
		}
	}
	picks := []projectPick{{t: answerTarget{Program: tmuxdesk.ProgramOpenCode}}, {t: answerTarget{Program: tmuxdesk.ProgramCodex}}}
	if program, others, mixed := projectKinds(picks); program != tmuxdesk.ProgramOpenCode || len(others) != 1 || others[0] != "Codex" || !mixed {
		t.Errorf("project kinds %q %v %v", program, others, mixed)
	}
}

func TestAReplyThatWouldOpenOpenCodesFileListIsNotHeld(t *testing.T) {
	r := openCodeHeldRig(t)
	r.setScreens(t, "_7", openCodeScreen(t, "working2-120"))
	cmd, _ := r.key("r")
	r.run(t, cmd)
	r.typeText("look at @hel")
	cmd, _ = r.key("enter")
	if cmd != nil {
		r.runHeld(t, cmd)
	}
	if !strings.Contains(r.h.notice, "starts with @") || len(r.heldFile(t)) != 0 || !r.s.ReplyOpen() {
		t.Errorf("notice %q held %+v open %v", r.h.notice, r.heldFile(t), r.s.ReplyOpen())
	}
}
