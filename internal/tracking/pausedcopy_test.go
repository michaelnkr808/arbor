package tracking

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/tree"
)

func pausedIn(session string) RecordFacts {
	rec, _, _ := reconcileRig()
	rec.Live, rec.KeepsName, rec.Pane.Session = false, true, session
	return rec
}

func byKeyStep(t *testing.T, records []SyncRecord, all []RecordFacts, key string) Match {
	t.Helper()
	_, _, ps := reconcileRig()
	ix := Build(all, nil, ps)
	return Reconcile(ix, "a", records, []SyncListing{{Key: key, ByKey: true}}, 3, nil).Listings[key]
}

func TestAPausedAgentGetsNoSecondRecordFromAnotherWindowsStartingRow(t *testing.T) {
	rec := pausedIn("x")
	paused := SyncRecord{Facts: rec, Key: "claude:L1", ProcKnown: true, Gone: true}
	if m := byKeyStep(t, []SyncRecord{paused}, []RecordFacts{rec}, "tmux:x"); m.Step != Skip {
		t.Errorf("the starting row of x right after another window paused x: %+v, want skip", m)
	}

	_, _, ps := reconcileRig()
	early := RecordFacts{Project: "a", Node: "1.2", Live: true, Keyed: true}
	starting := paused
	starting.Starting = true
	s := Sighting{ListID: "L2", Conv: "c1", Proc: Proc{300, "S300"}, Interactive: true,
		Pane: Pane{Server: "srv", Session: "x", ID: "%9", First: Proc{300, "S300"}}}
	ix := Build([]RecordFacts{rec, early}, []Sighting{s}, ps)
	l := SyncListing{Key: "claude:L2", ListID: "L2", Conv: "c1", TmuxKey: "tmux:x"}
	if m := Reconcile(ix, "a", []SyncRecord{starting, {Facts: early, Key: "tmux:x"}}, []SyncListing{l}, 3, nil).Listings["claude:L2"]; m.Step != Skip {
		t.Errorf("the new process of x while w brings x back, with a node made for x's starting row: %+v, want skip", m)
	}
	if m := Reconcile(ix, "a", []SyncRecord{paused, {Facts: early, Key: "tmux:x"}}, []SyncListing{l}, 3, nil).Listings["claude:L2"]; m.Step != Follow || m.Node != "1.2" {
		t.Errorf("the same listing with no start under way: %+v, want the node made for its starting row", m)
	}
	held := Reconcile(ix, "a", []SyncRecord{starting, {Facts: early, Key: "tmux:x"}}, []SyncListing{l}, 3, nil).Fates
	none := Reconcile(ix, "a", []SyncRecord{starting, {Facts: early, Key: "tmux:x"}}, nil, 3, nil).Fates
	for _, n := range []string{"1.1", "1.2"} {
		if held[n] != none[n] {
			t.Errorf("fate of %s with the held-back listing %v, with no listing %v: want the same", n, held[n], none[n])
		}
	}
}

func TestAKeptNameHoldsBackOnlyItsOwnStartingRow(t *testing.T) {
	rec := pausedIn("x")
	paused := SyncRecord{Facts: rec, Key: "claude:L1", ProcKnown: true, Gone: true}
	for _, c := range []struct {
		key  string
		want Step
	}{
		{"tmux:x", Skip},
		{"tmux:x-2", Make},
		{"tmux:xy", Make},
		{"codex:x", Make},
		{"claude:x", Make},
	} {
		if m := byKeyStep(t, []SyncRecord{paused}, []RecordFacts{rec}, c.key); m.Step != c.want {
			t.Errorf("row %s while x is paused: %+v, want %v", c.key, m, c.want)
		}
	}

	stopped := pausedIn("x-3")
	if m := byKeyStep(t, nil, []RecordFacts{stopped}, "tmux:x"); m.Step != Make {
		t.Errorf("row tmux:x while x-3 is kept: %+v, want make (the exact name only)", m)
	}

	ended := rec
	ended.KeepsName = false
	if m := byKeyStep(t, []SyncRecord{{Facts: ended, Key: "claude:L1", Ended: true}}, []RecordFacts{ended}, "tmux:x"); m.Step != Make {
		t.Errorf("row tmux:x after x ended: %+v, want make (an ended record keeps no name)", m)
	}

	other := rec
	other.Project, other.Node = "b", "4.1"
	if m := byKeyStep(t, nil, []RecordFacts{other}, "tmux:x"); m.Step != Skip {
		t.Errorf("row tmux:x in project a while project b keeps x: %+v, want skip", m)
	}
}

