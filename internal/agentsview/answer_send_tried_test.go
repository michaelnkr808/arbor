package agentsview

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func TestAKeySendTriedKeepsTheJustAnsweredWait(t *testing.T) {
	r := newAnswerRig(t, permScreen)
	r.s.agents.Answer.Last = lastAnswer{Pane: "%7", Block: "b", At: time.Now()}
	r.s.Update(AnswerDoneMsg{Name: "ag", Err: fmt.Errorf("%w: %w", tmuxdesk.ErrSendTried, context.Canceled), pane: "%7"})
	if r.s.agents.Answer.Last.Pane != "%7" {
		t.Errorf("the wait was dropped after a key that may have gone")
	}
}

func TestACancelDuringTheKeySendSaysItMayHaveGone(t *testing.T) {
	got := answerFailure("answer", fmt.Errorf("%w: %w", tmuxdesk.ErrSendTried, context.Canceled))
	if strings.HasPrefix(got, "Stopped before it was sent") || !strings.Contains(got, "may have reached the agent") {
		t.Errorf("got %q", got)
	}
	if got := answerFailure("answer", context.Canceled); got != "Stopped before it was sent" {
		t.Errorf("a cancel before the send: %q", got)
	}
}
