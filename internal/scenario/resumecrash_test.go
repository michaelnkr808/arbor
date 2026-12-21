package scenario

import (
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

// Arbor dies in the moment between starting a paused lead again and writing
// that it runs. The next Arbor proves the running process is that start (its
// start note and the token the process carries), and the lead's row runs
// again: one row, and w on it asks to pause it. The lead runs once, as
// itself, and stays the lead.
func TestACrashMidResumeAndTheAdvice(t *testing.T) {
	d, one := open(t)
	lead, proj := makeLead(d, one)
	reply(d, one, lead, "first message for "+lead)
	old, _, _ := agentIn(d, lead)
	act(d, one, lead, "w", "the pause question", func(s string) bool { return strings.Contains(s, "Pause "+lead+"?") })
	confirm(d, one, "Pause "+lead+"?")
	waitRow(d, one, lead, "paused")
	arbor := 0
	for _, p := range d.Panes() {
		if p.ID == one {
			arbor = p.PID
		}
	}
	selectRow(d, one, lead)
	d.Keys(one, "w")
	d.Wait(lead+" to start again", Timeout, func() bool {
		a, _, ok := agentIn(d, lead)
		return ok && a.PID != old.PID && a.SessionID == old.SessionID
	})
	_ = syscall.Kill(arbor, syscall.SIGKILL) // before its answer is written

	two := d.StartArbor("again")
	toList(d, two)
	d.Wait(lead+" to run again in the log", Timeout, func() bool {
		return strings.Contains(d.dayLog(80), "Agent \""+lead+"\" runs again: Arbor quit while it was bringing it back")
	})
	waitRow(d, two, lead, "idle")
	d.WaitScreen(two, "one row of the lead", func(s string) bool { return strings.Count(s, lead+" ◆") == 1 })
	selectRow(d, two, lead)
	d.Keys(two, "w")
	d.WaitText(two, "Pause "+lead+"?")
	d.Keys(two, "n")
	time.Sleep(4 * time.Second) // a few polls: nothing else starts
	noCopies(d, lead)
	if p, ok, err := workspace.Open(d.ArborHome).ProjectByID(proj.ID); err != nil || !ok || p.Lead != lead {
		t.Errorf("the project's lead is %q, want %s (err %v)", p.Lead, lead, err)
	}
}
