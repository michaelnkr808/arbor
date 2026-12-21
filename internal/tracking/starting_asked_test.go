package tracking

import "testing"

func TestAStartAgainMatchesItsListingByTheAskedNameNotByShape(t *testing.T) {
	rec := func(session, asked string) []SyncRecord {
		return []SyncRecord{{Starting: true, Asked: asked, Facts: RecordFacts{Pane: Pane{Session: session}}}}
	}
	listing := func(name string) SyncListing { return SyncListing{TmuxKey: "tmux:" + name, Conv: "fresh"} }
	if !startingRecord(rec("arb-97-2", "arb-97"), listing("arb-97")) {
		t.Error("the start again of arb-97 that went back to its asked name is not the record's")
	}
	if !startingRecord(rec("arb-97-2", "arb-97"), listing("arb-97-3")) {
		t.Error("the start again of arb-97 under arb-97-3 is not the record's")
	}
	if startingRecord(rec("arb-97", "arb-97"), listing("arb")) {
		t.Error("another agent called arb was taken for the start again of arb-97")
	}
	if !startingRecord(rec("web-2", ""), listing("web")) {
		t.Error("a record with no asked name lost the shape rule")
	}
}
