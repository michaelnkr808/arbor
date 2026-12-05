package agentops

import (
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// A record Arbor wrote while ps could not read its new process (the start
// time) is "identity unknown" (agent-tracking.md, "Records are whole when written"): no stop key
// acts on it, and each says Arbor can't tell yet which process this is. The
// next poll that binds it by rule row 6b reads its start, and from then on
// the keys work.
func TestNoStopKeyActsOnARecordOfUnknownIdentityUntilAPollReadsIt(t *testing.T) {
	r, p := folderRig(t)
	r.h.server = "srv"
	row := folderRestartRow(t, r)
	tracking.WriteProcess(p, tracking.Written{Pane: tracking.Pane{Server: "srv", Session: "par", ID: "%3", First: tracking.Proc{PID: 300, Start: ""}}, At: time.Now()})
	if !tracking.IdentityUnknown(p) {
		t.Fatalf("the record is not identity unknown: %+v", p)
	}
	row.ProcStart = "" // its card can't be read either
	r.h.restartRows = []RestartRow{row}
	entry := AgentEntry{Key: "claude:P1", Runtime: tree.RuntimeClaude, ID: "P1", Name: "parent", State: "idle", TmuxName: "par",
		PID: 300, Pane: "%3", SessionID: "sess-P1", Cwd: r.repo}

	// ps gives no clean answer: the listing can't be told apart yet.
	r.h.asked = map[int]bool{}
	polled(r.h, entry)
	r.st.SyncClaudeNodes(time.Now())
	if !tracking.IdentityUnknown(p) || p.Status == tree.StatusKilled {
		t.Fatalf("a poll that could not read it changed the record: %+v", p)
	}
	keys := func() {
		t.Helper()
		r.h.notice = ""
		drain(t, r.st, r.st.PauseOrResume())
		if r.st.AgentFoldOpen() || r.h.notice != tracking.UnknownIdentityWords {
			t.Errorf("w: fold open %v, notice %q", r.st.AgentFoldOpen(), r.h.notice)
		}
		r.h.notice = ""
		drain(t, r.st, r.st.BeginDeleteAgent())
		if r.st.stopNode != "" || r.h.notice != tracking.UnknownIdentityWords {
			t.Errorf("d: asked about %q, notice %q", r.st.stopNode, r.h.notice)
		}
		if _, why := r.st.restartItemFor(row); why != tracking.UnknownIdentityWords {
			t.Errorf(":restart, :close and p: %q", why)
		}
	}
	keys()
	// The process's card is read now: the same listing gives its start.
	r.h.asked = nil
	entry.ProcStart = "S300"
	row.ProcStart = "S300"
	polled(r.h, entry)
	r.h.restartRows = []RestartRow{row}
	keys()
	r.st.SyncClaudeNodes(time.Now())
	if tracking.IdentityUnknown(p) || p.Process.AgentStart != "S300" || p.Process.ProcUnknown {
		t.Fatalf("the poll that bound it did not read its identity: %+v", p)
	}
	if _, why := r.st.restartItemFor(row); why != "" {
		t.Errorf(":restart after the poll: %q", why)
	}
	drain(t, r.st, r.st.PauseOrResume())
	if !r.st.AgentFoldOpen() {
		t.Errorf("w after the poll did not ask: notice %q", r.h.notice)
	}
}

// Review: u (fold) stops the agent too, so it is a stop
// key: on a record of unknown identity it does nothing and says so.
func TestFoldDoesNotStopARecordOfUnknownIdentity(t *testing.T) {
	r := newFoldRig(t, true)
	tracking.WriteProcess(r.child, tracking.Written{Pane: tracking.Pane{Server: "srv", Session: r.child.Process.TmuxSession, ID: r.child.Process.TmuxPane, First: tracking.Proc{PID: r.child.Process.TmuxPID, Start: ""}}, At: time.Now()})
	if !tracking.IdentityUnknown(r.child) {
		t.Fatalf("the child is not of unknown identity: %+v", r.child)
	}
	r.h.cursor = r.child.ID
	drain(t, r.st, r.st.StartFold())
	if r.st.AgentFoldOpen() || r.h.notice != tracking.UnknownIdentityWords {
		t.Errorf("u: fold open %v, notice %q", r.st.AgentFoldOpen(), r.h.notice)
	}
}
