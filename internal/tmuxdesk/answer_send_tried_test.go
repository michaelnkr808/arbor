package tmuxdesk

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestADigitCancelledWhileSentIsSendTried(t *testing.T) {
	d, _ := answerDesk(t, claudeBashPrompt)
	bin, err := filepath.Abs("testdata/fake-tmux-slow-digit.sh")
	if err != nil {
		t.Fatal(err)
	}
	d.TmuxBin = bin
	ctx, cancel := context.WithTimeout(context.Background(), 700*time.Millisecond)
	defer cancel()
	_, err = d.AnswerChoice(ctx, agTarget, promptOf(claudeBashPrompt), 1)
	if !errors.Is(err, ErrSendTried) {
		t.Errorf("err %v, want ErrSendTried", err)
	}
}

func TestATrustEnterCancelledWhileSentIsSendTried(t *testing.T) {
	d, _ := answerDesk(t, claudeTrustReal)
	t.Setenv("FAKE_TMUX_SLOW_ENTER", "5")
	ctx, cancel := context.WithTimeout(context.Background(), 700*time.Millisecond)
	defer cancel()
	_, err := d.AnswerChoice(ctx, agTarget, promptOf(claudeTrustReal), 1)
	if !errors.Is(err, ErrSendTried) {
		t.Errorf("err %v, want ErrSendTried", err)
	}
}

func TestACancelBeforeTheSendIsNotSendTried(t *testing.T) {
	d, _ := answerDesk(t, claudeBashPrompt)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := d.AnswerChoice(ctx, agTarget, promptOf(claudeBashPrompt), 1); err == nil || errors.Is(err, ErrSendTried) {
		t.Errorf("err %v", err)
	}
}
