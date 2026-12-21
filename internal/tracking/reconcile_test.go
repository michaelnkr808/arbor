package tracking

import (
	"testing"
	"time"
)

// The poll's sync of one project (Reconcile): which
// node follows which listing, which listing gets a node, and the fate of the
// records nothing binds.

func reconcileRig() (RecordFacts, Sighting, PS) {
	w := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	rec := RecordFacts{Project: "a", Node: "1.1", Live: true, Direct: true, Written: w, Conv: "c1", ListID: "L1", FirstClaudeSeen: true,
		Claude: Proc{100, "S100"}, Pane: Pane{Server: "srv", Session: "fa", ID: "%1", First: Proc{100, "S100"}}}
	s := Sighting{ListID: "L1", Conv: "c1", Proc: Proc{100, "S100"}, Interactive: true,
		Pane: Pane{Server: "srv", Session: "fa", ID: "%1", First: Proc{100, "S100"}}}
	ps := func(pid int) (string, bool) {
		if pid == 100 {
			return "S100", true
		}
		return "", true
	}
	return rec, s, ps
}

func TestReconcileFollowsTheBoundRecordAndMakesNodesForTheRest(t *testing.T) {
	rec, s, ps := reconcileRig()
	other := Sighting{ListID: "L2", Conv: "c9", Proc: Proc{200, "S200"}, Interactive: true}
	ix := Build([]RecordFacts{rec}, []Sighting{s, other}, ps)
	p := Reconcile(ix, "a", []SyncRecord{{Facts: rec, Key: "claude:L1", ProcKnown: true}},
		[]SyncListing{{Key: "claude:L1", ListID: "L1"}, {Key: "claude:L2", ListID: "L2"}}, 3, nil)
	if m := p.Listings["claude:L1"]; m.Step != Follow || m.Node != "1.1" || !m.ByRule {
		t.Errorf("the bound listing: %+v", m)
	}
	if m := p.Listings["claude:L2"]; m.Step != Make {
		t.Errorf("a listing no record claims: %+v", m)
	}
	if len(p.Fates) != 0 {
		t.Errorf("a followed record has a fate: %v", p.Fates)
	}
	// The same listing seen from another project's sync: its record is
	// there, so nothing is made here.
	p = Reconcile(ix, "b", nil, []SyncListing{{Key: "claude:L1", ListID: "L1"}}, 3, nil)
	if m := p.Listings["claude:L1"]; m.Step != Skip {
		t.Errorf("a listing bound in another project: %+v", m)
	}
}

func TestReconcileLeavesAnUndecidedListingAlone(t *testing.T) {
	rec, s, _ := reconcileRig()
	s.Proc.Start = ""
	unread := func(int) (string, bool) { return "", false } // ps gave no clean answer
	ix := Build([]RecordFacts{rec}, []Sighting{s}, unread)
	n := 0
	p := Reconcile(ix, "a", []SyncRecord{{Facts: rec, Key: "claude:L1", ProcKnown: true}},
		[]SyncListing{{Key: "claude:L1", ListID: "L1"}}, 3, func(string) int { n++; return n })
	if m := p.Listings["claude:L1"]; m.Step != Skip {
		t.Errorf("an undecided listing: %+v, want skipped (no node of its own)", m)
	}
	if f := p.Fates["1.1"]; f != Wait || n != 0 {
		t.Errorf("the record: %v after %d misses, want it to wait and count none", f, n)
	}
}

