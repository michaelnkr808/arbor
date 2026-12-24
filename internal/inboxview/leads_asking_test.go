package inboxview

import (
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestTheBriefFlagSaysTheNudgeWaitsForYourAnswer(t *testing.T) {
	f := leadFact(3*24*time.Hour, time.Hour)
	line := func() string { return LeadFlags([]LeadFact{f}, 2, leadNow)[0].Line }
	f.Asking = true
	if got := line(); got != "not nudged yet: it waits for your answer, the nudge comes after it" || len(got) > 76 {
		t.Errorf("asking: %q", got)
	}
	f.Undriven = true
	if got := line(); got != "Arbor can't type the nudge: it did not start this agent" {
		t.Errorf("not started by Arbor: %q", got)
	}
	f.Undriven, f.Nudge = false, workspace.LeadNudge{At: leadNow.Add(-time.Hour), BriefMod: f.BriefMod}
	if got := line(); got != "nudged at 14:00" {
		t.Errorf("nudged: %q", got)
	}
}
