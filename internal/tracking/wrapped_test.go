package tracking

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/tree"
)

func wrappedNode() *tree.Node { return &tree.Node{ID: "1.1", Type: tree.NodeAgent} }

func startedPane(pid int, start string) Pane { return Pane{"srv1", "cwrap", "%1", Proc{pid, start}} }

func TestAWrappedStartThatLearnsIsWrittenWithTheListedClaude(t *testing.T) {
	n := wrappedNode()
	WriteStarted(n, Written{Pane: startedPane(900, "S900"), At: t0}, Proc{901, "S901"}, true)
	p := n.Process
	if p.AgentPID != 901 || p.AgentStart != "S901" || p.ProcUnknown {
		t.Errorf("claude = %d %q unknown %v, want the listed claude 901", p.AgentPID, p.AgentStart, p.ProcUnknown)
	}
	if p.TmuxPID != 900 || p.PaneStart != "S900" || p.TmuxPane != "%1" || p.ProcServer != "srv1" {
		t.Errorf("pane = pid %d start %q pane %q server %q, want the wrapper's", p.TmuxPID, p.PaneStart, p.TmuxPane, p.ProcServer)
	}
	s := Sighting{ListID: "term-c1", Conv: "c1", Proc: Proc{901, "S901"}, Pane: Pane{"srv1", "cwrap", "%1", Proc{900, "S900"}}, Interactive: true}
	if v := Binds(FactsOf("p", n, false), s, func(int) (string, bool) { return "", false }); v.Answer != Yes || v.Row != "3" {
		t.Errorf("the next poll's verdict = %+v, want yes by row 3", v)
	}
}

func TestAWrappedStartThatLearnsNothingHoldsThePanesProcess(t *testing.T) {
	n := wrappedNode()
	WriteStarted(n, Written{Pane: startedPane(900, "S900"), At: t0}, Proc{901, "S901"}, false)
	if p := n.Process; p.AgentPID != 900 || p.AgentStart != "S900" || p.TmuxPID != 900 {
		t.Errorf("claude = %d %q pane pid %d, want the start's own process", p.AgentPID, p.AgentStart, p.TmuxPID)
	}
}

func TestAPlainStartIsWrittenAsTheStartReadIt(t *testing.T) {
	n := wrappedNode()
	WriteStarted(n, Written{Pane: startedPane(800, ""), At: t0}, Proc{800, "S800"}, false)
	if p := n.Process; p.AgentPID != 800 || p.AgentStart != "S800" || p.PaneStart != "S800" || p.ProcUnknown {
		t.Errorf("a plain start with no start read = claude %d %q pane start %q unknown %v, want the listed start", p.AgentPID, p.AgentStart, p.PaneStart, p.ProcUnknown)
	}
	n = wrappedNode()
	WriteStarted(n, Written{Pane: startedPane(800, "S800"), At: t0}, Proc{800, "S-other"}, false)
	if p := n.Process; p.AgentPID != 800 || p.AgentStart != "S800" || p.PaneStart != "S800" {
		t.Errorf("a plain start = claude %d %q pane start %q, want the start it read", p.AgentPID, p.AgentStart, p.PaneStart)
	}
	n = wrappedNode()
	WriteStarted(n, Written{Pane: startedPane(900, ""), At: t0}, Proc{901, "S901"}, false)
	if p := n.Process; p.PaneStart != "" || p.AgentPID != 900 {
		t.Errorf("a wrapped start whose shell start was not read = claude %d pane start %q, want the shell with no start: its child's start is not the shell's", p.AgentPID, p.PaneStart)
	}
}

func TestAStartLearnsItsClaudeOnlyWhenOneListingProvesIt(t *testing.T) {
	shell := Proc{900, "S900"}
	cases := []struct {
		name            string
		first, listed   Proc
		conv, startConv string
		qualifying      int
		want            bool
	}{
		{"one claude below the shell", shell, Proc{901, "S901"}, "c1", "", 1, true},
		{"the conversation the start named", shell, Proc{901, "S901"}, "c1", "c1", 1, true},
		{"another conversation than the start named", shell, Proc{901, "S901"}, "c2", "c1", 1, false},
		{"two claudes in the pane", shell, Proc{901, "S901"}, "c1", "", 2, false},
		{"no listing counted", shell, Proc{901, "S901"}, "c1", "", 0, false},
		{"a claude with no start", shell, Proc{901, ""}, "c1", "", 1, false},
		{"the pane's own process", Proc{800, "S800"}, Proc{800, "S800"}, "c1", "", 1, false},
	}
	for _, c := range cases {
		if got := LearnsAtStart(c.first, c.listed, c.conv, c.startConv, c.qualifying); got != c.want {
			t.Errorf("%s: learns %v, want %v", c.name, got, c.want)
		}
	}
}

