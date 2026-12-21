package agentsview

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

func TestAnAnswerAllStoppedDuringTheSendSaysItMayHaveAnswered(t *testing.T) {
	r := newAllRig(t, map[string][]string{"_8": {choiceScreen}})
	r.answerFirst(t, "1")
	if !r.s.AnswerAllOn() {
		t.Fatalf("no offer; notice %q", r.h.notice)
	}
	bin, err := filepath.Abs("../tmuxdesk/testdata/fake-tmux-slow-digit.sh")
	if err != nil {
		t.Fatal(err)
	}
	r.s.desk.TmuxBin = bin
	ctx, cancel := context.WithTimeout(context.Background(), 700*time.Millisecond)
	defer cancel()
	r.s.agents.Ctx = ctx
	r.s.AnswerAllLines(80, 30)
	cmd, used := r.s.AnswerAllKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
	if !used {
		t.Fatal("y was not taken")
	}
	r.settle(t, cmd)
	if !strings.Contains(r.h.notice, "may have answered: s2") || strings.Contains(r.h.notice, "skipped: s2") {
		t.Errorf("notice %q", r.h.notice)
	}
}

func TestAnAnswerAllWhoseSendFailedSaysWhy(t *testing.T) {
	r := newAllRig(t, map[string][]string{"_8": {choiceScreen}})
	r.answerFirst(t, "1")
	bin, err := filepath.Abs("../tmuxdesk/testdata/fake-tmux-fail-digit.sh")
	if err != nil {
		t.Fatal(err)
	}
	r.s.desk.TmuxBin = bin
	r.s.AnswerAllLines(80, 30)
	cmd, _ := r.s.AnswerAllKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
	r.settle(t, cmd)
	if !strings.Contains(r.h.notice, "may have answered: s2") || !strings.Contains(r.h.notice, "lost server") || strings.Contains(r.h.notice, "stopped") {
		t.Errorf("notice %q", r.h.notice)
	}
}

func TestAnAnswerAllStoppedBeforeTheSendStillSaysStoppedFirst(t *testing.T) {
	r := newAllRig(t, map[string][]string{"_8": {choiceScreen}})
	r.answerFirst(t, "1")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r.s.agents.Ctx = ctx
	r.s.AnswerAllLines(80, 30)
	cmd, _ := r.s.AnswerAllKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
	r.settle(t, cmd)
	if !strings.Contains(r.h.notice, "skipped: s2 (Arbor stopped first)") {
		t.Errorf("notice %q", r.h.notice)
	}
}
