package agentsview

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

const (
	stoppedOnTheLine = "zsh: suspended  claude\nmy-shell$ echo hi\n"
	stoppedUnseen    = "zsh: suspended  claude\n"
)

func (r *answerRig) stopsAfterThePaste(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	script := `#!/bin/sh
if [ -e '` + dir + `/pasted' ]; then
	FAKE_TMUX_PANEINFO=$(printf 'ag\tzsh\t100\tclaude')
	export FAKE_TMUX_PANEINFO
fi
case "$*" in *paste-buffer*) : > '` + dir + `/pasted' ;; esac
exec '` + r.s.desk.TmuxBin + `' "$@"
`
	r.s.desk.TmuxBin = filepath.Join(dir, "tmux")
	if err := os.WriteFile(r.s.desk.TmuxBin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
}

func saysStopped(t *testing.T, where, text, want string) {
	t.Helper()
	if !strings.Contains(text, want) || strings.Contains(text, "ended") || strings.Contains(text, "input box") {
		t.Errorf("%s: %q, want %q", where, text, want)
	}
}

func TestAReplyWhoseAgentWasStoppedAsItWasPastedSaysStopped(t *testing.T) {
	for after, want := range map[string]string{
		stoppedOnTheLine: "The message went onto the shell's prompt in ag's pane, not to the agent, which was stopped as it was pasted; clear that line in ag's pane before pressing Enter there",
		stoppedUnseen:    "ag's agent was stopped as the message was pasted, so the shell in its pane may have it; look at ag's pane and clear its prompt line before pressing Enter there",
	} {
		r := newAnswerRig(t, idleClaudeScreen)
		r.stopsAfterThePaste(t)
		cmd, _ := r.key("r")
		r.run(t, cmd)
		r.typeText("echo hi")
		r.setScreens(t, "_7", idleClaudeScreen, after)
		cmd, _ = r.key("enter")
		r.run(t, cmd)
		saysStopped(t, "the notice", r.h.notice, want)
		for _, c := range r.typed() {
			if strings.HasSuffix(c, " Enter") {
				t.Errorf("an Enter was pressed: %q", r.typed())
			}
		}
	}
}

func TestAHeldMessageWhoseAgentWasStoppedAsItWasPastedSaysStopped(t *testing.T) {
	for after, want := range map[string]string{
		stoppedOnTheLine: "went onto the shell's prompt in ag's pane, not to the agent, which was stopped as it was pasted: clear that line in ag's pane before pressing Enter there",
		stoppedUnseen:    "may be with the shell in ag's pane, since the agent was stopped as it was pasted: look at ag's pane and clear its prompt line before pressing Enter there",
	} {
		r, _ := heldRig(t)
		r.hold(t, "echo hi")
		r.stopsAfterThePaste(t)
		r.setScreens(t, "_7", idleClaudeScreen, idleClaudeScreen, after)
		r.tick(t)
		saysStopped(t, "the notice", r.h.notice, want)
		r.reread(t)
		saysStopped(t, "the row", r.s.HeldLine(r.cursor(t)), want[:strings.Index(want, ":")])
	}
}

func TestAnAnswerSaysStoppedOnlyOfAStoppedAgent(t *testing.T) {
	for cause, want := range map[error]string{
		tmuxdesk.ErrStoppedAtShell:     "not to the agent, which was stopped as it was pasted",
		tmuxdesk.ErrStoppedWhileTyping: "The agent was stopped as the message was pasted",
		tmuxdesk.ErrTypedAtShell:       "not to the agent, which ended as it was pasted",
		tmuxdesk.ErrEndedWhilePasting:  "The agent ended as the message was pasted",
		tmuxdesk.ErrEndedInBox:         "The agent ended as the message was pasted",
	} {
		if got := answerFailure("send the reply", cause); !strings.Contains(got, want) {
			t.Errorf("%v: %q, want %q", cause, got, want)
		}
	}
}