func TestReconcileCountsMissesByRecordAndEnds(t *testing.T) {
	rec, _, ps := reconcileRig()
	misses := map[string]int{}
	add := func(node string) int { misses[node]++; return misses[node] }
	r := SyncRecord{Facts: rec, Key: "claude:L1", ProcKnown: true, SeenAlive: true, ServerSame: true, CanResume: true}
	ix := Build([]RecordFacts{rec}, nil, ps)
	var fates []Fate
	for i := 0; i < 3; i++ {
		fates = append(fates, Reconcile(ix, "a", []SyncRecord{r}, nil, 3, add).Fates["1.1"])
	}
	if fates[0] != Missing || fates[1] != Missing || fates[2] != Ended || misses["1.1"] != 3 {
		t.Errorf("fates %v, misses %v", fates, misses)
	}
	// Never seen alive by this run: stopped by a restart (R offers it).
	misses = map[string]int{}
	r.SeenAlive = false
	for i := 0; i < 3; i++ {
		fates[i] = Reconcile(ix, "a", []SyncRecord{r}, nil, 3, add).Fates["1.1"]
	}
	if fates[2] != StoppedByRestart {
		t.Errorf("never seen alive: %v", fates)
	}
	// Its process still runs: it waits and counts nothing.
	misses = map[string]int{}
	r.ProcAlive = true
	if f := Reconcile(ix, "a", []SyncRecord{r}, nil, 3, add).Fates["1.1"]; f != Wait || misses["1.1"] != 0 {
		t.Errorf("a live process: %v, %d misses", f, misses["1.1"])
	}
	// ps can't tell: the miss counts, but the deciding poll waits.
	misses = map[string]int{}
	r.ProcAlive, r.ProcKnown = false, false
	for i := 0; i < 3; i++ {
		fates[i] = Reconcile(ix, "a", []SyncRecord{r}, nil, 3, add).Fates["1.1"]
	}
	if fates[0] != Missing || fates[2] != Wait {
		t.Errorf("ps unknown: %v", fates)
	}
}

func TestReconcileKeepsAnAdoptedRecordOnlyByItsOwnProjectsList(t *testing.T) {
	adopted := RecordFacts{Project: "a", Node: "1.1", Live: true, Conv: "c1", ListID: "L1", Claude: Proc{300, "S300"}, FirstClaudeSeen: true}
	moved := Sighting{ListID: "L7", Conv: "c7", Proc: Proc{300, "S300"}, Interactive: true} // its folder left the project
	ix := Build([]RecordFacts{adopted}, []Sighting{moved}, func(int) (string, bool) { return "S300", true })
	n := 0
	add := func(string) int { n++; return n }
	r := SyncRecord{Facts: adopted, Key: "claude:L1", ProcKnown: true, HereOnly: true}
	if f := Reconcile(ix, "a", []SyncRecord{r}, nil, 3, add).Fates["1.1"]; f != Missing {
		t.Errorf("an adopted agent listed only in another project's list: %v, want a miss", f)
	}
	r.HereOnly = false // a record of Arbor's: bound anywhere is still running
	if f := Reconcile(ix, "a", []SyncRecord{r}, nil, 3, add).Fates["1.1"]; f != Running {
		t.Errorf("Arbor's record bound elsewhere: %v", f)
	}
}

func TestReconcileGivesAStartKnownByItsTmuxNameToItsListing(t *testing.T) {
	early := RecordFacts{Project: "a", Node: "1.1", Live: true, Keyed: true, ListID: ""}
	s := Sighting{ListID: "L1", Conv: "c1", Proc: Proc{100, "S100"}, Interactive: true}
	ix := Build([]RecordFacts{early}, []Sighting{s}, func(int) (string, bool) { return "S100", true })
	l := SyncListing{Key: "claude:L1", ListID: "L1", TmuxKey: "tmux:fa"}
	p := Reconcile(ix, "a", []SyncRecord{{Facts: early, Key: "tmux:fa", ProcKnown: true}}, []SyncListing{l}, 3, nil)
	if m := p.Listings["claude:L1"]; m.Step != Follow || m.Node != "1.1" || m.ByRule {
		t.Errorf("the start known by its tmux name: %+v", m)
	}
	// A record with a process of its own is held to it: not taken by name.
	withProc := early
	withProc.Keyed, withProc.Claude, withProc.FirstClaudeSeen = false, Proc{555, "S555"}, true
	ix = Build([]RecordFacts{withProc}, []Sighting{s}, func(int) (string, bool) { return "S100", true })
	p = Reconcile(ix, "a", []SyncRecord{{Facts: withProc, Key: "tmux:fa", ProcKnown: true}}, []SyncListing{l}, 3, nil)
	if m := p.Listings["claude:L1"]; m.Step != Make {
		t.Errorf("a record of another process was taken by its tmux name: %+v", m)
	}
	// ... unless the listing has no process to compare.
	l.NoProc = true
	p = Reconcile(ix, "a", []SyncRecord{{Facts: withProc, Key: "tmux:fa", ProcKnown: true}}, []SyncListing{l}, 3, nil)
	if m := p.Listings["claude:L1"]; m.Step != Follow {
		t.Errorf("a listing with no process: %+v", m)
	}
}

