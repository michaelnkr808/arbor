package agentsview

import (
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestMailOnceTypedIsNeverLeftWaitingToBeTypedAgain(t *testing.T) {
	eachMailRig(t, func(t *testing.T, r *mailRig) {
		r.mail(t, "lead", "run the tests", "%7", 100, *r.now)
		r.polls(t, 5, time.Minute)
		if r.pasted() != 1 {
			t.Errorf("typed %d times", r.pasted())
		}
		for _, e := range r.heldFile(t) {
			if e.State != workspace.HeldInBox {
				t.Errorf("it is %q again after it was typed", e.State)
			}
		}
	})
}
