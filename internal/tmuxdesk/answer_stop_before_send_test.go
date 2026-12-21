package tmuxdesk

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
)

type afterCaptureCtx struct {
	context.Context
	log string
}

func (c afterCaptureCtx) Err() error {
	b, _ := os.ReadFile(c.log)
	if strings.Contains(string(b), "capture-pane") {
		return context.Canceled
	}
	return nil
}

func TestAStopAfterTheScreenCheckIsNotSendTried(t *testing.T) {
	d, log := answerDesk(t, claudeBashPrompt)
	ctx := afterCaptureCtx{Context: context.Background(), log: log}
	_, err := d.AnswerChoice(ctx, agTarget, promptOf(claudeBashPrompt), 1)
	if !errors.Is(err, context.Canceled) || errors.Is(err, ErrSendTried) {
		t.Errorf("err %v, want a plain cancel", err)
	}
	if got := typed(t, log); len(got) != 0 {
		t.Errorf("typed %q", got)
	}
	for _, c := range calls(t, log) {
		if c[0] == "if-shell" {
			t.Errorf("the send was started: %q", c)
		}
	}
}
