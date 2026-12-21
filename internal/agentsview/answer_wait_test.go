package agentsview

import (
	"errors"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
)

func captureCalls(r *answerRig) int {
	n := 0
	for _, c := range r.calls() {
		if strings.HasPrefix(c, "capture-pane") {
			n++
		}
	}
	return n
}

func TestAWaitsForTheScreenThenOpensTheChoices(t *testing.T) {
	r := newAnswerRig(t, permScreen)
	cmd, used := r.key("A")
	if !used || cmd == nil {
		t.Fatalf("A before the read: used %v, command %v; notice %q", used, cmd != nil, r.h.notice)
	}
	if !strings.HasPrefix(r.h.notice, "Reading ") || !strings.HasSuffix(r.h.notice, "'s screen") {
		t.Errorf("notice while waiting = %q", r.h.notice)
	}
	if r.s.agents.Answer.Mode.On {
		t.Error("answer mode opened before the screen was read")
	}
	r.run(t, cmd)
	if !r.s.agents.Answer.Mode.On || r.h.notice != "Press 1-3 to answer, Esc to cancel" {
		t.Errorf("after the read: mode %v, notice %q", r.s.agents.Answer.Mode.On, r.h.notice)
	}
	if r.s.agents.Answer.Read.On {
		t.Error("still waiting after the read")
	}
}

func TestAWaitsThenSaysThereAreNoOptions(t *testing.T) {
	r := newAnswerRig(t, idleClaudeScreen)
	cmd, _ := r.key("A")
	if cmd == nil {
		t.Fatalf("A before the read started no read; notice %q", r.h.notice)
	}
	r.run(t, cmd)
	if r.s.agents.Answer.Mode.On || r.h.notice != "No numbered options to answer here" {
		t.Errorf("mode %v, notice %q", r.s.agents.Answer.Mode.On, r.h.notice)
	}
}

func TestADigitWhileWaitingAnswersNothing(t *testing.T) {
	r := newAnswerRig(t, permScreen)
	cmd, _ := r.key("A")
	if cmd == nil {
		t.Fatalf("no read; notice %q", r.h.notice)
	}
	dcmd, used := r.key("1")
	if !used || dcmd != nil || !strings.Contains(r.h.notice, "nothing was pressed") {
		t.Errorf("digit while waiting: used %v, command %v, notice %q", used, dcmd != nil, r.h.notice)
	}
	r.run(t, cmd)
	if len(r.typed()) != 0 {
		t.Errorf("typed %q for a digit before the options were seen", r.typed())
	}
	if !r.s.agents.Answer.Mode.On {
		t.Error("the read did not open the choices after the swallowed digit")
	}
}

func TestASecondAWhileWaitingStartsNoSecondRead(t *testing.T) {
	r := newAnswerRig(t, permScreen)
	cmd, _ := r.key("A")
	again, used := r.key("A")
	if !used || again != nil || !strings.HasPrefix(r.h.notice, "Still reading ") {
		t.Errorf("second A: used %v, command %v, notice %q", used, again != nil, r.h.notice)
	}
	r.run(t, cmd)
	if n := captureCalls(r); n != 1 {
		t.Errorf("%d captures, want 1", n)
	}
	if !r.s.agents.Answer.Mode.On {
		t.Error("the choices did not open")
	}
}

func TestEscWhileWaitingCancelsTheWait(t *testing.T) {
	r := newAnswerRig(t, permScreen)
	cmd, _ := r.key("A")
	if _, used := r.key("esc"); !used || r.s.agents.Answer.Read.On || !strings.HasPrefix(r.h.notice, "Stopped waiting") {
		t.Errorf("Esc: waiting %v, notice %q", r.s.agents.Answer.Read.On, r.h.notice)
	}
	r.run(t, cmd)
	if r.s.agents.Answer.Mode.On {
		t.Error("the choices opened after Esc cancelled the wait")
	}
}

