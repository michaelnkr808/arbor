package tmuxdesk

import (
	"context"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestQuitStartedSaysWhyItTypedNothing(t *testing.T) {
	r := newQuitRig(t, "")
	for _, c := range []struct {
		name string
		pid  int
		q    programs.Quit
		why  string
	}{
		{"kid", r.pid, programs.ByID(programs.IDOpenCode).Quit(), "Arbor did not type /exit: its input box is not on screen"},
		{"kid", r.pid, programs.ByID(programs.IDGrok).Quit(), "Arbor did not type /exit: its input box is not on screen"},
		{"other", r.pid, agyQuit, "Arbor did not type /exit: its pane is shown outside its own session"},
		{"kid", r.pid + 100000, agyQuit, "Arbor did not type /exit: it can't confirm its program is what runs in its pane"},
	} {
		if try := r.d.tryQuit(context.Background(), c.name, r.pane, c.pid, c.q); try.Entered || try.Why != c.why {
			t.Errorf("%s %d %+v: %+v, want %q", c.name, c.pid, c.q, try, c.why)
		}
	}
	if got := r.entered(); got != "" {
		t.Errorf("keys reached the program: %q", got)
	}
}
