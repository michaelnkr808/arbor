package agentops

import (
	"errors"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func TestAnUnconfirmedResumeOfAMovedRecordSaysWhereTheRecordIs(t *testing.T) {
	eachPausedProgram(t, func(t *testing.T, k programs.Kind, r *foldRig) {
		id := r.child.ID
		r.h.resumeErr = tmuxdesk.LateStart(errors.New("timed out"), "")
		var moved *tree.Node
		msg, a := lateResume(t, r, func() { moved, _, _ = moveNumber(t, r.h, id, k.Runtime) })
		r.st.handleResumeDone(msg)
		if o := a.Outcome(); o.Kind != StartUnclear || o.Moved != moved.ID {
			t.Errorf("outcome %+v, want unclear about %s", o, moved.ID)
		}
	})
}
