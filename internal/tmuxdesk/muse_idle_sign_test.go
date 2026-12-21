package tmuxdesk

import (
	"strings"
	"testing"
)

func museAbove(t *testing.T, extra ...string) string {
	t.Helper()
	screen := museCapture(t, "answered-idle-120")
	at := strings.Index(screen, "── Voice input")
	if at < 0 {
		t.Fatal("the capture has no input box")
	}
	return screen[:at] + strings.Join(extra, "\n") + "\n\n" + screen[at:]
}

func TestMuseCodeAsksAndWorksOnlyInTheTurnAboveItsBox(t *testing.T) {
	for name, c := range map[string]struct {
		screen string
		state  MuseState
		ready  NotReady
	}{
		"a todo list under the spinner":     {museAbove(t, "◇ Thinking (3s · esc to interrupt)", "  ☐ Write the tests", "  ☑ Read the code"), MuseWorking, NotReadyWorking},
		"a queued message":                  {museAbove(t, "◇ Thinking (3s · esc to interrupt)", "  ↳ Queued: look at the docs next"), MuseWorking, NotReadyWorking},
		"a tool's output under the spinner": {museAbove(t, "◇ Running (3s · esc to interrupt)", "◇ Ran go test ./...", "  │ ok  example.com/x  0.2s"), MuseWorking, NotReadyWorking},
		"an approval card":                  {museAbove(t, "  Run rm -rf build?", "  Approve", "  Always allow"), MuseAsking, NotReadyAsking},
		"a proceed question":                {museAbove(t, "  Apply the plan?", "  Yes, proceed"), MuseAsking, NotReadyAsking},
		"a question":                        {museAbove(t, "  Which branch?", "  1. main", "  2. Custom answer"), MuseAsking, NotReadyAsking},
		"a stage approval":                  {museAbove(t, "  Allow this stage once", "  Abort the entire command"), MuseAsking, NotReadyAsking},
		"an approval of an earlier turn":    {strings.Replace(museAbove(t), "❯ please work on this", "  Allow once\n\n❯ please work on this", 1), MuseIdle, Ready},
	} {
		if state, _ := MuseScreen(c.screen); state != c.state {
			t.Errorf("%s: state %d, want %d", name, state, c.state)
		}
		if r, _ := MuseReadiness(c.screen); r != c.ready {
			t.Errorf("%s: readiness %d, want %d", name, r, c.ready)
		}
		if c.ready != Ready && museQuitReady(c.screen) == "" {
			t.Errorf("%s: /exit would be typed", name)
		}
	}
}

func TestRealIdleMuseCodeScreensReadIdle(t *testing.T) {
	for _, name := range []string{"home-empty-120", "home-after-clear-120", "answered-idle-120", "trust-answered-history-120", "short-turn-done-120", "short-turn-hint-120", "long-turn-hint-120", "recap-hint-120"} {
		screen := museCapture(t, name)
		if state, model := MuseScreen(screen); state != MuseIdle || model != "echo" {
			t.Errorf("%s: state %d model %q, want idle", name, state, model)
		}
		if r, why := ReplyReadiness(screen, "muse"); r != Ready {
			t.Errorf("%s: a reply is refused: %s", name, why)
		}
		if typed, found := MuseInputText(screen); typed != "" || !found {
			t.Errorf("%s: the box reads %q %v", name, typed, found)
		}
		if why := museQuitReady(screen); why != "" {
			t.Errorf("%s: /exit is refused: %s", name, why)
		}
		if q := MuseQuestion(screen); q != "" {
			t.Errorf("%s: asks %q", name, q)
		}
	}
	if q := MuseQuestion(museCapture(t, "trust-120")); q != museTrustAsk {
		t.Errorf("the trust question on screen reads %q", q)
	}
}
