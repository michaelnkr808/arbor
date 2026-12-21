package tracking

import "testing"

// A record Arbor paused (w) or stopped like a restart (p) has no live claim,
// so it binds nothing; but until a poll stops listing its old process, that
// listing is the record's (rule row 2): its paused row stands for it, and
// the listing is hidden. Only provably that process: its pid with the start
// the record holds, or its pid with no process left.
func TestAStoppedRecordsOldListingIsItsUntilTheProcessIsAnother(t *testing.T) {
	rec := base(direct)
	rec.Claude, rec.FirstClaudeSeen = Proc{direct.pid, direct.start}, true
	rec.Live, rec.Replacing = false, Proc{direct.pid, direct.start}
	s := direct.sighting(true)
	if ix := Build([]RecordFacts{rec}, []Sighting{s}, psOf(false, direct)); !ix.Stopped(s.ListID) {
		t.Error("the very process the pause stopped is not hidden behind its record")
	}
	gone := direct.sighting(false)
	if ix := Build([]RecordFacts{rec}, []Sighting{gone}, psOf(false)); !ix.Stopped(gone.ListID) {
		t.Error("the stopped process, ended but still listed, is not hidden behind its record")
	}
	if ix := Build([]RecordFacts{rec}, []Sighting{gone}, psOf(true)); ix.Stopped(gone.ListID) {
		t.Error("a listing ps can't tell about was hidden")
	}
	reused := others(direct)[0]
	if ix := Build([]RecordFacts{rec}, []Sighting{reused.sighting(true)}, psOf(false, reused)); ix.Stopped(reused.sighting(true).ListID) {
		t.Error("another process on the reused pid was hidden behind the stopped record")
	}
	rec.Replacing = Proc{}
	if ix := Build([]RecordFacts{rec}, []Sighting{s}, psOf(false, direct)); ix.Stopped(s.ListID) {
		t.Error("a stopped record that noted no stop hid a live process")
	}
	if ix := Build([]RecordFacts{rec}, []Sighting{gone}, psOf(false)); !ix.Stopped(gone.ListID) {
		t.Error("a paused record's own process, ended but still listed in its pane, is not hidden (Arbor opened again since the pause)")
	}
	elsewhere := gone
	elsewhere.Pane.ID = "%9"
	if ix := Build([]RecordFacts{rec}, []Sighting{elsewhere}, psOf(false)); ix.Stopped(elsewhere.ListID) {
		t.Error("an ended listing in another pane was hidden behind the paused record")
	}
}

// The process a start of a record replaced, still listed, is that record's
// row (rule row 2: Index.ReplacedBy), unless a record is bound to it.
func TestAReplacedListingIsItsRecordsRow(t *testing.T) {
	rec := base(direct)
	rec.Claude, rec.FirstClaudeSeen = Proc{direct.pid + 1, "S-new"}, true
	rec.Replacing = Proc{direct.pid, direct.start}
	s := direct.sighting(true)
	ix := Build([]RecordFacts{rec}, []Sighting{s}, psOf(false, direct))
	if r, ok := ix.ReplacedBy(s.ListID); !ok || r.Node != rec.Node {
		t.Errorf("the replaced listing: %+v %v", r, ok)
	}
	if !rec.Live || ix.Stopped(s.ListID) {
		t.Errorf("the process a live record's start replaced is taken for one Arbor stopped for a record with no live claim (live %v)", rec.Live)
	}
	other := base(direct)
	other.Node, other.Claude, other.FirstClaudeSeen = "1.2", Proc{direct.pid, direct.start}, true
	ix = Build([]RecordFacts{rec, other}, []Sighting{s}, psOf(false, direct))
	if _, ok := ix.ReplacedBy(s.ListID); ok {
		t.Error("a listing bound to a record is the replacing record's row")
	}
}

// One process has one record (guarantee 1 in agent-tracking.md): a listing whose very process a
// paused record still holds is Held, so no start record is written onto a
// node of its own; the record itself is not "another".
func TestAProcessAPausedRecordHoldsIsHeld(t *testing.T) {
	rec := base(direct)
	rec.Claude, rec.FirstClaudeSeen, rec.Live = Proc{direct.pid, direct.start}, true, false
	s := direct.sighting(true)
	ix := Build([]RecordFacts{rec}, []Sighting{s}, psOf(false, direct))
	if !ix.Held(s.ListID, "p", "1.9") {
		t.Error("the paused record's process is not held")
	}
	if ix.Held(s.ListID, "p", "1.1") {
		t.Error("the record counts as another holder of its own process")
	}
	reused := others(direct)[0]
	if ix := Build([]RecordFacts{rec}, []Sighting{reused.sighting(true)}, psOf(false, reused)); ix.Held(reused.sighting(true).ListID, "p", "1.9") {
		t.Error("a reused pid is held by the record of the ended process")
	}
	// A record that does not know its claude's start (written while ps could
	// not read it) holds its pid in its own pane and session only.
	unknown := base(direct)
	unknown.Claude, unknown.IdentityUnknown = Proc{direct.pid, ""}, true
	if ix := Build([]RecordFacts{unknown}, []Sighting{s}, psOf(false, direct)); !ix.Held(s.ListID, "p", "1.9") {
		t.Error("its own pane: not held")
	}
	moved := s
	moved.Pane.ID = "%9"
	if ix := Build([]RecordFacts{unknown}, []Sighting{moved}, psOf(false, direct)); ix.Held(moved.ListID, "p", "1.9") {
		t.Error("its pid in another pane is held by it")
	}
}
