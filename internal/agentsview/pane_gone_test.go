package agentsview

import (
	"errors"
	"testing"
)

func TestAReplyToAnAgentWhosePaneIsGoneSaysItEnded(t *testing.T) {
	r := newAnswerRig(t, idleClaudeScreen)
	r.s.Update(ReplyProbeMsg{Who: answerTarget{Name: "ag", Shown: "helper-2"}, Err: errors.New("tmux capture-pane: can't find pane: %6")})
	if r.h.notice != "helper-2 has ended; nothing was typed" {
		t.Errorf("notice %q", r.h.notice)
	}
}