func TestACursorMoveWhileWaitingCancelsTheWait(t *testing.T) {
	r := newAnswerRig(t, permScreen)
	cmd, _ := r.key("A")
	r.key("j")
	if r.s.agents.Answer.Read.On {
		t.Error("still waiting after a cursor move")
	}
	r.run(t, cmd)
	if r.s.agents.Answer.Mode.On {
		t.Error("the choices opened after the cursor moved")
	}
}

func TestAFailedReadWhileWaitingSaysSo(t *testing.T) {
	r := newAnswerRig(t, permScreen)
	r.key("A")
	r.s.Update(PreviewMsg{Name: "ag", Pane: "%7", Err: errors.New("tmux is gone")})
	if r.s.agents.Answer.Read.On || r.s.agents.Answer.Mode.On || !strings.Contains(r.h.notice, "Could not read") || !strings.Contains(r.h.notice, "tmux is gone") {
		t.Errorf("waiting %v, mode %v, notice %q", r.s.agents.Answer.Read.On, r.s.agents.Answer.Mode.On, r.h.notice)
	}
}

func TestAWaitReadsAgainWhenTheReadInFlightWasForAnotherRow(t *testing.T) {
	r := newAnswerRig(t, permScreen)
	r.s.agents.Preview.Busy = true
	cmd, _ := r.key("A")
	if cmd != nil || !r.s.agents.Answer.Read.On {
		t.Fatalf("with a read in flight: command %v, waiting %v", cmd != nil, r.s.agents.Answer.Read.On)
	}
	again, _ := r.s.Update(PreviewMsg{Name: "other", Pane: "%9", Text: "x"})
	if again == nil {
		t.Fatal("the old read came back and nothing read this row")
	}
	r.run(t, again)
	if !r.s.agents.Answer.Mode.On {
		t.Errorf("the choices did not open; notice %q", r.h.notice)
	}
}

func TestAWaitEndsWhenTheReadItWaitsForNeverAnswers(t *testing.T) {
	r := newAnswerRig(t, permScreen)
	t.Setenv("FAKE_TMUX_SLEEP", "30")
	r.s.desk.Timeout = 200 * time.Millisecond
	cmd, _ := r.key("A")
	if cmd == nil || !r.s.agents.Answer.Read.On {
		t.Fatalf("no read to wait for; notice %q", r.h.notice)
	}
	got := make(chan tea.Msg, 1)
	go func() { got <- cmd() }()
	var msg tea.Msg
	select {
	case msg = <-got:
	case <-time.After(20 * time.Second):
		t.Fatal("the read neither answered nor failed")
	}
	r.s.Update(msg)
	if r.s.agents.Answer.Read.On || r.s.agents.Answer.Mode.On || !strings.Contains(r.h.notice, "Could not read") {
		t.Errorf("waiting %v, mode %v, notice %q", r.s.agents.Answer.Read.On, r.s.agents.Answer.Mode.On, r.h.notice)
	}
}

func TestAWaitDoesNotStartWhenNoReadCanRun(t *testing.T) {
	r := newAnswerRig(t, permScreen)
	r.h.view = common.ViewSettings
	cmd, _ := r.key("A")
	if cmd != nil || r.s.agents.Answer.Read.On || !strings.HasPrefix(r.h.notice, "Can't read ") {
		t.Errorf("command %v, waiting %v, notice %q", cmd != nil, r.s.agents.Answer.Read.On, r.h.notice)
	}
}

func TestAKeyThatEndsTheChoicesTakesThePressLineDown(t *testing.T) {
	r := newAnswerRig(t, permScreen)
	cmd, _ := r.key("A")
	r.run(t, cmd)
	if !r.s.agents.Answer.Mode.On {
		t.Fatalf("choices not open: %q", r.h.notice)
	}
	r.key("d")
	if r.s.agents.Answer.Mode.On || strings.HasPrefix(r.h.notice, "Press ") {
		t.Errorf("mode %v, notice %q", r.s.agents.Answer.Mode.On, r.h.notice)
	}
}
