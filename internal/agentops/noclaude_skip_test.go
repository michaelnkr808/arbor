package agentops

import (
	"testing"
	"time"
)

type claudeUnknownHost struct{ *fakeHost }

func (claudeUnknownHost) ClaudeListUnknown() bool { return true }

func TestWithoutClaudeCodeAStaleClaudeRecordIsNotRepaired(t *testing.T) {
	st, h := newState(t, newFakeProvider("x"))
	n := staleOwn(t, h)
	h.live = map[string]LiveProcess{n.ID: {Session: "keen", Pane: "%9", PID: 900, Start: "S9"}}
	polled(h, liveEntry(n))
	st.host = claudeUnknownHost{h}
	st.SyncClaudeNodes(time.Now())
	if n.Process.TmuxPane != "%1" || n.Process.TmuxPID != 100 {
		t.Fatalf("repaired while the Claude list is unknown: pane %q pid %d", n.Process.TmuxPane, n.Process.TmuxPID)
	}
	st.host = h
	st.SyncClaudeNodes(time.Now())
	if n.Process.TmuxPane != "%9" || n.Process.TmuxPID != 900 {
		t.Errorf("not repaired once the list is known: pane %q pid %d", n.Process.TmuxPane, n.Process.TmuxPID)
	}
}

func TestWithoutClaudeCodeACutStartOfAClaudeRecordIsKeptUntilClaudeIsBack(t *testing.T) {
	r := newCutRig(t)
	r.st.host = claudeUnknownHost{r.h}
	r.sync(t)
	r.notHealed(t)
	if !r.intentLeft(t) {
		t.Fatal("the start note was dropped while the Claude list is unknown")
	}
	r.st.host = r.h
	r.poll()
	if r.n.Paused || r.n.Process.TmuxPID != 900 {
		t.Errorf("not healed once the list is known: paused %v pid %d", r.n.Paused, r.n.Process.TmuxPID)
	}
}
