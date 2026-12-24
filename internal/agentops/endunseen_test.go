package agentops

import (
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tracking"
)

const unseenSays = "Arbor did not see"

func TestAnOnlyAgentGoneRightBeforeItsServerIsOffered(t *testing.T) {
	for polls, want := range map[int]string{1: "Restore 1 agent? y/n (keen;", 2: ""} {
		eachQuit(t, []string{"keen"}, func(t *testing.T, r *seenRig) {
			r.quits("keen")
			r.lists()
			syncTimes(r.st, polls)
			r.serverDies()
			if q := r.offers(); !strings.HasPrefix(q, want) || want == "" && q != "" {
				t.Errorf("after %d polls R asks %q, want %q", polls, q, want)
			}
		})
	}
}

func TestRSaysItCantTellWhenTheServerWentRightAfterTheOnlyAgent(t *testing.T) {
	eachQuit(t, []string{"keen"}, func(t *testing.T, r *seenRig) {
		r.quits("keen")
		r.lists()
		syncTimes(r.st, 1)
		r.h.server = ""
		syncTimes(r.st, 4)
		if q := r.offers(); !strings.HasPrefix(q, "Restore 1 agent? y/n (keen;") || !strings.Contains(q, unseenSays) {
			t.Errorf("R asks %q", q)
		}
	})
}

func TestRsOpenQuestionReadsTheSameAfterAnotherWindowBroughtTheAgentsBack(t *testing.T) {
	eachQuit(t, []string{"keen", "calm"}, func(t *testing.T, r *seenRig) {
		r.serverDies()
		asked := r.offers()
		if !strings.HasPrefix(asked, "Restore 2 agents? y/n (") || !strings.Contains(asked, unseenSays) {
			t.Fatalf("R asks %q", asked)
		}
		for i, n := range agentNodes(r.h) {
			name := n.Process.TmuxSession
			n.StoppedByRestart = false
			tracking.WriteProcess(n, tracking.Written{Pane: tracking.Pane{Server: r.h.server, Session: name, ID: "%9" + string(rune('1'+i)), First: tracking.Proc{PID: 900 + i, Start: "S9"}}, At: time.Now()})
		}
		if q := r.st.RestorePrompt(); q != asked {
			t.Errorf("the open question changed from %q to %q", asked, q)
		}
	})
}