func TestReconcileBringsBackAnEndedNodeOfNoProcess(t *testing.T) {
	ended := RecordFacts{Project: "a", Node: "1.1", Keyed: true, ListID: "L1"} // no live claim
	s := Sighting{ListID: "L1", Proc: Proc{100, "S100"}, Interactive: true}
	ix := Build([]RecordFacts{ended}, []Sighting{s}, func(int) (string, bool) { return "S100", true })
	r := SyncRecord{Facts: ended, Key: "claude:L1", Ended: true, ProcKnown: true}
	p := Reconcile(ix, "a", []SyncRecord{r}, []SyncListing{{Key: "claude:L1", ListID: "L1"}}, 3, nil)
	if m := p.Listings["claude:L1"]; m.Step != Follow || m.Node != "1.1" {
		t.Errorf("an ended mirror whose agent is back: %+v", m)
	}
	r.Ended = false // paused, say: it stays as it is, and the listing gets a node
	p = Reconcile(ix, "a", []SyncRecord{r}, []SyncListing{{Key: "claude:L1", ListID: "L1"}}, 3, nil)
	if m := p.Listings["claude:L1"]; m.Step != Make {
		t.Errorf("a node with no live claim that has not ended: %+v", m)
	}
}

func TestReconcileSettlesTwoAdoptedRecordsOfOneProcessByTheListedOne(t *testing.T) {
	a := RecordFacts{Project: "a", Node: "1.1", Live: true, ListID: "L1", Claude: Proc{300, "S300"}, FirstClaudeSeen: true}
	b := a
	b.Node, b.ListID = "1.2", "L9"
	s := Sighting{ListID: "L1", Proc: Proc{300, "S300"}, Interactive: true}
	ix := Build([]RecordFacts{a, b}, []Sighting{s}, func(int) (string, bool) { return "S300", true })
	p := Reconcile(ix, "a", []SyncRecord{{Facts: a, ProcKnown: true}, {Facts: b, ProcKnown: true}},
		[]SyncListing{{Key: "claude:L1", ListID: "L1"}}, 3, nil)
	if m := p.Listings["claude:L1"]; m.Step != Follow || m.Node != "1.1" || !p.Drop["1.2"] || p.Drop["1.1"] {
		t.Errorf("listing %+v, drop %v", m, p.Drop)
	}
	// Neither lists under the listing's id: nothing decides, both wait.
	b.ListID, a.ListID = "L8", "L9"
	ix = Build([]RecordFacts{a, b}, []Sighting{s}, func(int) (string, bool) { return "S300", true })
	p = Reconcile(ix, "a", []SyncRecord{{Facts: a, ProcKnown: true}, {Facts: b, ProcKnown: true}},
		[]SyncListing{{Key: "claude:L1", ListID: "L1"}}, 3, func(string) int { return 1 })
	if m := p.Listings["claude:L1"]; m.Step != Skip || len(p.Drop) != 0 || p.Fates["1.1"] != Wait {
		t.Errorf("listing %+v, drop %v, fates %v", m, p.Drop, p.Fates)
	}
}

// A record of an earlier build saved before its agent was listed has no
// conversation yet: its pid, pane and session bind it (row 6a).
func TestALegacyRecordWithNoConversationBindsByItsPane(t *testing.T) {
	rec := RecordFacts{Live: true, Legacy: true, Direct: true, Pane: Pane{Session: "fa", ID: "%1", First: Proc{PID: 100}}}
	s := Sighting{ListID: "L1", Conv: "c1", Proc: Proc{100, "S100"}, Pane: Pane{Server: "srv", Session: "fa", ID: "%1"}}
	if v := Binds(rec, s, nil); v.Answer != Yes || v.Row != "6a" {
		t.Errorf("no conversation on the record: %+v", v)
	}
	rec.Conv = "c0"
	if v := Binds(rec, s, nil); v.Answer != No {
		t.Errorf("another conversation: %+v", v)
	}
}

