package inboxview

import (
	"testing"
	"time"
)

func TestTheBriefFlagOfALeadArborDidNotStartSaysArborCantTypeTheNudge(t *testing.T) {
	f := leadFact(72*time.Hour, time.Hour)
	f.Undriven = true
	flags := LeadFlags([]LeadFact{f}, 2, leadNow)
	if len(flags) != 1 || flags[0].Line != "Arbor can't type the nudge: it did not start this agent" {
		t.Errorf("flags %+v", flags)
	}
	f.Undriven = false
	if flags := LeadFlags([]LeadFact{f}, 2, leadNow); len(flags) != 1 || flags[0].Line == "Arbor can't type the nudge: it did not start this agent" {
		t.Errorf("a lead Arbor started: %+v", flags)
	}
}
