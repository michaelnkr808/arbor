package app

import (
	"testing"
	"time"
)

func TestAQuickWrapUpHeldUpByASlowStartStillCloses(t *testing.T) {
	noCloseCommand(t)
	r := newCloseEnv(t)
	selectAgent(t, r.m, "spec")
	colon(r.m, "close")
	closeStep(r.m, pressCmd(r.m, "y"))
	r.m.agents.Inner().StartingAgent = true
	r.says(t, "spec", wrapUpSummary)
	r.set(t, "spec", "idle")
	r.clock.jump(closeSeenWait + time.Second)
	r.set(t, "spec", "idle")
	if r.stops != 0 || r.m.closing.phase != closeWaiting {
		t.Fatalf("stops %d phase %v notice %q", r.stops, r.m.closing.phase, r.m.notice)
	}
	r.m.agents.Inner().StartingAgent = false
	r.set(t, "spec", "idle")
	if r.stops != 1 || len(r.starts) != 1 {
		t.Errorf("stops %d starts %v phase %v notice %q", r.stops, r.starts, r.m.closing.phase, r.m.notice)
	}
}
