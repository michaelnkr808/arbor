package tmuxdesk

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"
)

const (
	codexDraftScreen = "  gpt\n\n› fix the login page\n\n  ? for shortcuts\n"
	codexDimScreen   = "  gpt\n\n› \x1b[2mExplain this codebase\x1b[0m\n\n  ? for shortcuts\n"
)

func TestSendFirstMessageNeverJoinsWhatThePersonTypes(t *testing.T) {
	for name, c := range map[string]struct {
		screen, mode string
		want         error
	}{
		"a draft":   {codexDraftScreen, "0", ErrBoxNotEmpty},
		"copy mode": {idleScreen, "1", ErrPaneInMode},
	} {
		d, log := codexDesk(t, c.screen)
		t.Setenv("FAKE_TMUX_INMODE", c.mode)
		if err := d.SendFirstMessage(context.Background(), "cx", "Be the lead.", 50*time.Millisecond); !errors.Is(err, c.want) {
			t.Errorf("%s: err %v, want %v", name, err, c.want)
		}
		for _, call := range calls(t, log) {
			if call[0] == "send-keys" {
				t.Errorf("%s: typed %q", name, call)
			}
		}
	}
}

func TestSendFirstMessageGoesInOnceTheBoxIsEmptyAgain(t *testing.T) {
	d, log := codexDesk(t, codexDraftScreen)
	capture := os.Getenv("FAKE_TMUX_CAPTURE")
	go func() {
		time.Sleep(60 * time.Millisecond)
		_ = os.WriteFile(capture, []byte(codexDimScreen), 0o644)
	}()
	if err := d.SendFirstMessage(context.Background(), "cx", "Hello", 3*time.Second); err != nil {
		t.Fatal(err)
	}
	typed := 0
	for _, c := range calls(t, log) {
		if c[0] == "send-keys" || c[0] == "set-buffer" {
			typed++
		}
	}
	if typed != 2 {
		t.Errorf("%d keys calls, want the text and Enter", typed)
	}
}
