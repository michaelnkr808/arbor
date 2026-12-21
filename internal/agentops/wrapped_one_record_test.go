package agentops

import (
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func TestAWrappedWorktreeStartKeepsOneRecordHoldingItsClaude(t *testing.T) {
	for _, proved := range []string{"journal", "marks"} {
		st, h := wrappedRig(t)
		alive(h, 900, 901)
		wt := worktreeStartRecord(t, h, "cwt", "%1", 900)
		wt.WorktreePath, wt.WorktreeBranch = "/wt/cwt", "arbor/cwt"
		e := listedAs(proved, "cwt")
		polled(h, e)
		syncTimes(st, 3)
		nodes := agentNodes(h)
		if len(nodes) != 1 {
			t.Errorf("proved by %s: %d records", proved, len(nodes))
			continue
		}
		n := nodes[0]
		if n.ID != wt.ID || n.WorktreePath != "/wt/cwt" || n.WorktreeBranch != "arbor/cwt" || n.Process.TmuxPID != 900 || n.Process.AgentPID != 901 || n.ClaudeID != e.ID {
			t.Errorf("proved by %s: record %s worktree %q branch %q tmux %d agent %d id %q", proved, n.ID, n.WorktreePath, n.WorktreeBranch, n.Process.TmuxPID, n.Process.AgentPID, n.ClaudeID)
		}
	}
}

func TestAWrappedAgentStartedAgainKeepsOneRecordHoldingItsNewClaude(t *testing.T) {
	for _, proved := range []string{"journal", "marks"} {
		st, h := wrappedRig(t)
		alive(h, 800, 801)
		polled(h, wrappedStart("cwr", "conv-w", "%0", 800, 801))
		syncTimes(st, 2)
		n := oneRecordOf(t, h, 2)
		delete(h.running, 800)
		delete(h.running, 801)
		alive(h, 900, 901)
		tracking.WriteProcess(n, tracking.Written{Pane: tracking.Pane{Server: "srv", Session: "cwr", ID: "%1", First: tracking.Proc{PID: 900, Start: startOf(900)}}, At: time.Now()})
		startedAs(n, "cwr")
		e := listedAs(proved, "cwr")
		polled(h, e)
		syncTimes(st, 3)
		nodes := agentNodes(h)
		if len(nodes) != 1 || nodes[0].ID != n.ID || n.Process.TmuxPID != 900 || n.Process.AgentPID != 901 || n.ClaudeID != e.ID {
			t.Errorf("proved by %s: %d records; record tmux %d agent %d id %q", proved, len(nodes), n.Process.TmuxPID, n.Process.AgentPID, n.ClaudeID)
		}
	}
}

func TestAWaitingStartRecordTakesNoClaudeWhenTwoShareItsPane(t *testing.T) {
	st, h := wrappedRig(t)
	alive(h, 900, 901, 902)
	wt := worktreeStartRecord(t, h, "cwt", "%1", 900)
	a := wrappedStart("cwt", "conv-a", "%1", 900, 901)
	b := wrappedStart("cwt", "conv-b", "%1", 900, 902)
	polled(h, a, b)
	syncTimes(st, 3)
	if wt.Process.AgentPID != 900 || wt.ClaudeID != "tmux:cwt" {
		t.Errorf("the start record took a claude of two: agent %d id %q", wt.Process.AgentPID, wt.ClaudeID)
	}
}

func TestAWaitingStartRecordTakesNoClaudeOfAnotherPaneProcessServerOrConversation(t *testing.T) {
	cases := map[string]func(n *tree.Node, e *AgentEntry, h *fakeHost){
		"the pane's process started at another time": func(n *tree.Node, e *AgentEntry, h *fakeHost) { e.PaneStart = "S-other" },
		"another tmux server":                        func(n *tree.Node, e *AgentEntry, h *fakeHost) { h.server = "srv-other" },
		"another conversation than the record's":     func(n *tree.Node, e *AgentEntry, h *fakeHost) { n.ResumeID = "conv-other" },
	}
	for what, change := range cases {
		st, h := wrappedRig(t)
		alive(h, 900, 901)
		wt := worktreeStartRecord(t, h, "cwt", "%1", 900)
		e := listedAs("marks", "cwt")
		change(wt, &e, h)
		polled(h, e)
		syncTimes(st, 3)
		if wt.Process.AgentPID != 900 || wt.ClaudeID != "tmux:cwt" {
			t.Errorf("%s: the start record took the claude: agent %d id %q", what, wt.Process.AgentPID, wt.ClaudeID)
		}
	}
}

func TestAStartRecordThatHoldsAClaudeTakesNoOther(t *testing.T) {
	st, h := wrappedRig(t)
	alive(h, 900, 901, 902)
	wt := worktreeStartRecord(t, h, "cwt", "%1", 900)
	tracking.Learn(wt, tracking.Proc{PID: 901, Start: startOf(901)}, "srv")
	e := listedAs("marks", "cwt")
	e.PID, e.ProcStart = 902, startOf(902)
	polled(h, e)
	syncTimes(st, 3)
	if wt.Process.AgentPID != 901 || wt.ClaudeID != "tmux:cwt" {
		t.Errorf("a record holding claude 901 took claude 902: agent %d id %q", wt.Process.AgentPID, wt.ClaudeID)
	}
}

func TestAStartRecordTakesItsClaudeWhenTheServerCannotBeRead(t *testing.T) {
	st, h := wrappedRig(t)
	alive(h, 900, 901)
	wt := worktreeStartRecord(t, h, "cwt", "%1", 900)
	h.server, h.serverUnknown = "srv-unread", true
	polled(h, listedAs("marks", "cwt"))
	syncTimes(st, 3)
	if wt.Process.AgentPID != 901 {
		t.Errorf("with the server unread the start record took no claude: agent %d id %q", wt.Process.AgentPID, wt.ClaudeID)
	}
}

func TestAListingArborStartedWithNoStartTimeYetMakesNoRecordThatPoll(t *testing.T) {
	for _, start := range []string{"folder", "worktree marks", "worktree journal"} {
		st, h := wrappedRig(t)
		alive(h, 900)
		var wt *tree.Node
		e := wrappedStart("cwt", "conv-w", "%1", 900, 901)
		switch start {
		case "worktree marks":
			wt = worktreeStartRecord(t, h, "cwt", "%1", 900)
			e = listedAs("marks", "cwt")
		case "worktree journal":
			wt = worktreeStartRecord(t, h, "cwt", "%1", 900)
			e = listedAs("journal", "cwt")
		}
		e.ProcStart = ""
		h.asked = map[int]bool{900: true}
		polled(h, e)
		syncTimes(st, 1)
		if wt == nil && len(agentNodes(h)) != 0 || wt != nil && (len(agentNodes(h)) != 1 || wt.Process.AgentPID != 900) {
			t.Errorf("%s: a listing with no start time got a record at once: %d records", start, len(agentNodes(h)))
			continue
		}
		h.asked = nil
		alive(h, 901)
		syncTimes(st, 1)
		n := oneRecordOf(t, h, 2)
		if n.Process.AgentPID != 901 || n.Process.AgentStart != startOf(901) || wt != nil && n != wt {
			t.Errorf("%s: once its start is read: record %s agent %d %q", start, n.ID, n.Process.AgentPID, n.Process.AgentStart)
		}
	}
}

func TestAStartRecordThatDoesNotTakeItsClaudeSaysWhyOnce(t *testing.T) {
	cases := map[string]struct {
		why    string
		change func(st *State, h *fakeHost, wt *tree.Node) []AgentEntry
	}{
		"pane start": {"the pane's process started at \"S-other\" by the poll, \"S900\" by the record", func(st *State, h *fakeHost, wt *tree.Node) []AgentEntry {
			e := listedAs("marks", "cwt")
			e.PaneStart = "S-other"
			return []AgentEntry{e}
		}},
		"server": {"the tmux server is \"srv-other\" now, \"srv\" in the record", func(st *State, h *fakeHost, wt *tree.Node) []AgentEntry {
			h.server = "srv-other"
			return []AgentEntry{listedAs("marks", "cwt")}
		}},
		"conversation": {"the listing is in conversation \"conv-w\", the record in \"conv-other\"", func(st *State, h *fakeHost, wt *tree.Node) []AgentEntry {
			wt.ResumeID = "conv-other"
			return []AgentEntry{listedAs("marks", "cwt")}
		}},
		"shared pane": {"another claude shares its pane", func(st *State, h *fakeHost, wt *tree.Node) []AgentEntry {
			b := listedAs("marks", "cwt")
			b.Key, b.ID, b.PID, b.ProcStart, b.SessionID = "claude:term-b", "term-b", 902, startOf(902), "conv-b"
			return []AgentEntry{listedAs("marks", "cwt"), b}
		}},
		"holds a claude": {"it already holds a claude", func(st *State, h *fakeHost, wt *tree.Node) []AgentEntry {
			tracking.Learn(wt, tracking.Proc{PID: 901, Start: startOf(901)}, "srv")
			e := listedAs("marks", "cwt")
			e.PID, e.ProcStart = 902, startOf(902)
			return []AgentEntry{e}
		}},
	}
	for what, c := range cases {
		st, h := wrappedRig(t)
		alive(h, 900, 901, 902)
		wt := worktreeStartRecord(t, h, "cwt", "%1", 900)
		polled(h, c.change(st, h, wt)...)
		syncTimes(st, 3)
		var lines []string
		for _, l := range h.events {
			if strings.Contains(l, "start record did not take its claude") {
				lines = append(lines, l)
			}
		}
		if len(lines) != 1 || !strings.HasPrefix(lines[0], "Agent \"cwt\"'s start record did not take its claude (pid ") || !strings.HasSuffix(lines[0], "): "+c.why) {
			t.Errorf("%s: daily log %q, want one line ending %q", what, lines, c.why)
		}
	}
}