func TestAKeptNameLeavesProcessListingsAndLiveRecordsAlone(t *testing.T) {
	rec := pausedIn("x")
	paused := SyncRecord{Facts: rec, Key: "claude:L1", ProcKnown: true, Gone: true}
	_, _, ps := reconcileRig()
	s := Sighting{ListID: "L7", Conv: "c7", Proc: Proc{700, "S700"}, Interactive: true,
		Pane: Pane{Server: "srv", Session: "x", ID: "%7", First: Proc{650, "S650"}}}
	ix := Build([]RecordFacts{rec}, []Sighting{s}, ps)
	l := SyncListing{Key: "claude:L7", ListID: "L7", Conv: "c7", TmuxKey: "tmux:x"}
	if m := Reconcile(ix, "a", []SyncRecord{paused}, []SyncListing{l}, 3, nil).Listings["claude:L7"]; m.Step != Make {
		t.Errorf("a claude the owner ran by hand in x while x is paused: %+v, want make", m)
	}

	resumed := rec
	resumed.Live, resumed.KeepsName = true, false
	if m := byKeyStep(t, []SyncRecord{{Facts: resumed, Key: "tmux:x"}}, []RecordFacts{resumed}, "tmux:x"); m.Step != Follow || m.Node != "1.1" {
		t.Errorf("the starting row of x after its own w wrote it again: %+v, want its record", m)
	}
	starting := paused
	starting.Starting = true
	if m := byKeyStep(t, []SyncRecord{starting}, []RecordFacts{rec}, "tmux:x"); m.Step != Skip {
		t.Errorf("the starting row of x while its own w is under way: %+v, want skip", m)
	}

	codex := RecordFacts{Project: "a", Node: "1.5", Live: true}
	codexRec := SyncRecord{Facts: codex, Key: "codex:x", ByKey: true}
	if m := byKeyStep(t, []SyncRecord{paused, codexRec}, []RecordFacts{rec}, "codex:x"); m.Step != Follow || m.Node != "1.5" {
		t.Errorf("a Codex row of x while a Claude x is paused: %+v, want its own record", m)
	}
}

func TestARecordKeepsItsNameOnlyWhilePausedOrStopped(t *testing.T) {
	mk := func(outside bool) *tree.Node {
		n := &tree.Node{ID: "1.1", Type: tree.NodeAgent, ResumeID: "c1"}
		if outside {
			Adopt(n, AdoptedProc{PID: 100, Start: "S100", Session: "x", Pane: "%1", PanePID: 90})
		} else {
			WriteProcess(n, Written{Pane: Pane{Server: "srv", Session: "x", ID: "%1", First: Proc{100, "S100"}}})
		}
		return n
	}
	for _, outside := range []bool{false, true} {
		cases := []struct {
			what string
			set  func(*tree.Node)
			want bool
		}{
			{"running", func(*tree.Node) {}, false},
			{"paused", func(n *tree.Node) { n.Paused = true }, true},
			{"stopped by a restart", func(n *tree.Node) { n.StoppedByRestart = true }, true},
			{"paused and ended", func(n *tree.Node) { n.Paused, n.Status = true, tree.StatusKilled }, false},
			{"stopped and folded", func(n *tree.Node) { n.StoppedByRestart, n.Status = true, tree.StatusFolded }, false},
			{"paused and ended by you", func(n *tree.Node) { n.Paused, n.EndedByYou = true, true }, false},
		}
		for _, c := range cases {
			n := mk(outside)
			c.set(n)
			if got := FactsOf("p", n, false).KeepsName; got != c.want {
				t.Errorf("outside %v, %s: keeps its name %v, want %v", outside, c.what, got, c.want)
			}
		}
	}
	n := mk(true)
	n.Paused = true
	if !Build([]RecordFacts{FactsOf("p", n, false)}, nil, nil).NameKept("x") {
		t.Error("a paused adopted record does not keep its session's name")
	}
}

