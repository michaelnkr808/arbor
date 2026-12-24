package app

import (
	"os"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tokens"
)

func TestALeadWhoseNewWordsAreNotReadYetIsNotNudged(t *testing.T) {
	for _, k := range programs.All() {
		if !k.Allows(programs.Drive) {
			continue
		}
		t.Run(k.ID, func(t *testing.T) {
			r := stateRigOf(t, k.ID)
			m, send := r.m, &fakeSend{}
			clock := withClock(m)
			m.leadSendFn, m.leadKeep.live = send.send, true
			selectAgent(t, m, r.name)
			if row, _ := m.agents.CursorRow(); m.agents.LeadOf(row.ProjectID) == "" {
				command(m, "lead")
			} else {
				r.name = m.agents.LeadOf(row.ProjectID)
			}
			row := r.show(t, "idle")
			old := clock.now().Add(-5 * 24 * time.Hour)
			if err := os.Chtimes(m.ws.BriefPath(row.ProjectID), old, old); err != nil {
				t.Fatal(err)
			}
			in := m.agents.Inner()
			for _, step := range []struct {
				waits, asked bool
				typed        int
			}{{true, false, 0}, {false, true, 0}, {true, true, 0}, {false, false, 1}} {
				clock.jump(leadKeepEvery + time.Second)
				m.leadKeep.busy = false
				if in.Tokens == nil {
					in.Tokens = map[string]tokens.Figure{}
				}
				in.Tokens[row.Key] = tokens.Figure{Tokens: 1000, Asked: step.asked, LastActive: clock.now()}
				in.TokensWait = map[string]bool{row.Key: step.waits}
				cmd := m.leadKeepTick()
				if cmd == nil {
					t.Fatal("no read of the leads")
				}
				m.Update(cmd())
				if got := send.all(); len(got) != step.typed {
					t.Fatalf("waits %v, asked %v: typed %v, want %d", step.waits, step.asked, got, step.typed)
				}
			}
		})
	}
}
