package agentsview

import (
	"errors"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func TestAFirstMessageThatWasPastedIsNeverKeptToBeTypedAgain(t *testing.T) {
	for _, why := range []error{tmuxdesk.ErrPaneInMode, tmuxdesk.ErrStoppedInBox} {
		for _, identity := range []string{"You are Px.", ""} {
			r, project := slowCodex(t, leftWith{why})
			if err := r.typesFirst(project, identity); FirstHeld(err) || !errors.Is(err, why) || !errors.Is(err, tmuxdesk.ErrPasteTried) {
				t.Errorf("%v, identity %q: err %v", why, identity, err)
			}
			if held, mail := r.heldFile(t), r.mailFile(t); len(held) != 0 || len(mail) != 0 {
				t.Errorf("%v, identity %q: held %+v, mail %+v", why, identity, held, mail)
			}
			r.setScreens(t, "_7", codexIdleBox)
			r.tick(t)
			if typed := r.typed(); len(typed) != 0 {
				t.Errorf("%v, identity %q: typed %q again", why, identity, typed)
			}
		}
	}
}
