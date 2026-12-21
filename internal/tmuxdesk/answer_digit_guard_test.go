package tmuxdesk

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func guardedDigit(t *testing.T, log, digit string) []string {
	t.Helper()
	for _, c := range calls(t, log) {
		if c[0] == "if-shell" && strings.Contains(strings.Join(c, " "), "send-keys -t %7 -l -- "+digit) {
			return c
		}
	}
	return nil
}

func TestTheDigitGoesThroughTheGuard(t *testing.T) {
	d, log := answerDesk(t, claudeBashPrompt)
	if _, err := d.AnswerChoice(context.Background(), agTarget, promptOf(claudeBashPrompt), 4); err != nil {
		t.Fatal(err)
	}
	c := guardedDigit(t, log, "4")
	if len(c) != 6 || c[3] != "kill -0 4242" || !strings.Contains(c[4], "#{==:#{pane_current_command},claude}") || !strings.Contains(c[4], pasteCheck) {
		t.Errorf("the digit call %q", c)
	}
}

func TestADigitTheGuardRefusesIsNotTyped(t *testing.T) {
	for _, c := range []struct {
		name  string
		reads int32
		want  error
	}{
		{"the agent still runs", 99, ErrScreenChanged},
		{"the agent ended", 1, ErrNotAgent},
	} {
		d, log := answerDesk(t, claudeBashPrompt)
		goneAfter(d, c.reads)
		bin, err := filepath.Abs("testdata/fake-tmux-refuse-digit.sh")
		if err != nil {
			t.Fatal(err)
		}
		d.TmuxBin = bin
		label, err := d.AnswerChoice(context.Background(), agTarget, promptOf(claudeBashPrompt), 1)
		if !errors.Is(err, c.want) || label != "" {
			t.Errorf("%s: label %q, err %v, want %v", c.name, label, err, c.want)
		}
		if got := typed(t, log); len(got) != 0 {
			t.Errorf("%s: typed %q", c.name, got)
		}
		if guardedDigit(t, log, "1") == nil {
			t.Errorf("%s: no guarded digit call", c.name)
		}
	}
}
