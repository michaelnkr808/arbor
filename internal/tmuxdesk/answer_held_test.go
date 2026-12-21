package tmuxdesk

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The reason a screen is not ready, as a value (held messages wait on a
// working agent and never go to one that asks).
func TestReplyReadinessReasons(t *testing.T) {
	box := "\n────────────────────────────────\n❯ \n────────────────────────────────\n  ? for shortcuts\n"
	cases := []struct {
		name, screen string
		want         NotReady
	}{
		{"at rest", box, Ready},
		{"working", box + "✻ Working (3s · esc to interrupt)\n", NotReadyWorking},
		{"asking", " Do you want to proceed?\n ❯ 1. Yes\n   2. No\n Esc to cancel · Tab to amend\n", NotReadyAsking},
		{"menu", "\n────────────────────────────────\n❯ /model\n────────────────────────────────\n Enter to select · Esc to cancel\n", NotReadyMenu},
		{"no input line", "~/code $ ls\n", NotReadyNoInput},
	}
	for _, c := range cases {
		got, why := ReplyReadiness(c.screen, ProgramClaude)
		if got != c.want {
			t.Errorf("%s: %v (%q), want %v", c.name, got, why, c.want)
		}
		if ok, _ := ReplyReady(c.screen, ProgramClaude); ok != (c.want == Ready) {
			t.Errorf("%s: ReplyReady %v", c.name, ok)
		}
	}
}

// list-clients' lines: each client's active pane; anything else is not a pane.
func TestParseActivePanes(t *testing.T) {
	got := parseActivePanes("%3\n%12\n\nnot-a-pane\n%3\n")
	if len(got) != 2 || !got["%3"] || !got["%12"] {
		t.Errorf("panes %v", got)
	}
}

// A pane in copy mode takes a paste for the program but Enter for the mode
// (checked on tmux 3.6b): a reply is refused before anything is typed.
func TestReplyRefusedWhileThePaneIsInCopyMode(t *testing.T) {
	d, log := answerDesk(t, claudeIdle, typedIdle("hello"))
	t.Setenv("FAKE_TMUX_INMODE", "1")
	_, err := d.ReplyMessage(context.Background(), agTarget, ProgramClaude, "hello")
	if !errors.Is(err, ErrPaneInMode) || errors.Is(err, ErrPasteTried) {
		t.Errorf("err %v", err)
	}
	if got := pasteCalls(t, log); len(got) != 0 {
		t.Errorf("typed %q", got)
	}
}

// A digit typed into a pane in copy mode goes to the mode, not to the
// program: the answer is refused before anything is typed.
func TestAnswerRefusedWhileThePaneIsInCopyMode(t *testing.T) {
	screen := realScreen(t, timerLate)
	d, log := answerDesk(t, screen)
	t.Setenv("FAKE_TMUX_INMODE", "1")
	if _, err := d.AnswerChoice(context.Background(), agTarget, promptOf(screen), 1); !errors.Is(err, ErrPaneInMode) {
		t.Errorf("err %v, want ErrPaneInMode", err)
	}
	if got := pasteCalls(t, log); len(got) != 0 {
		t.Errorf("typed %q", got)
	}
}

// Once the paste was tried, every error says so (the text may be in the
// box); a refusal before it does not.
func TestReplyErrorsSayWhetherThePasteWasTried(t *testing.T) {
	t.Run("the paste fails", func(t *testing.T) {
		d, _ := answerDesk(t, claudeIdle)
		t.Setenv("FAKE_TMUX_FAIL_PASTE", "1")
		if _, err := d.ReplyMessage(context.Background(), agTarget, ProgramClaude, "hi"); !errors.Is(err, ErrPasteTried) || errors.Is(err, ErrLeftInBox) {
			t.Errorf("err %v", err)
		}
	})
	t.Run("cancelled while the text loads", func(t *testing.T) {
		d, _ := answerDesk(t, claudeIdle)
		cancelWhileTheTextLoads(t, d)
	})
	t.Run("cancelled while the text loads, on a slow tmux", func(t *testing.T) {
		d, _ := answerDesk(t, claudeIdle)
		slowTmux(t, d, "0.12")
		cancelWhileTheTextLoads(t, d)
	})
	t.Run("left in the box", func(t *testing.T) {
		d, _ := answerDesk(t, claudeIdle, claudeIdle)
		if _, err := d.ReplyMessage(context.Background(), agTarget, ProgramClaude, "hi"); !errors.Is(err, ErrPasteTried) || !errors.Is(err, ErrLeftInBox) {
			t.Errorf("err %v", err)
		}
	})
	t.Run("refused before", func(t *testing.T) {
		d, _ := answerDesk(t, typedIdle("a draft"))
		if _, err := d.ReplyMessage(context.Background(), agTarget, ProgramClaude, "hi"); !errors.Is(err, ErrBoxNotEmpty) || errors.Is(err, ErrPasteTried) {
			t.Errorf("err %v", err)
		}
	})
}

func cancelWhileTheTextLoads(t *testing.T, d *Desk) {
	t.Helper()
	loaded := filepath.Join(t.TempDir(), "loaded")
	t.Setenv("FAKE_TMUX_STDIN", loaded)
	t.Setenv("FAKE_TMUX_SLOW_LOAD", "5")
	text := linesOf(30, 400)
	want, _ := CleanMessage(text)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	watched := make(chan struct{})
	go func() {
		defer close(watched)
		tick := time.NewTicker(10 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-done:
				return
			case <-tick.C:
			}
			if b, err := os.ReadFile(loaded); err == nil && string(b) == want {
				cancel()
				return
			}
		}
	}()
	_, err := d.ReplyMessage(ctx, agTarget, ProgramClaude, text)
	close(done)
	<-watched
	var tmuxErr *Error
	if !errors.Is(err, ErrPasteTried) || !errors.As(err, &tmuxErr) || tmuxErr.Op != "load-buffer" {
		t.Errorf("err %v", err)
	}
}

func slowTmux(t *testing.T, d *Desk, delay string) {
	t.Helper()
	wrapper := filepath.Join(t.TempDir(), "slow-tmux.sh")
	script := "#!/bin/sh\nsleep \"$SLOW_TMUX_DELAY\"\nexec \"$SLOW_TMUX_REAL\" \"$@\"\n"
	if err := os.WriteFile(wrapper, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SLOW_TMUX_DELAY", delay)
	t.Setenv("SLOW_TMUX_REAL", d.TmuxBin)
	d.TmuxBin = wrapper
}
