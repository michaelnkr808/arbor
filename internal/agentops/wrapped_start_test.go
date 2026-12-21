package agentops

import (
	"encoding/json"
	"strconv"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func wrappedStart(name, conv, pane string, shell, child int) AgentEntry {
	id := "term-" + conv
	return AgentEntry{Key: "claude:" + id, Runtime: tree.RuntimeClaude, ID: id, Name: name, State: "idle", TmuxName: name,
		PID: child, ProcStart: startOf(child), SessionID: conv, Cwd: "/p", Pane: pane, PanePID: shell, PaneStart: startOf(shell),
		StartedHere: true, StartedPane: pane, StartedPID: shell, StartedStart: startOf(shell), StartedServer: "srv"}
}

func startOf(pid int) string { return "S" + strconv.Itoa(pid) }

func wrappedRig(t *testing.T) (*State, *fakeHost) {
	t.Helper()
	st, h := newState(t, newFakeProvider("x"))
	h.server = "srv"
	h.running = map[int]string{}
	return st, h
}

func alive(h *fakeHost, pids ...int) {
	for _, p := range pids {
		h.running[p] = startOf(p)
	}
}

func agentNodes(h *fakeHost) []*tree.Node {
	var out []*tree.Node
	for _, n := range h.tree.State().Nodes {
		if n.Type == tree.NodeAgent {
			out = append(out, n)
		}
	}
	return out
}

func oneRecordOf(t *testing.T, h *fakeHost, polls int) *tree.Node {
	t.Helper()
	nodes := agentNodes(h)
	if len(nodes) != 1 {
		t.Fatalf("%d agent records after %d polls, want 1", len(nodes), polls)
	}
	return nodes[0]
}

func TestAWrappedStartGetsOneRecord(t *testing.T) {
	st, h := wrappedRig(t)
	alive(h, 900, 901)
	e := wrappedStart("cwrap", "conv-w", "%1", 900, 901)
	polled(h, e)
	syncTimes(st, 6)
	n := oneRecordOf(t, h, 6)
	if n.LiveKey != e.Key || n.Outside || n.Status == tree.StatusKilled {
		t.Errorf("the record does not follow its listing: key %q outside %v status %q", n.LiveKey, n.Outside, n.Status)
	}
	if n.Process.AgentPID != 901 || n.Process.AgentStart != "S901" || n.Process.ProcUnknown {
		t.Errorf("the record's claude = %d %q (unknown %v), want the listed claude 901", n.Process.AgentPID, n.Process.AgentStart, n.Process.ProcUnknown)
	}
	if n.Process.TmuxPID != 900 || n.Process.TmuxPane != "%1" || n.Process.TmuxSession != "cwrap" {
		t.Errorf("the record's pane = %s %q pid %d, want the wrapper's pane", n.Process.TmuxSession, n.Process.TmuxPane, n.Process.TmuxPID)
	}
}

func TestAWrappedStartWhoseShellStartWasNotReadGetsOneRecord(t *testing.T) {
	st, h := wrappedRig(t)
	alive(h, 900, 901)
	e := wrappedStart("cwrap", "conv-w", "%1", 900, 901)
	e.StartedStart = ""
	polled(h, e)
	syncTimes(st, 6)
	n := oneRecordOf(t, h, 6)
	if n.Process.AgentPID != 901 || n.Process.AgentStart != "S901" || n.Process.ProcUnknown {
		t.Errorf("the record's claude = %d %q (unknown %v), want the listed claude 901", n.Process.AgentPID, n.Process.AgentStart, n.Process.ProcUnknown)
	}
}

func TestAPlainStartGetsOneRecordOfItsPanesProcess(t *testing.T) {
	st, h := wrappedRig(t)
	alive(h, 800)
	e := wrappedStart("cdirect", "conv-d", "%2", 800, 800)
	e.PanePID = 0
	polled(h, e)
	syncTimes(st, 6)
	n := oneRecordOf(t, h, 6)
	if n.LiveKey != e.Key || n.Process.AgentPID != 800 || n.Process.AgentStart != "S800" || n.Process.TmuxPID != 800 {
		t.Errorf("the record = key %q claude %d %q pane pid %d", n.LiveKey, n.Process.AgentPID, n.Process.AgentStart, n.Process.TmuxPID)
	}
}

func TestAWrapperThatExecsTheProgramIsAPlainStart(t *testing.T) {
	st, h := wrappedRig(t)
	alive(h, 810)
	e := wrappedStart("cexec", "conv-x", "%4", 810, 810)
	polled(h, e)
	syncTimes(st, 6)
	n := oneRecordOf(t, h, 6)
	if n.LiveKey != e.Key || n.Process.AgentPID != 810 || n.Process.AgentStart != "S810" {
		t.Errorf("the record = key %q claude %d %q", n.LiveKey, n.Process.AgentPID, n.Process.AgentStart)
	}
}

func TestAWrappedAgentWhoseClaudeIsStartedAgainKeepsItsRecord(t *testing.T) {
	st, h := wrappedRig(t)
	alive(h, 900, 901)
	e := wrappedStart("cwrap", "conv-w", "%1", 900, 901)
	polled(h, e)
	syncTimes(st, 3)
	first := oneRecordOf(t, h, 3)
	delete(h.running, 901)
	again := e
	again.PID, again.ProcStart, again.StartedHere = 902, "S902", false
	alive(h, 902)
	polled(h, again)
	syncTimes(st, 6)
	n := oneRecordOf(t, h, 9)
	if n.ID != first.ID || n.LiveKey != again.Key || n.Status == tree.StatusKilled {
		t.Errorf("the record after its claude started again = %s key %q status %q, want %s following it", n.ID, n.LiveKey, n.Status, first.ID)
	}
	if n.Process.AgentPID != 902 || n.Process.AgentStart != "S902" {
		t.Errorf("the record's claude = %d %q, want the new claude 902", n.Process.AgentPID, n.Process.AgentStart)
	}
}

func TestTwoWrappedAgentsInOneProjectGetARecordEach(t *testing.T) {
	st, h := wrappedRig(t)
	alive(h, 900, 901, 910, 911)
	a := wrappedStart("cwrap", "conv-a", "%1", 900, 901)
	b := wrappedStart("cwrap-2", "conv-b", "%5", 910, 911)
	polled(h, a, b)
	syncTimes(st, 6)
	nodes := agentNodes(h)
	if len(nodes) != 2 {
		t.Fatalf("%d agent records after six polls of two wrapped starts, want 2", len(nodes))
	}
	claudes := map[string]int{}
	for _, n := range nodes {
		claudes[n.LiveKey] = n.Process.AgentPID
	}
	if claudes[a.Key] != 901 || claudes[b.Key] != 911 {
		t.Errorf("records by key = %v, want %s on 901 and %s on 911", claudes, a.Key, b.Key)
	}
}

func TestAHandStartedWrappedClaudeIsAdoptedOnce(t *testing.T) {
	st, h := wrappedRig(t)
	alive(h, 920, 921)
	o := outsideEntry("sid-h", 921, "S921", "/p", "idle")
	o.PanePID, o.Pane, o.TmuxName, o.TmuxSession = 920, "%6", "mine", "mine"
	polled(h, o)
	syncTimes(st, 6)
	n := oneRecordOf(t, h, 6)
	if !n.Outside || n.Process.ClaudePID != 921 || n.Process.ClaudeStart != "S921" || n.Process.AgentPID != 0 {
		t.Errorf("the hand-started claude's record = outside %v claude %d %q agent pid %d", n.Outside, n.Process.ClaudePID, n.Process.ClaudeStart, n.Process.AgentPID)
	}
}

func arborRecords(h *fakeHost) []*tree.Node {
	var out []*tree.Node
	for _, n := range agentNodes(h) {
		if !n.Outside {
			out = append(out, n)
		}
	}
	return out
}

func TestTwoClaudesUnderOneWrapperAtTheFirstPollLearnNothing(t *testing.T) {
	st, h := wrappedRig(t)
	alive(h, 900, 901, 902)
	a := wrappedStart("cwrap", "conv-a", "%1", 900, 901)
	b := wrappedStart("cwrap", "conv-b", "%1", 900, 902)
	polled(h, a, b)
	syncTimes(st, 6)
	recs := arborRecords(h)
	if len(recs) != 1 {
		t.Fatalf("%d Arbor records after six polls of two claudes under one wrapper, want 1", len(recs))
	}
	if p := recs[0].Process; p.AgentPID != 900 || p.AgentStart != "S900" || p.TmuxPID != 900 {
		t.Errorf("the record's claude = %d %q pane pid %d, want the wrapper: neither claude is learned", p.AgentPID, p.AgentStart, p.TmuxPID)
	}
}

func TestASecondClaudeInALearnedPaneIsNotArbors(t *testing.T) {
	for _, conv := range []string{"conv-w", "conv-other"} {
		st, h := wrappedRig(t)
		alive(h, 900, 901)
		e := wrappedStart("cwrap", "conv-w", "%1", 900, 901)
		polled(h, e)
		syncTimes(st, 2)
		first := oneRecordOf(t, h, 2)
		before, _ := json.Marshal(first.Process)
		alive(h, 903)
		second := wrappedStart("cwrap", conv, "%1", 900, 903)
		second.ID, second.Key = "term-second", "claude:term-second"
		polled(h, e, second)
		syncTimes(st, 6)
		recs := arborRecords(h)
		if len(recs) != 1 || recs[0].ID != first.ID {
			t.Fatalf("%s: %d Arbor records after a second claude, want the first one only", conv, len(recs))
		}
		after, _ := json.Marshal(recs[0].Process)
		if string(before) != string(after) || recs[0].LiveKey != e.Key {
			t.Errorf("%s: the first record changed: %s -> %s, key %q", conv, before, after, recs[0].LiveKey)
		}
		if p := recs[0].Process; p.AgentPID != 901 || p.TmuxPID != 900 {
			t.Errorf("%s: the keys of the first record reach claude %d pane pid %d, want 901 below 900", conv, p.AgentPID, p.TmuxPID)
		}
		for _, n := range agentNodes(h) {
			if n.Process.AgentPID == 903 || n.LiveKey == second.Key && !n.Outside {
				t.Errorf("%s: the second claude has an Arbor record: %+v", conv, n.Process)
			}
		}
	}
}

func TestAStartThatNamedAConversationLearnsOnlyThatConversation(t *testing.T) {
	for _, c := range []struct {
		listed string
		want   int
	}{{"conv-named", 901}, {"conv-else", 900}} {
		st, h := wrappedRig(t)
		alive(h, 900, 901)
		e := wrappedStart("cwrap", c.listed, "%1", 900, 901)
		e.StartedConv = "conv-named"
		polled(h, e)
		syncTimes(st, 6)
		recs := arborRecords(h)
		if len(recs) != 1 || recs[0].Process.AgentPID != c.want {
			var pids []int
			for _, n := range recs {
				pids = append(pids, n.Process.AgentPID)
			}
			t.Errorf("listed %s: Arbor records hold %v, want one holding %d", c.listed, pids, c.want)
		}
	}
}

func TestAPlainStartWritesTheRecordItWroteBefore(t *testing.T) {
	for _, c := range []struct{ start, server string }{{"S800", "srv-start"}, {"", "srv-start"}, {"S800", ""}} {
		started := c.start
		st, h := wrappedRig(t)
		alive(h, 800)
		e := wrappedStart("cdirect", "conv-d", "%2", 800, 800)
		e.PanePID, e.StartedStart, e.StartedServer = 0, c.start, c.server
		polled(h, e)
		syncTimes(st, 1)
		n := oneRecordOf(t, h, 1)
		was := &tree.Node{ID: n.ID, Type: tree.NodeAgent}
		start, server := e.StartedStart, e.StartedServer
		if start == "" && e.PID == e.StartedPID {
			start = e.ProcStart
		}
		if server == "" {
			server, _ = h.TmuxServer()
		}
		tracking.WriteProcess(was, tracking.Written{Pane: tracking.Pane{Server: server, Session: e.TmuxName, ID: e.StartedPane, First: tracking.Proc{PID: e.StartedPID, Start: start}}, At: time.UnixMilli(n.Process.ProcAt)})
		got, _ := json.Marshal(n.Process)
		want, _ := json.Marshal(was.Process)
		if string(got) != string(want) {
			t.Errorf("start read %q server %q: the record\n%s\nwant the one written before\n%s", started, c.server, got, want)
		}
	}
}

func TestAPlainStartBesideAnEndedRecordOfItsProcessIsWrittenAsBefore(t *testing.T) {
	st, h := wrappedRig(t)
	alive(h, 800)
	e := wrappedStart("cdirect", "conv-d", "%2", 800, 800)
	e.PanePID = 0
	old, err := h.tree.AddAgentNode(tree.RootID, "cdirect", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	old.AgentRuntime = tree.RuntimeClaude
	tracking.WriteProcess(old, tracking.Written{Pane: tracking.Pane{Server: "srv", Session: "cdirect", ID: "%2", First: tracking.Proc{PID: 800, Start: "S800"}}, At: time.Now()})
	old.Status = tree.StatusKilled
	polled(h, e)
	syncTimes(st, 3)
	n := oneRecordOf(t, h, 3)
	if n.ID == old.ID || n.Status == tree.StatusKilled || n.LiveKey != e.Key || n.Process.AgentPID != 800 {
		t.Errorf("the plain start's record = %s status %q key %q claude %d, want a new record, as before, not the ended %s", n.ID, n.Status, n.LiveKey, n.Process.AgentPID, old.ID)
	}
}

func TestASecondClaudeAdoptedInALearnedPaneStaysOutside(t *testing.T) {
	st, h := wrappedRig(t)
	alive(h, 900, 901, 903)
	e := wrappedStart("cwrap", "conv-w", "%1", 900, 901)
	polled(h, e)
	syncTimes(st, 2)
	first := oneRecordOf(t, h, 2)
	o := outsideEntry("conv-h", 903, "S903", "/p", "idle")
	o.PanePID, o.Pane, o.TmuxName, o.TmuxSession = 900, "%1", "cwrap", "cwrap"
	polled(h, e, o)
	syncTimes(st, 2)
	second := wrappedStart("cwrap", "conv-h", "%1", 900, 903)
	second.ID, second.Key = o.ID, o.Key
	polled(h, e, second)
	syncTimes(st, 3)
	for _, n := range agentNodes(h) {
		switch {
		case n.ID == first.ID:
			if n.Outside || n.Process.AgentPID != 901 || n.LiveKey != e.Key {
				t.Errorf("the first record changed: outside %v claude %d key %q", n.Outside, n.Process.AgentPID, n.LiveKey)
			}
		case !n.Outside:
			t.Errorf("the second claude's record became Arbor's: %s claude %d key %q", n.ID, n.Process.AgentPID, n.LiveKey)
		}
	}
}

func TestAStopOnARecordThatLearnedItsClaudeActsOnThePanesProcess(t *testing.T) {
	st, h := wrappedRig(t)
	alive(h, 900, 901)
	e := wrappedStart("cwrap", "conv-w", "%1", 900, 901)
	polled(h, e)
	syncTimes(st, 2)
	n := oneRecordOf(t, h, 2)
	if n.Process.AgentPID != 901 {
		t.Fatalf("the record did not learn its claude: %d", n.Process.AgentPID)
	}
	if h.sources == nil {
		h.sources = map[string]SideSource{}
	}
	h.sources[agentKey(n)] = SideSource{ListedPane: "%1"}
	if d, why := st.planDelete(n); why != "" || d.Kind != deleteStarted || d.PID != 900 || d.Pane != "%1" {
		t.Errorf("delete's stop = kind %v pane %q pid %d (%q), want the pane %%1's own process 900", d.Kind, d.Pane, d.PID, why)
	}
	n.ClaudeCwd = h.Project().Path
	if p, why := st.planFolder(n); why != "" || p.PID != 900 || p.Pane != "%1" {
		t.Errorf("w's stop = pane %q pid %d (%q), want the pane %%1's own process 900", p.Pane, p.PID, why)
	}
}
