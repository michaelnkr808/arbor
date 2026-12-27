package agentops

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func TestAnAgentThatHadAlreadyEndedWasNotStopped(t *testing.T) {
	for _, had := range []string{"had already ended", "had already ended (another agent now has its tmux name and was left alone)"} {
		r := newFoldRig(t, true)
		r.h.stopText = had
		r.pause(t)
		r.press(t, "y")
		if want := "Not paused: " + r.child.Title + ": the agent Arbor started " + had + ". Its changes were committed on "; r.h.tree.Get(r.child.ID).Paused || !strings.HasPrefix(r.h.notice, want) {
			t.Errorf("pause: notice %q, want it to start %q", r.h.notice, want)
		}

		r = newFoldRig(t, true)
		r.h.stopText = had
		r.h.restartRows = []RestartRow{ownRestartRow(r)}
		r.beginRestart(t)
		r.press(t, "y")
		if len(r.h.resumes) != 0 || !strings.Contains(r.h.notice, "the agent Arbor started "+had) {
			t.Errorf(":restart: starts %d, notice %q", len(r.h.resumes), r.h.notice)
		}

		r = newFoldRig(t, true)
		r.h.stopText = had
		r.h.restartRows = []RestartRow{ownRestartRow(r)}
		r.h.polled = true
		drain(t, r.st, r.st.StopToStartAgain("claude:C1"))
		if n := r.h.tree.Get(r.child.ID); n.Paused || n.StoppedByRestart || r.h.notice != "Not paused: own: the agent Arbor started "+had {
			t.Errorf(":close: paused %v, stopped %v, notice %q", n.Paused, n.StoppedByRestart, r.h.notice)
		}
	}
}

func TestAStopsAnswerIsReadInOnePlace(t *testing.T) {
	for answer, want := range map[string]stopResult{
		WasStopped:                         stopStopped,
		WasStopped + " with its own /quit": stopStopped,
		WasClosed:                          stopClosed,
		"had already ended":                stopFoundEnded,
		"had already closed":               stopFoundEnded,
		"quit with its own /exit":          stopFoundEnded,
		"":                                 stopFoundEnded,
	} {
		if got := stopResultOf(answer); got != want {
			t.Errorf("%q is %v, want %v", answer, got, want)
		}
	}
}

func TestRestartTriesAgainOnlyWhileItsConversationStillRuns(t *testing.T) {
	was := restartRetryEvery
	restartRetryEvery = 0
	t.Cleanup(func() { restartRetryEvery = was })
	for _, c := range []struct {
		name  string
		err   error
		tries int
	}{
		{"still held", tmuxdesk.NothingStarted(fmt.Errorf("the old one has not let go (%w)", tmuxdesk.ErrConversationRuns)), 3},
		{"behind another agent", tmuxdesk.NothingStarted(errors.New("it runs in the background, behind another agent")), 1},
	} {
		r := newFoldRig(t, true)
		r.h.restartRows = []RestartRow{ownRestartRow(r)}
		tries := 0
		r.h.resumeErr = c.err
		r.h.duringStart = func() {
			if tries++; tries == 3 {
				r.h.resumeErr = nil
			}
		}
		r.beginRestart(t)
		r.press(t, "y")
		if tries != c.tries {
			t.Errorf("%s: %d tries, want %d; notice %q", c.name, tries, c.tries, r.h.notice)
		}
	}
}