func TestAStartIsUsedOnceARecordHoldsItsPaneAndProcess(t *testing.T) {
	n := wrappedNode()
	WriteStarted(n, Written{Pane: startedPane(900, "S900"), At: t0}, Proc{901, "S901"}, true)
	learned := FactsOf("p", n, false)
	c1 := Sighting{Source: Local, ListID: "term-c1", Conv: "c1", Proc: Proc{901, "S901"}, Pane: startedPane(900, "S900"), Interactive: true}
	c2 := Sighting{Source: Local, ListID: "term-c2", Conv: "c1", Proc: Proc{902, "S902"}, Pane: startedPane(900, "S900"), Interactive: true}
	ix := Build([]RecordFacts{learned}, []Sighting{c1, c2}, nil)
	if ix.StartHeld(startedPane(900, "S900"), "term-c1") {
		t.Error("the claude the record learned finds its own start used")
	}
	if !ix.StartHeld(startedPane(900, "S900"), "term-c2") {
		t.Error("a second claude in the pane finds the start unused")
	}
	if !ix.StartHeld(startedPane(900, "S900"), "term-none") {
		t.Error("a listing no record binds finds the start unused")
	}
	if !ix.StartHeld(startedPane(900, ""), "term-c2") || !ix.StartHeld(Pane{"", "cwrap", "%1", Proc{900, "S900"}}, "term-c2") {
		t.Error("a start whose shell start or server was not read finds the start unused")
	}
	for _, p := range []Pane{startedPane(901, "S900"), startedPane(900, "S-other"), {"srv2", "cwrap", "%1", Proc{900, "S900"}}, {"srv1", "cwrap", "%2", Proc{900, "S900"}}, {"srv1", "cwrap", "", Proc{900, "S900"}}, {"srv1", "cwrap", "%1", Proc{1, "S900"}}} {
		if ix.StartHeld(p, "term-c2") {
			t.Errorf("a start the record does not hold (%+v) is used", p)
		}
	}
	other := wrappedNode()
	other.ID = "1.2"
	WriteProcess(other, Written{Pane: Pane{"srv1", "cother", "%7", Proc{700, "S700"}}, At: t0})
	if Build([]RecordFacts{FactsOf("p", other, false)}, []Sighting{c2}, nil).StartHeld(startedPane(900, "S900"), "term-c2") {
		t.Error("a record in another pane uses the start")
	}
	stray := wrappedNode()
	stray.ID = "1.3"
	WriteProcess(stray, Written{Pane: Pane{"srv1", "cwrap", "", Proc{900, "S900"}}, At: t0})
	if Build([]RecordFacts{FactsOf("p", stray, false)}, []Sighting{c2}, nil).StartHeld(Pane{"srv1", "cwrap", "", Proc{900, "S900"}}, "term-c2") {
		t.Error("a start with no pane id is used")
	}
	none := wrappedNode()
	none.ID = "1.4"
	none.Process.TmuxPane, none.Process.TmuxSession, none.Process.ProcServer = "%9", "cnone", "srv1"
	if Build([]RecordFacts{FactsOf("p", none, false)}, []Sighting{c2}, nil).StartHeld(Pane{"srv1", "cnone", "%9", Proc{}}, "term-c2") {
		t.Error("a record with no process uses a start with none")
	}
}

func TestAStartIsUsedByTheSameNodeIDInAnotherProject(t *testing.T) {
	held := wrappedNode()
	WriteStarted(held, Written{Pane: startedPane(900, "S900"), At: t0}, Proc{901, "S901"}, true)
	elsewhere := wrappedNode()
	WriteStarted(elsewhere, Written{Pane: Pane{"srv1", "cother", "%2", Proc{800, "S800"}}, At: t0}, Proc{902, "S902"}, true)
	c := Sighting{Source: Local, ListID: "term-c", Conv: "c1", Proc: Proc{902, "S902"}, Pane: Pane{"srv1", "cother", "%2", Proc{800, "S800"}}, Interactive: true}
	ix := Build([]RecordFacts{FactsOf("p", held, false), FactsOf("q", elsewhere, false)}, []Sighting{c}, nil)
	if r, ok := ix.Bound("term-c"); !ok || r.Project != "q" || r.Node != held.ID {
		t.Fatalf("the listing is not bound to q's record of the same node id: %+v %v", r, ok)
	}
	if !ix.StartHeld(startedPane(900, "S900"), "term-c") {
		t.Error("a start held by p's record finds itself unused because q's record of the same node id binds the listing")
	}
}

func TestAStartIsUsedByAnotherRecordOfTheBoundRecordsProject(t *testing.T) {
	own := wrappedNode()
	WriteStarted(own, Written{Pane: startedPane(900, "S900"), At: t0}, Proc{901, "S901"}, true)
	other := wrappedNode()
	other.ID = "1.2"
	WriteProcess(other, Written{Pane: startedPane(900, "S900"), At: t0})
	c := Sighting{Source: Local, ListID: "term-c", Conv: "c1", Proc: Proc{901, "S901"}, Pane: startedPane(900, "S900"), Interactive: true}
	ix := Build([]RecordFacts{FactsOf("p", own, false), FactsOf("p", other, false)}, []Sighting{c}, nil)
	if r, ok := ix.Bound("term-c"); !ok || r.Node != own.ID {
		t.Fatalf("the listing is not bound to its own record: %+v %v", r, ok)
	}
	if !ix.StartHeld(startedPane(900, "S900"), "term-c") {
		t.Error("a start another record of the same project holds finds itself unused")
	}
}
