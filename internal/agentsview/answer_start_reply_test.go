package agentsview

import (
	"errors"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

const replyStart = "Thu Dec 10 17:00:00 2026"

func startsFor(pids ...int) func(int) (string, error) {
	return func(pid int) (string, error) {
		for _, p := range pids {
			if p == pid {
				return replyStart, nil
			}
		}
		return "", errors.New("no such process")
	}
}

func TestAReplyIsSentWhenAPollBetweenRAndEnterSawTheCardDifferently(t *testing.T) {
	for name, c := range map[string]struct{ chosen, sent string }{
		"chosen with its start, a poll then missed the card": {replyStart, ""},
		"chosen without a start, a poll then read the card":  {"", replyStart},
	} {
		t.Run(name, func(t *testing.T) {
			r := newAnswerRig(t, idleClaudeScreen)
			r.s.desk.ReadStart = startsFor(4242)
			r.s.agents.restore.starts = map[string]string{"s1": c.chosen}
			cmd, _ := r.key("r")
			r.run(t, cmd)
			r.typeText("hello")
			r.s.agents.restore.starts = map[string]string{"s1": c.sent}
			r.setScreens(t, "_7", idleClaudeScreen, typedClaude("hello"))
			cmd, _ = r.key("enter")
			r.run(t, cmd)
			got := r.typed()
			if strings.Contains(r.h.notice, "changed") || len(got) == 0 || got[len(got)-1] != "send-keys -t %7 Enter" {
				t.Errorf("notice %q typed %q", r.h.notice, got)
			}
		})
	}
}

func TestAReplyToAPidThatStartedAgainIsStillRefusedAtSendTime(t *testing.T) {
	r := newAnswerRig(t, idleClaudeScreen)
	r.s.desk.ReadStart = func(int) (string, error) { return "Thu Dec 10 17:05:00 2026", nil }
	r.s.agents.restore.starts = map[string]string{"s1": replyStart}
	cmd, _ := r.key("r")
	r.run(t, cmd)
	r.typeText("hello")
	r.s.agents.restore.starts = map[string]string{}
	if cmd, _ = r.key("enter"); cmd != nil {
		r.run(t, cmd)
	}
	if got := r.typed(); len(got) != 0 {
		t.Errorf("typed into a pid that started again: %q (notice %q)", got, r.h.notice)
	}
}

func TestAReplyWhoseProcessCouldNotBeCheckedSaysSoAndTypesNothing(t *testing.T) {
	r := newAnswerRig(t, idleClaudeScreen)
	r.s.desk.ReadStart = startsFor()
	r.s.agents.restore.starts = map[string]string{"s1": replyStart}
	cmd, _ := r.key("r")
	r.run(t, cmd)
	r.typeText("hello")
	cmd, _ = r.key("enter")
	r.run(t, cmd)
	if got := r.typed(); len(got) != 0 {
		t.Errorf("typed %q", got)
	}
	if !strings.HasPrefix(r.h.notice, "Arbor couldn't check the agent's process just now; nothing was typed, try again in a moment") {
		t.Errorf("notice %q", r.h.notice)
	}
}

func TestAReplyOpenedWithoutAStartIsRefusedWhenTheCurrentStartDisagreesWithPs(t *testing.T) {
	r := newAnswerRig(t, idleClaudeScreen)
	r.s.desk.ReadStart = func(int) (string, error) { return "Thu Dec 10 17:05:00 2026", nil }
	r.s.agents.restore.starts = map[string]string{}
	cmd, _ := r.key("r")
	r.run(t, cmd)
	r.typeText("hello")
	r.s.agents.restore.starts = map[string]string{"s1": replyStart}
	r.setScreens(t, "_7", idleClaudeScreen, typedClaude("hello"))
	if cmd, _ = r.key("enter"); cmd != nil {
		r.run(t, cmd)
	}
	if got := r.typed(); len(got) != 0 {
		t.Errorf("typed into a pid whose listed start disagrees with ps: %q (notice %q)", got, r.h.notice)
	}
}

func TestAHeldMessageStaysHeldWhenItsAgentsProcessCouldNotBeChecked(t *testing.T) {
	r, now := heldRig(t)
	r.s.desk.ReadStart = startsFor()
	r.s.agents.restore.starts = map[string]string{"s1": replyStart}
	r.hold(t, "after the check")
	r.setScreens(t, "_7", idleClaudeScreen)
	r.tick(t)
	if r.pastes() != 0 {
		t.Fatalf("typed %q", r.calls())
	}
	if e := onlyHeld(t, r.heldFile(t)); e.Refused != "" || e.Stopped != "" || e.Why != "" || e.State != workspace.HeldWaiting {
		t.Errorf("held %+v", e)
	}
	r.s.desk.ReadStart = startsFor(4242)
	*now = now.Add(time.Minute)
	r.setScreens(t, "_7", idleClaudeScreen, idleClaudeScreen, typedClaude("after the check"))
	r.tick(t)
	if r.pastes() != 1 || !strings.HasPrefix(r.h.notice, "Sent the held message") {
		t.Errorf("notice %q calls %q", r.h.notice, r.calls())
	}
}

func TestAnswerAllKeepsTheStartFromWhenItWasOffered(t *testing.T) {
	const later = "Thu Dec 10 17:05:00 2026"
	r := newAllRig(t, map[string][]string{"_8": {choiceScreen}, "_9": {choiceOther}})
	r.s.desk.ReadStart = func(pid int) (string, error) {
		if pid == 4343 {
			return later, nil
		}
		return replyStart, nil
	}
	r.s.agents.restore.starts = map[string]string{"s1": replyStart, "s2": replyStart, "s3": replyStart}
	r.answerFirst(t, "1")
	if !r.s.AnswerAllPending() {
		t.Fatalf("no offer; notice %q", r.h.notice)
	}
	r.s.agents.restore.starts = map[string]string{"s1": replyStart, "s2": later, "s3": replyStart}
	r.s.AnswerAllLines(80, 30)
	cmd, _ := r.s.AnswerAllKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
	r.settle(t, cmd)
	if got := r.typedInto("%8"); len(got) != 0 {
		t.Errorf("typed into a pid that started again after the offer: %q (notice %q)", got, r.h.notice)
	}
}

func TestAnswerAllAnswersAnAgentWhoseCardAPollMissedAfterTheOffer(t *testing.T) {
	r := newAllRig(t, map[string][]string{"_8": {choiceScreen}, "_9": {choiceOther}})
	r.s.desk.ReadStart = startsFor(4242, 4343, 4444)
	r.s.agents.restore.starts = map[string]string{"s1": replyStart, "s2": replyStart, "s3": replyStart}
	r.answerFirst(t, "1")
	if !r.s.AnswerAllPending() {
		t.Fatalf("no offer; notice %q", r.h.notice)
	}
	r.s.agents.restore.starts = map[string]string{}
	r.s.AnswerAllLines(80, 30)
	cmd, _ := r.s.AnswerAllKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
	r.settle(t, cmd)
	if got := r.typedInto("%8"); len(got) != 1 || got[0] != "send-keys -t %8 -l -- 1" {
		t.Errorf("typed into %%8: %q (notice %q)", got, r.h.notice)
	}
	if r.h.notice != "Answered 1 of 1 (s2): 1 Not now" {
		t.Errorf("notice %q", r.h.notice)
	}
}
