package app

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func TestACloseSaysWhereItsCommandWentWhenTheAgentEndedAsItWasTyped(t *testing.T) {
	for name, c := range map[string]struct{ last, said string }{
		"on the shell's line":        {claudeEmpty + "$ " + CloseText + "\n", "the agent ended as it went in, so it is on the shell's line in its pane"},
		"the old box still stands":   {claudeTyped("x" + CloseText), "the agent ended as it went in, so the shell in its pane may have it"},
		"the old box, then a prompt": {claudeTyped("x"+CloseText) + "$ \n", "the agent ended as it went in, so the shell in its pane may have it"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newCloseEnv(t)
			selectAgent(t, r.m, "spec")
			colon(r.m, "close")
			d, log := autopilotDesk(t, claudeEmpty, claudeEmpty, c.last)
			var reads atomic.Int32
			d.ReadProcessTable = func(context.Context) (map[int]int, error) {
				if reads.Add(1) > 1 {
					return map[int]int{100: 1}, nil
				}
				return map[int]int{4242: 100, 100: 1}, nil
			}
			r.m.leadSendFn = newAutopilotSender(d).SendCommand
			r.m.closing.target = autopilotTestTarget
			closeStep(r.m, pressCmd(r.m, "y"))
			for where, text := range map[string]string{"the notice": r.m.notice, "the log": closeLogText(r.m)} {
				if !strings.Contains(text, c.said) || strings.Contains(text, "without Enter") || strings.Contains(text, "send it yourself") {
					t.Errorf("%s: %q", where, text)
				}
			}
			for _, key := range autopilotTyped(t, log) {
				if strings.HasSuffix(key, "Enter") {
					t.Errorf("Enter was pressed: %q", key)
				}
			}
			if n := maybeMarks(t, r); n != 1 {
				t.Errorf("%d maybe-sent marks", n)
			}
		})
	}
}

func TestACloseSaysWhatIsKnownWhenTheAgentEndedOrStopped(t *testing.T) {
	for _, c := range []struct {
		cause         error
		said, pressed string
	}{
		{tmuxdesk.ErrTypedAtShell, "the agent ended as it went in, so it is on the shell's line in its pane", "Arbor pressed Enter, but the agent ended, and it is on the shell's line in its pane"},
		{tmuxdesk.ErrEndedWhilePasting, "the agent ended as it went in, so the shell in its pane may have it", "Arbor pressed Enter, but the agent ended before the screen showed whether it ran"},
		{tmuxdesk.ErrEndedInBox, "the agent ended with it in its input box, before Arbor pressed Enter", "Arbor pressed Enter, but the agent ended before the screen showed whether it ran"},
		{tmuxdesk.ErrStoppedAtShell, "the agent was stopped as it went in, so it is on the shell's line in its pane", "Arbor pressed Enter, but the agent was stopped, and it is on the shell's line in its pane"},
		{tmuxdesk.ErrStoppedWhileTyping, "the agent was stopped as it went in, so the shell in its pane may have it", ""},
		{tmuxdesk.ErrPasteUnknown, "Arbor could not tell whether the agent still ran after it went in", "Arbor pressed Enter, but could not tell whether the agent still ran after that"},
		{context.Canceled, "may be running there: Arbor's typing was cut short after it went in", "may be running there: Arbor pressed Enter, and was cut short before the screen showed whether it ran"},
	} {
		if got := closeMaybeWhy(maybeSentError{cause: c.cause}); got != c.said {
			t.Errorf("%v: %q, want %q", c.cause, got, c.said)
		}
		if got := closeMaybeWhy(maybeSentError{cause: fmt.Errorf("%w: %w", tmuxdesk.ErrEnterPressed, c.cause)}); c.pressed != "" && got != c.pressed {
			t.Errorf("%v, Enter pressed: %q, want %q", c.cause, got, c.pressed)
		}
	}
}