func TestAStartLeavesTheStartingRowNodeOfAnotherAgentOfItsPlainName(t *testing.T) {
	rec := pausedIn("arb")
	starting := SyncRecord{Facts: rec, Key: "claude:L1", ProcKnown: true, Gone: true, Starting: true}
	fresh := RecordFacts{Project: "a", Node: "1.3", Live: true, Keyed: true}
	_, _, ps := reconcileRig()
	s := Sighting{ListID: "L3", Conv: "c3", Proc: Proc{330, "S330"}, Interactive: true,
		Pane: Pane{Server: "srv", Session: "arb-2", ID: "%3", First: Proc{330, "S330"}}}
	ix := Build([]RecordFacts{rec, fresh}, []Sighting{s}, ps)
	l := SyncListing{Key: "claude:L3", ListID: "L3", Conv: "c3", TmuxKey: "tmux:arb-2"}
	for poll := 1; poll <= 4; poll++ {
		p := Reconcile(ix, "a", []SyncRecord{starting, {Facts: fresh, Key: "tmux:arb-2"}}, []SyncListing{l}, 3, func(string) int { return poll })
		if m := p.Listings["claude:L3"]; m.Step != Follow || m.Node != "1.3" {
			t.Errorf("poll %d: a new agent arb-2 while arb is brought back: %+v, want its own node", poll, m)
		}
		if f, ok := p.Fates["1.3"]; ok {
			t.Errorf("poll %d: the node of arb-2 got fate %v while its process is listed", poll, f)
		}
	}
}

func TestAStartHoldsBackItsOwnProcessFromAStartingRowNode(t *testing.T) {
	rec := pausedIn("x")
	starting := SyncRecord{Facts: rec, Key: "claude:L1", ProcKnown: true, Gone: true, Starting: true}
	_, _, ps := reconcileRig()
	for _, c := range []struct {
		what, session, conv string
	}{
		{"under its own name in a new conversation", "x", "c9"},
		{"in its own conversation under x-2", "x-2", rec.Conv},
	} {
		mirror := RecordFacts{Project: "a", Node: "1.2", Live: true, Keyed: true}
		s := Sighting{ListID: "L2", Conv: c.conv, Proc: Proc{300, "S300"}, Interactive: true,
			Pane: Pane{Server: "srv", Session: c.session, ID: "%9", First: Proc{300, "S300"}}}
		ix := Build([]RecordFacts{rec, mirror}, []Sighting{s}, ps)
		l := SyncListing{Key: "claude:L2", ListID: "L2", Conv: c.conv, TmuxKey: "tmux:" + c.session}
		if m := Reconcile(ix, "a", []SyncRecord{starting, {Facts: mirror, Key: "tmux:" + c.session}}, []SyncListing{l}, 3, nil).Listings["claude:L2"]; m.Step != Skip {
			t.Errorf("the new process of x %s, with a node made for its starting row: %+v, want skip", c.what, m)
		}
	}
}

func TestAMirrorMadeJustBeforeThePauseIsWrittenGetsNoRowOnceTheNameIsKept(t *testing.T) {
	rec, _, ps := reconcileRig()
	rec.Pane.Session = "x"
	live := SyncRecord{Facts: rec, Key: "claude:L1", ProcKnown: true, Gone: true}
	row := SyncListing{Key: "tmux:x", ByKey: true}
	if m := Reconcile(Build([]RecordFacts{rec}, nil, ps), "a", []SyncRecord{live}, []SyncListing{row}, 3, nil).Listings["tmux:x"]; m.Step != Make {
		t.Fatalf("the starting row of x after claude stopped but before paused was written: %+v, want make", m)
	}
	paused := pausedIn("x")
	mirror := RecordFacts{Project: "a", Node: "1.2", Live: true, Keyed: true}
	records := []SyncRecord{{Facts: paused, Key: "claude:L1", ProcKnown: true, Gone: true}, {Facts: mirror, Key: "tmux:x", ByKey: true}}
	p := Reconcile(Build([]RecordFacts{paused, mirror}, nil, ps), "a", records, []SyncListing{row}, 3, nil)
	if m := p.Listings["tmux:x"]; m.Step != Skip {
		t.Errorf("the same row once x is paused, with the node it made: %+v, want skip", m)
	}
	if _, ok := p.Fates["1.2"]; !ok {
		t.Error("the node made for the row gets no fate once the row is held back")
	}
}
