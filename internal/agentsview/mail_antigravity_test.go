package agentsview

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

const agyBoxRule = "────────────────────────────────────────────────────────────────────────────────"

func agyRig(t *testing.T, state CodexState) (*answerRig, *time.Time) {
	t.Helper()
	r, now := heldRig(t)
	project := r.cursor(t).ProjectID
	codexRun(t, r, 777)
	t.Setenv("FAKE_TMUX_PANEINFO", "ag\tagy\t100\tagy")
	a := &r.s.agents
	a.Sessions, a.TmuxNames, a.TmuxPanes = nil, map[string]string{}, map[string]string{}
	a.BasicPanes = []CodexPane{{Name: "ag", Runtime: programs.ByID(programs.IDAntigravity).Runtime, State: state, PaneID: "%7", Path: "/w", ProjectID: project, Found: true}}
	a.OtherOpen = true
	r.s.PointAgentsAt(programs.ByID(programs.IDAntigravity).RowKey("ag"))
	if row := r.cursor(t); !programs.ByRuntime(row.Runtime).IsAntigravity() {
		t.Fatalf("cursor row %+v", row)
	}
	return r, now
}

func agyIdleBox(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("testdata/antigravity/01b-after-trust.txt")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

const agyBusyScreen = "\n  Generating...\n\nesc to cancel · Gemini 4 Hydrogen · high\n"

func agyBoxWith(text string) string {
	return "\n" + agyBoxRule + "\n> " + text + "\n" + agyBoxRule + "\n                                                 auto · Gemini 4 Hydrogen · high\n"
}

func TestMailToAWorkingAntigravityAgentIsHeldAndSentOnceItShowsIdle(t *testing.T) {
	r, _ := agyRig(t, CodexWorking)
	project := r.cursor(t).ProjectID
	r.postMail(t, project, "please run the tests", time.Now())
	r.setScreens(t, "_7", agyBusyScreen)
	r.tick(t)
	r.tick(t)
	if mail, all := r.mailFile(t), r.heldFile(t); len(mail) != 1 || len(all) != 0 || len(r.typed()) != 0 {
		t.Fatalf("while working: mail %+v, held %+v, typed %q", mail, all, r.typed())
	}

	r.s.agents.BasicPanes[0].State = CodexIdle
	want := MailText("lead", "please run the tests")
	r.setScreens(t, "_7", agyIdleBox(t), agyIdleBox(t), agyIdleBox(t), agyBoxWith(want), agyBoxWith(want), agyBoxWith(want))
	r.tick(t)
	if all := r.heldFile(t); len(all) == 1 {
		if e := onlyHeld(t, all); e.From != "lead" || e.Process == "" || !strings.Contains(e.Text, "please run the tests") {
			t.Errorf("held %+v", e)
		}
	}
	r.tick(t)
	got := r.typed()
	if len(got) == 0 || got[len(got)-1] != "send-keys -t %7 Enter" || !strings.Contains(strings.Join(r.calls(), "\n"), "load-buffer") {
		t.Fatalf("typed %q, calls %q, notice %q", got, r.calls(), r.h.notice)
	}
	if all, mail := r.heldFile(t), r.mailFile(t); len(all) != 0 || len(mail) != 0 {
		t.Errorf("left: held %+v, mail %+v", all, mail)
	}
	n := len(r.typed())
	r.tick(t)
	if len(r.typed()) != n {
		t.Errorf("sent twice: %q", r.typed())
	}
}

func TestMailWaitsWhileAnAntigravityAgentWorksEvenIfItsPollStateLags(t *testing.T) {
	r, _ := agyRig(t, CodexIdle)
	project := r.cursor(t).ProjectID
	r.postMail(t, project, "later", time.Now())
	r.setScreens(t, "_7", agyBusyScreen)
	for range 3 {
		r.tick(t)
	}
	if len(r.typed()) != 0 {
		t.Errorf("typed while working: %q", r.typed())
	}
	for _, e := range r.heldFile(t) {
		if e.Stopped != "" {
			t.Errorf("held %+v", e)
		}
	}
}

func TestAnAntigravityAgentIsReachedByArborSend(t *testing.T) {
	if !workspace.MailProgram(programs.ByID(programs.IDAntigravity).Program) {
		t.Fatal("arbor send does not reach Antigravity")
	}
}

func TestROnAWorkingAntigravityAgentHoldsTheMessageUntilItIsIdle(t *testing.T) {
	r, _ := agyRig(t, CodexWorking)
	r.setScreens(t, "_7", agyBusyScreen)
	cmd, _ := r.key("r")
	r.run(t, cmd)
	if !r.s.ReplyOpen() || r.s.agents.Answer.Reply.Hold != holdNew {
		t.Fatalf("no box to hold the message; notice %q", r.h.notice)
	}
	r.typeText("look at the tests")
	cmd, _ = r.key("enter")
	r.runHeld(t, cmd)
	e := onlyHeld(t, r.heldFile(t))
	if e.Text != "look at the tests" || e.Program != programs.ByID(programs.IDAntigravity).Program || e.Pane != "%7" || e.Process == "" {
		t.Errorf("held %+v", e)
	}
	if len(r.typed()) != 0 {
		t.Errorf("typed while working: %q", r.typed())
	}
	r.s.agents.Answer.Held.tried = map[string]time.Time{}
	r.s.agents.BasicPanes[0].State = CodexIdle
	want := "look at the tests"
	r.setScreens(t, "_7", agyIdleBox(t), agyIdleBox(t), agyIdleBox(t), agyBoxWith(want), agyBoxWith(want), agyBoxWith(want))
	r.tick(t)
	r.tick(t)
	got := r.typed()
	if len(got) == 0 || got[len(got)-1] != "send-keys -t %7 Enter" {
		t.Fatalf("typed %q, notice %q", got, r.h.notice)
	}
	if all := r.heldFile(t); len(all) != 0 {
		t.Errorf("left: %+v", all)
	}
}
