package tmuxdesk

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestQuitStartedPressesNoEnterUnlessItsQuitIsPicked(t *testing.T) {
	for _, mode := range []string{"unpicked", "deaf"} {
		r := newQuitRig(t, mode)
		try := r.d.tryQuit(context.Background(), "kid", r.pane, r.pid, agyQuit)
		if try.Entered || try.Quit {
			t.Fatalf("%s: %+v", mode, try)
		}
		if want := "Arbor took back the /exit it typed, as its list of commands did not have it picked"; try.Why != want {
			t.Errorf("%s: why %q", mode, try.Why)
		}
		want := typedExit + strings.Repeat("key DEL\n", 5)
		deadline := time.Now().Add(5 * time.Second)
		for r.entered() != want && time.Now().Before(deadline) {
			time.Sleep(50 * time.Millisecond)
		}
		if got := r.entered(); got != want {
			t.Errorf("%s: keys %q", mode, got)
		}
		if out, err := r.d.StopStarted(context.Background(), "kid", r.pane, r.pid); err != nil || out != Stopped {
			t.Errorf("%s: stop %v %v", mode, out, err)
		}
	}
}

func TestQuitPickedWantsTheProgramsMarkBeforeItsQuit(t *testing.T) {
	rule := strings.Repeat("─", 60)
	box := rule + "\n> /exit\n" + rule + "\n"
	tail := "\n  ↑/↓ Navigate · enter Select · tab Complete\nesc to cancel        auto · model · high\n"
	for screen, want := range map[string]bool{
		box + "> /exit  Exit the CLI" + tail:                             true,
		box + "> /export  Export the chat\n  /exit  Exit the CLI" + tail: false,
		box + "> /exit-now  Exit the CLI" + tail:                         false,
		box + tail:                                                       false,
	} {
		if got := quitPicked(screen, agyQuit); got != want {
			t.Errorf("quitPicked = %v, want %v on\n%s", got, want, screen)
		}
	}
}
