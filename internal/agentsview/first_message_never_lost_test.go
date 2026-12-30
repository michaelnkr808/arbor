package agentsview

import (
	"errors"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func TestAFirstMessageThatWasNotTypedIsKeptWhateverTheReason(t *testing.T) {
	for _, why := range []error{tmuxdesk.ErrNotAgent, tmuxdesk.ErrStoppedInFront, tmuxdesk.ErrProcessUnread, errors.New("no codex pane in session ag")} {
		r, project := slowCodex(t, why)
		err := r.typesFirst(project, "You are Px.")
		if !FirstHeld(err) || !errors.Is(err, why) || !strings.Contains(err.Error(), "Arbor keeps it") {
			t.Fatalf("%v: err %v", why, err)
		}
		if e := onlyHeld(t, r.heldFile(t)); !e.First || !strings.HasPrefix(e.Text, "You are Px. ") {
			t.Errorf("%v: held %+v", why, e)
		}
		r.setScreens(t, "_7", codexIdleBox)
		r.tick(t)
		if got := strings.Join(r.typed(), "\n"); strings.Count(got, "You are Px. ") != 1 {
			t.Errorf("%v: typed %q, notice %q", why, got, r.h.notice)
		}
	}
}
