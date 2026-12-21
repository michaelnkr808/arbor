package tracking

import (
	"testing"
	"time"
)

func TestAStartIsTakenByARecordWrittenInItsPaneSinceTheAsk(t *testing.T) {
	asked := time.Now()
	marks := wrappedNode()
	WriteProcess(marks, Written{Pane: Pane{"srv1", "cwrap", "%1", Proc{901, "S901"}}, At: asked.Add(800 * time.Millisecond)})
	c1 := Sighting{Source: Local, ListID: "term-c1", Conv: "c1", Proc: Proc{901, "S901"}, Pane: startedPane(900, "S900"), Interactive: true}
	c2 := Sighting{Source: Local, ListID: "term-c2", Conv: "c2", Proc: Proc{902, "S902"}, Pane: startedPane(900, "S900"), Interactive: true}
	ix := Build([]RecordFacts{FactsOf("p", marks, false)}, []Sighting{c1, c2}, nil)
	if ix.StartHeld(startedPane(900, "S900"), "term-c2") {
		t.Fatal("the marks record holds the wrapper: this test needs one that holds only the claude")
	}
	if !ix.StartTaken(startedPane(900, "S900"), "term-c2", asked) {
		t.Error("a second claude under the wrapper finds the start unused though a record of this start holds the pane")
	}
	if !ix.StartTaken(startedPane(900, "S900"), "term-c2", asked.Add(1300*time.Millisecond)) {
		t.Error("a record written half a second before the ask does not take the start")
	}
	if ix.StartTaken(startedPane(900, "S900"), "term-c1", asked) {
		t.Error("the claude the record holds finds its own start taken")
	}
	if ix.StartTaken(startedPane(900, "S900"), "term-c2", asked.Add(3*time.Second)) {
		t.Error("a record written more than a second before the ask takes the start")
	}
	if ix.StartTaken(startedPane(900, "S900"), "term-c2", time.Time{}) {
		t.Error("a start with no ask time is taken")
	}
	if ix.StartTaken(Pane{"srv1", "cwrap", "%2", Proc{900, "S900"}}, "term-c2", asked) || ix.StartTaken(Pane{"srv2", "cwrap", "%1", Proc{900, "S900"}}, "term-c2", asked) {
		t.Error("a record in another pane or on another server takes the start")
	}
}

func TestAStartIsTakenByAnotherRecordThanTheOneItsClaudeIsBoundTo(t *testing.T) {
	asked := time.Now()
	marks := wrappedNode()
	WriteProcess(marks, Written{Pane: Pane{"srv1", "cwrap", "%1", Proc{901, "S901"}}, At: asked})
	c1 := Sighting{Source: Local, ListID: "term-c1", Conv: "c1", Proc: Proc{901, "S901"}, Pane: startedPane(900, "S900"), Interactive: true}
	for _, other := range []struct{ project, node string }{{"q", marks.ID}, {"p", "1.2"}} {
		o := wrappedNode()
		o.ID = other.node
		WriteProcess(o, Written{Pane: Pane{"srv1", "cwrap", "%1", Proc{903, "S903"}}, At: asked})
		ix := Build([]RecordFacts{FactsOf("p", marks, false), FactsOf(other.project, o, false)}, []Sighting{c1}, nil)
		if !ix.StartTaken(startedPane(900, "S900"), "term-c1", asked) {
			t.Errorf("record %s of project %s in the pane does not take the start from the claude bound to record %s of p", other.node, other.project, marks.ID)
		}
	}
}
