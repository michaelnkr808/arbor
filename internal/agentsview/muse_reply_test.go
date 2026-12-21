package agentsview

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func museScreen(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/muse/" + name + ".txt")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func museHeldRig(t *testing.T, state CodexState) *answerRig {
	t.Helper()
	r, _ := heldRig(t)
	codexRun(t, r, 777)
	t.Setenv("FAKE_TMUX_PANEINFO", "ag\tmuse\t100\tmuse")
	a := &r.s.agents
	a.Sessions, a.TmuxNames, a.TmuxPanes = nil, map[string]string{}, map[string]string{}
	a.BasicPanes = []CodexPane{{Name: "ag", Runtime: "muse", State: state, PaneID: "%7", Path: "/w", Created: time.Now()}}
	a.OtherOpen = true
	r.s.PointAgentsAt(programs.ByID(programs.IDMuse).RowKey("ag"))
	if row := r.cursor(t); !programs.ByRuntime(row.Runtime).IsMuse() {
		t.Fatalf("cursor row %+v", row)
	}
	return r
}

func TestMuseCodesRealScreensGiveItsRowsState(t *testing.T) {
	for name, want := range map[string]CodexState{
		"home-empty-120":    CodexIdle,
		"answered-idle-120": CodexIdle,
		"working-120":       CodexWorking,
		"trust-120":         CodexNeedsYou,
		"home-draft-120":    CodexStarting,
	} {
		read := screenReaderOf("muse")
		if read == nil {
			t.Fatal("no screen reader for Muse Code")
		}
		if got, _ := read(museScreen(t, name)); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
	if asks := screenAsksOf("muse"); asks == nil || asks(museScreen(t, "trust-120")) != "Do you trust this workspace?" {
		t.Error("the trust question is not named")
	}
	m, _, _, _ := newState(t)
	k := programs.ByID(programs.IDMuse)
	for state, want := range map[CodexState]string{
		CodexStarting: OpenCodeUnknown,
		CodexIdle:     string(CodexIdle),
		CodexWorking:  string(CodexWorking),
		CodexNeedsYou: string(CodexNeedsYou),
	} {
		row := m.basicRow(CodexPane{Name: "mu", Runtime: k.Runtime, State: state, Created: time.Now()})
		if row.State != want {
			t.Errorf("%s: row says %q, want %q", state, row.State, want)
		}
		if (state == CodexNeedsYou) != (row.Rank == RankNeedsYou) {
			t.Errorf("%s: rank %v", state, row.Rank)
		}
	}
}

func TestROnAWorkingMuseCodeAgentHoldsTheMessage(t *testing.T) {
	r := museHeldRig(t, CodexWorking)
	r.setScreens(t, "_7", museScreen(t, "working-120"))
	cmd, _ := r.key("r")
	r.run(t, cmd)
	lines := r.s.ReplyLines()
	if !r.s.ReplyOpen() || r.s.agents.Answer.Reply.Hold != holdNew || !strings.HasPrefix(lines[0], "Hold for ") {
		t.Fatalf("open %v lines %q notice %q", r.s.ReplyOpen(), lines, r.h.notice)
	}
	r.typeText("look at the tests")
	cmd, _ = r.key("enter")
	r.runHeld(t, cmd)
	e := onlyHeld(t, r.heldFile(t))
	if e.Text != "look at the tests" || e.Program != "muse" || e.Pane != "%7" || e.Process == "" {
		t.Errorf("held %+v", e)
	}
	if len(r.typed()) != 0 {
		t.Errorf("typed %q", r.typed())
	}
}

func TestAHeldMessageWaitsForMuseCodeToBeIdleAtAnEmptyBox(t *testing.T) {
	r := museHeldRig(t, CodexWorking)
	r.setScreens(t, "_7", museScreen(t, "working-120"))
	cmd, _ := r.key("r")
	r.run(t, cmd)
	r.typeText("look at the tests")
	cmd, _ = r.key("enter")
	r.runHeld(t, cmd)
	r.s.agents.Answer.Held.tried = map[string]time.Time{}
	r.s.agents.BasicPanes[0].State = CodexIdle
	r.setScreens(t, "_7", museScreen(t, "home-draft-120"))
	r.tick(t)
	if len(r.typed()) != 0 {
		t.Errorf("typed into a draft: %q", r.typed())
	}
	if e := onlyHeld(t, r.heldFile(t)); e.Stopped != "" && !strings.Contains(e.Stopped, "box") {
		t.Errorf("held %+v", e)
	}
}

func TestAOnAMuseCodeAgentNeverAnswersItsQuestion(t *testing.T) {
	r := museHeldRig(t, CodexNeedsYou)
	r.setScreens(t, "_7", museScreen(t, "trust-120"))
	cmd, _ := r.key("A")
	if cmd != nil {
		r.run(t, cmd)
	}
	if !strings.Contains(r.h.notice, "never answers Muse Code's questions") || len(r.typed()) != 0 {
		t.Errorf("notice %q typed %q", r.h.notice, r.typed())
	}
	cmd, _ = r.key("r")
	if cmd != nil {
		r.run(t, cmd)
	}
	if r.s.ReplyOpen() || len(r.typed()) != 0 || !strings.Contains(r.h.notice, "answer it in its pane") {
		t.Errorf("r on a question: open %v notice %q typed %q", r.s.ReplyOpen(), r.h.notice, r.typed())
	}
}
