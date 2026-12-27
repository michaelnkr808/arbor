package agentops

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tracking"
)

func TestAConversationIsNotToldForAProcessArborCantProveItStarted(t *testing.T) {
	eachByNameProgram(t, func(t *testing.T, k programs.Kind) {
		st, h, first, second := sameNameRig(t)
		dir := h.Project().Path
		polled(h, first.listed(k, dir))
		syncTimes(st, 2)
		n := recordsHolding(h, 100)[0]
		if !k.Learns(programs.ConversationReported) {
			n.ResumeID = "conv-first"
		}
		if why := st.followsEnded(n); why != "" {
			t.Errorf("while its own process runs: %q", why)
		}
		byHand := second.listed(k, dir)
		byHand.StartedHere, byHand.StartedPane, byHand.StartedPID, byHand.StartedStart = false, "", 0, ""
		h.running = map[int]string{200: startedAtOf(200)}
		polled(h, byHand)
		syncTimes(st, 5)
		if got := recordsHolding(h, 200); len(got) != 0 {
			t.Fatalf("a process with no proof got a record: %+v", got[0])
		}
		if !tracking.LiveClaim(n) {
			t.Fatalf("its record ended while the row is listed: %+v", n)
		}
		for name, read := range map[string]func() (string, string){
			"now":  func() (string, string) { return st.conversationOf(n) },
			"kept": func() (string, string) { return st.conversationKept(n) },
			"end":  func() (string, string) { return st.conversationToEnd(n) },
		} {
			id, why := read()
			if id != "" || !strings.Contains(why, "earlier start under that name") || !strings.Contains(why, "start it again from Arbor") {
				t.Errorf("%s: %q, %q", name, id, why)
			}
		}
	})
}