// Review: a poll that began before Arbor wrote a record's process says
// nothing about it: no miss, whatever its fate would be.
func TestReconcileLeavesARecordWrittenAfterThePollBegan(t *testing.T) {
	rec, _, ps := reconcileRig()
	ix := Build([]RecordFacts{rec}, nil, ps)
	n := 0
	r := SyncRecord{Facts: rec, Key: "claude:L1", ProcKnown: true, CanResume: true, WrittenAfterPoll: true}
	if f := Reconcile(ix, "a", []SyncRecord{r}, nil, 1, func(string) int { n++; return n }).Fates["1.1"]; f != Unchanged || n != 0 {
		t.Errorf("fate %v after %d misses, want it left alone", f, n)
	}
}

// A record a start again is bringing back (Starting: its claim is held in
// some window) holds back a listing of its new process: the start's answer
// writes the record a moment later, and a record of the listing's own would
// hold the agent's name too. The listing is the start's by the record's
// conversation, or by a name the start may give it (its own, or another of
// its plain name's: a resume that started fresh, or followed a /clear, lists
// under a conversation of its own).
func TestReconcileHoldsBackTheNewProcessOfARecordBeingStarted(t *testing.T) {
	rec, _, ps := reconcileRig()
	rec.Live, rec.Pane.Session = false, "sage" // paused
	starting := func(on bool, facts RecordFacts) []SyncRecord {
		return []SyncRecord{{Facts: facts, Key: "claude:L1", ProcKnown: true, Gone: true, Starting: on}}
	}
	step := func(records []SyncRecord, conv, name string) Step {
		t.Helper()
		s := Sighting{ListID: "L2", Conv: conv, Proc: Proc{300, "S300"}, Interactive: true,
			Pane: Pane{Server: "srv", Session: name, ID: "%9", First: Proc{300, "S300"}}}
		facts := make([]RecordFacts, len(records))
		for i, r := range records {
			facts[i] = r.Facts
		}
		ix := Build(facts, []Sighting{s}, ps)
		l := SyncListing{Key: "claude:L2", ListID: "L2", Conv: conv}
		if name != "" {
			l.TmuxKey = "tmux:" + name
		}
		return Reconcile(ix, "a", records, []SyncListing{l}, 3, nil).Listings["claude:L2"].Step
	}
	for _, c := range []struct {
		conv, name string
		want       Step
	}{
		{"c1", "sage", Skip},     // its conversation, its name
		{"c1", "other", Skip},    // its conversation
		{"c9", "sage", Skip},     // a fresh start or a /clear: its name
		{"c9", "sage-2", Skip},   // name-N
		{"c9", "sage-100", Make}, // not a name FreeName gives
		{"c9", "sagex", Make},    // another name
		{"c9", "", Make},         // no name, another conversation
	} {
		if got := step(starting(true, rec), c.conv, c.name); got != c.want {
			t.Errorf("listing %s in %q while the record is started: %v, want %v", c.conv, c.name, got, c.want)
		}
	}
	// A start again of sage-3 may go back to sage.
	back := rec
	back.Pane.Session = "sage-3"
	if got := step(starting(true, back), "c9", "sage"); got != Skip {
		t.Errorf("its plain name while sage-3 is started: %v, want skip", got)
	}
	// No start under way: the listing gets a record of its own, as before.
	if got := step(starting(false, rec), "c1", "sage"); got != Make {
		t.Errorf("no start under way: %v, want make", got)
	}
	// A record with no tmux name (a stopped adopted agent being started
	// again) holds back no listing that has none either: an empty name is
	// no name.
	unnamed := rec
	unnamed.Pane.Session = ""
	if got := step(starting(true, unnamed), "c9", ""); got != Make {
		t.Errorf("a listing with no name while a record with no name is started: %v, want make", got)
	}
	// A record with no conversation (claimed by its record) matches no
	// listing by an empty conversation.
	noConv := rec
	noConv.Conv = ""
	if got := step(starting(true, noConv), "", "other"); got != Make {
		t.Errorf("a listing with no conversation, another name: %v, want make", got)
	}
}
