package agentops

import (
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func worktreeStartRecord(t *testing.T, h *fakeHost, name, pane string, shell int) *tree.Node {
	t.Helper()
	n, err := h.tree.AddAgentNode(tree.RootID, name, tree.NodeAgent, "tmux:"+name)
	if err != nil {
		t.Fatal(err)
	}
	n.Kept, n.AgentRuntime = true, tree.RuntimeClaude
	tracking.WriteProcess(n, tracking.Written{Pane: tracking.Pane{Server: "srv", Session: name, ID: pane, First: tracking.Proc{PID: shell, Start: startOf(shell)}}, At: time.Now()})
	n.ClaudeID = "tmux:" + name
	return n
}

func inPane(kind deleteKind, pane string, pid, claude int) bool {
	if kind == deleteStarted {
		return pane == "%1" && (pid == 900 || pid == 901)
	}
	return kind == deleteOutside && claude == 901
}

func listedAs(proved, name string) AgentEntry {
	e := wrappedStart(name, "conv-w", "%1", 900, 901)
	switch proved {
	case "marks":
		e.StartedPID, e.StartedStart = 901, startOf(901)
	case "none":
		e = outsideEntry("conv-w", 901, startOf(901), "/p", "idle")
		e.PanePID, e.Pane, e.TmuxName, e.TmuxSession = 900, "%1", name, name
	}
	return e
}

func staysBounded(t *testing.T, label string, st *State, h *fakeHost, e AgentEntry) {
	t.Helper()
	polled(h, e)
	syncTimes(st, 2)
	made := len(agentNodes(h))
	if made > 2 {
		t.Errorf("%s: %d records after two polls", label, made)
	}
	syncTimes(st, 30)
	nodes := agentNodes(h)
	if len(nodes) != made {
		t.Errorf("%s: %d records after the first two polls, %d after thirty more", label, made, len(nodes))
	}
	if h.sources == nil {
		h.sources = map[string]SideSource{}
	}
	for _, n := range nodes {
		p := n.Process
		for _, pid := range []int{p.TmuxPID, p.AgentPID, p.ClaudePID} {
			if pid != 0 && pid != 900 && pid != 901 {
				t.Errorf("%s: record %s holds process %d, outside the pane's 900 and 901", label, n.ID, pid)
			}
		}
		if p.TmuxPane != "" && p.TmuxPane != "%1" {
			t.Errorf("%s: record %s holds pane %q", label, n.ID, p.TmuxPane)
		}
		h.sources[agentKey(n)] = SideSource{ListedPane: "%1"}
		if d, why := st.planDelete(n); why == "" && !inPane(d.Kind, d.Pane, d.PID, d.ClaudePID) {
			t.Errorf("%s: d on record %s stops pane %q pid %d claude %d", label, n.ID, d.Pane, d.PID, d.ClaudePID)
		}
		n.ClaudeCwd = h.Project().Path
		if f, why := st.planFolder(n); why == "" && (f.PID != 900 && f.PID != 901 || f.Pane != "" && f.Pane != "%1") {
			t.Errorf("%s: w on record %s stops pane %q pid %d", label, n.ID, f.Pane, f.PID)
		}
	}
}

func TestAWrappedWorktreeStartStopsAddingRecords(t *testing.T) {
	for _, proved := range []string{"marks", "none", "journal"} {
		st, h := wrappedRig(t)
		alive(h, 900, 901)
		worktreeStartRecord(t, h, "cwt", "%1", 900)
		staysBounded(t, "proved by "+proved, st, h, listedAs(proved, "cwt"))
	}
}

func TestAWrappedAgentStartedAgainByWOrRKeepsAtMostTwoRecords(t *testing.T) {
	for _, proved := range []string{"marks", "none", "journal"} {
		st, h := wrappedRig(t)
		alive(h, 800, 801)
		first := wrappedStart("cwr", "conv-w", "%0", 800, 801)
		polled(h, first)
		syncTimes(st, 2)
		n := oneRecordOf(t, h, 2)
		if n.Process.AgentPID != 801 {
			t.Fatalf("proved by %s: the first start did not learn its claude: %d", proved, n.Process.AgentPID)
		}
		delete(h.running, 800)
		delete(h.running, 801)
		alive(h, 900, 901)
		tracking.WriteProcess(n, tracking.Written{Pane: tracking.Pane{Server: "srv", Session: "cwr", ID: "%1", First: tracking.Proc{PID: 900, Start: startOf(900)}}, At: time.Now()})
		startedAs(n, "cwr")
		staysBounded(t, "proved by "+proved, st, h, listedAs(proved, "cwr"))
	}
}
