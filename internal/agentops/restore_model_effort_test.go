package agentops

import (
	"testing"
	"time"
)

func TestARestoreAsksForTheRecordedModelAndEffort(t *testing.T) {
	for _, c := range []struct {
		name          string
		child         func(t *testing.T) *foldRig
		model, effort string
	}{
		{"Grok Build", func(t *testing.T) *foldRig {
			r, _ := grokPauseRig(t, "")
			return r
		}, "grok-large", "xhigh"},
		{"Antigravity", func(t *testing.T) *foldRig {
			agy := agyHome(t)
			r := newFoldRig(t, true)
			agyChild(r)
			agyRan(t, agy, r.cwt, agyConv, time.Minute)
			r.child.ResumeID = agyConv
			return r
		}, "gemini-4-hydrogen-low", ""},
		{"Muse Code", func(t *testing.T) *foldRig {
			data := museHome(t)
			r := newFoldRig(t, true)
			museChild(r)
			museRan(t, data, r.cwt, museSession, 0, time.Minute)
			r.child.ResumeID = museSession
			return r
		}, "muse-large", "ultra"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := c.child(t)
			r.child.AgentModel, r.child.AgentEffort = c.model, c.effort
			r.h.running = map[int]string{}
			polled(r.h)
			syncTimes(r.st, 3)
			n := r.h.tree.Get(r.child.ID)
			if !n.StoppedByRestart {
				t.Fatalf("record %+v", n)
			}
			it, why := r.st.restoreItemFor(n)
			if why != "" || it.Spec.Model != c.model || it.Spec.Effort != c.effort {
				t.Errorf("restore %q %+v", why, it.Spec)
			}
		})
	}
}
