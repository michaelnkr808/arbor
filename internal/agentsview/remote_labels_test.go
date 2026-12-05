package agentsview

import (
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/machines"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

// Another machine's agents in the label pool (agents_labels.go): who gets a
// label, how long it is kept, and that a remote label never reaches a local
// show.

var remoteAt = time.Date(2026, 11, 19, 9, 0, 0, 0, time.UTC)

// studioStatus is a connected machine called studio with these rows.
func studioStatus(rows ...machines.Row) machines.Status {
	return machines.Status{Machine: machines.Machine{Name: "studio", Dest: "studio.local"}, Phase: machines.Connected,
		Snap: &machines.Snapshot{Version: machines.Version, Host: "studio", Time: remoteAt, Rows: rows}, LastSeen: remoteAt, At: remoteAt}
}

// studioAgents is a project heading, two agents with panes, a lead's worker,
// one of the owner's terminals there, a finished agent and an agent with no
// pane.
func studioAgents() []machines.Row {
	return []machines.Row{
		{ID: "head:p1", Project: "web", Heading: true, Header: true, Name: "web"},
		{ID: "claude:z", Project: "web", Runtime: "claude", Pane: "%402", Name: "zed", State: "idle"},
		{ID: "claude:a", Project: "web", Runtime: "claude", Pane: "%7", Name: "alpha", State: "needs you", Warn: true},
		{ID: "worker:a/w1", Project: "web", CrewWorker: true, Pane: "%7", Indent: "  ↳ ", Name: "fix", State: "running"},
		{ID: "term:1", Project: "web", Runtime: "claude", Name: "in-a-terminal", State: "working", Dim: true},
		{ID: "rec:1", Project: "Recent", Runtime: "claude", Name: "done-one", State: "finished"},
		{ID: "claude:nopane", Project: "web", Runtime: "claude", Name: "nopane", State: "idle"},
	}
}

func withRemote(s *State, sts ...machines.Status) { s.machines.remote = sts }

func TestRemoteAgentsShareTheLabelPool(t *testing.T) {
	r, _ := labelRig(t)
	r.s.syncLabels() // this computer's agents first
	withRemote(r.s, studioStatus(studioAgents()...))
	r.s.syncLabels()
	l1, l2 := r.s.LabelOf("claude:s1"), r.s.LabelOf("claude:s2")
	zed, alpha := r.s.LabelOf("remote:studio:claude:z"), r.s.LabelOf("remote:studio:claude:a")
	all := []string{l1, l2, zed, alpha}
	seen := map[string]bool{}
	for _, l := range all {
		if l == "" || seen[l] {
			t.Fatalf("labels %q: one is missing or held twice", all)
		}
		seen[l] = true
	}
	for _, key := range []string{"remote:studio:head:p1", "remote:studio:worker:a/w1", "remote:studio:term:1", "remote:studio:rec:1", "remote:studio:claude:nopane", "head:machine:studio"} {
		if got := r.s.LabelOf(key); got != "" {
			t.Errorf("%s has the label %q; only an agent Enter can open gets one", key, got)
		}
	}
	if got := r.s.keyOfLabel(zed); got != "remote:studio:claude:z" {
		t.Errorf("the key of %q is %q", zed, got)
	}
}

// An agent the far side's Arbor did not start changes its id with /clear; the
// identity it sends keeps the label. An older far side sends none, and the
// label then follows the id.
func TestARemoteLabelFollowsTheIdentityNotTheID(t *testing.T) {
	r, _ := labelRig(t)
	grace := labelGrace
	defer func() { labelGrace = grace }()
	labelGrace = time.Hour
	row := machines.Row{ID: "claude:before", Ident: "outside:4242:Tue", Project: "web", Runtime: "claude", Pane: "%402", Name: "zed", State: "idle"}
	withRemote(r.s, studioStatus(row))
	r.s.syncLabels()
	before := r.s.LabelOf("remote:studio:claude:before")
	row.ID = "claude:after" // /clear there
	withRemote(r.s, studioStatus(row))
	r.s.syncLabels()
	if got := r.s.LabelOf("remote:studio:claude:after"); got == "" || got != before {
		t.Errorf("after /clear the agent has %q, want its label %q kept", got, before)
	}
	// No identity (an older Arbor there): the new id is a new agent.
	old := machines.Row{ID: "claude:x1", Project: "web", Runtime: "claude", Pane: "%403", Name: "old", State: "idle"}
	withRemote(r.s, studioStatus(old))
	r.s.syncLabels()
	x1 := r.s.LabelOf("remote:studio:claude:x1")
	old.ID = "claude:x2"
	withRemote(r.s, studioStatus(old))
	r.s.syncLabels()
	if x2 := r.s.LabelOf("remote:studio:claude:x2"); x1 == "" || x2 == "" || x2 == x1 {
		t.Errorf("without an identity: %q then %q (the old label is kept for the grace)", x1, x2)
	}
}

// A machine that is not connected keeps its agents' labels, however long and
// whatever its old snapshot holds; once it reports again, a missing agent's
// label is freed after the grace; a machine that is removed frees its labels
// at once.
func TestARemoteLabelIsKeptWhileStaleAndFreedWhenGone(t *testing.T) {
	r, _ := labelRig(t)
	grace := labelGrace
	defer func() { labelGrace = grace }()
	labelGrace = 0
	withRemote(r.s, studioStatus(studioAgents()...))
	r.s.syncLabels()
	zed := r.s.LabelOf("remote:studio:claude:z")

	for _, phase := range []machines.Phase{machines.Stale, machines.Unreachable, machines.Connecting} {
		st := studioStatus() // its snapshot even lost every row
		st.Phase = phase
		if phase == machines.Connecting {
			st.Snap = nil
		}
		withRemote(r.s, st)
		for i := 0; i < 3; i++ {
			r.s.syncLabels()
			time.Sleep(time.Millisecond)
		}
		if got := r.s.labels.byKey[remoteIdent(Row{Remote: &RemoteRef{Machine: "studio", ID: "claude:z"}})]; got != zed {
			t.Fatalf("%v: zed's label is %q, want %q kept", phase, got, zed)
		}
	}
	// Back, and zed is in the fresh snapshot: the same label, on its row.
	withRemote(r.s, studioStatus(studioAgents()...))
	r.s.syncLabels()
	if got := r.s.LabelOf("remote:studio:claude:z"); got != zed {
		t.Fatalf("after the reconnect zed has %q, want %q", got, zed)
	}
	// Fresh snapshots without zed: freed after the grace.
	withRemote(r.s, studioStatus(studioAgents()[2:]...))
	r.s.syncLabels()
	if r.s.keyOfLabel(zed) == "" {
		t.Fatal("zed's label went at the first snapshot without it")
	}
	time.Sleep(2 * time.Millisecond)
	r.s.syncLabels()
	if r.s.keyOfLabel(zed) != "" {
		t.Fatalf("zed's label %q is still held by %q", zed, r.s.keyOfLabel(zed))
	}
	// The machine is removed: alpha's label goes at once, with no grace.
	labelGrace = time.Hour
	alpha := r.s.LabelOf("remote:studio:claude:a")
	withRemote(r.s)
	r.s.syncLabels()
	if alpha == "" || r.s.keyOfLabel(alpha) != "" {
		t.Errorf("a removed machine's agent keeps %q", alpha)
	}
}

// showLabelled, the local show, refuses a remote row: whatever reaches it, no
// local pane is toggled for another machine's agent.
func TestTheLocalShowRefusesARemoteRow(t *testing.T) {
	r, fs := labelRig(t)
	row := Row{Key: "remote:studio:claude:a", Remote: &RemoteRef{Machine: "studio", ID: "claude:a", Pane: "%7"}}
	if cmd := r.s.showLabelled(row); cmd != nil || len(fs.toggles) != 0 || fs.focuses != 0 {
		t.Fatalf("the local show acted for a remote row: toggles %+v, focuses %d", fs.toggles, fs.focuses)
	}
	if !strings.Contains(r.h.notice, "studio itself") {
		t.Errorf("notice %q", r.h.notice)
	}
}

// Studio's alpha has the pane id of this computer's s1 (%7). Its label never
// toggles a local pane: it goes to openRemote, which this sidebar can't do
// (no viewers), and says so.
func TestARemoteLabelNeverTogglesALocalPane(t *testing.T) {
	r, fs := labelRig(t)
	withRemote(r.s, studioStatus(studioAgents()...))
	r.s.syncLabels()
	alpha := r.s.LabelOf("remote:studio:claude:a")
	if alpha == "" {
		t.Fatal("alpha has no label")
	}
	fs.origins = map[string]string{"%7": "ag"} // s1, in %7, is shown beside Arbor
	_, used := r.key(alpha)
	if !used || len(fs.toggles) != 0 || fs.focuses != 0 {
		t.Fatalf("alpha's label: used %v, toggles %+v, focuses %d (notice %q)", used, fs.toggles, fs.focuses, r.h.notice)
	}
	if !strings.Contains(r.h.notice, "another machine") {
		t.Errorf("notice %q, want the viewer refusal", r.h.notice)
	}
}

// The report sends an identity for an agent whose row key is not stable (one
// Arbor did not start: its process), and none for the others.
func TestTheReportRowsCarryTheIdentityOfAnOutsideAgent(t *testing.T) {
	r, _ := labelRig(t)
	r.s.agents.Outside = map[string]OutsideSession{"s1": {PID: 4242, ProcStart: procA, SessionID: "s1"}}
	h := &Headless{st: r.s}
	got := map[string]string{}
	for _, row := range h.Rows() {
		got[row.Key] = row.Ident
	}
	if got["claude:s1"] != "outside:4242:"+procA {
		t.Errorf("s1's identity is %q", got["claude:s1"])
	}
	if id, ok := got["claude:s2"]; !ok || id != "" {
		t.Errorf("s2 (its key is stable) sends %q (listed %v)", id, ok)
	}
}

// An agent of another machine on a two-letter label moves up too, in list
// order after this computer's, and its label still opens it through openRemote
// only.
func TestARemoteAgentMovesUpAndStillOpensThroughOpenRemote(t *testing.T) {
	r, fs := labelRig(t)
	grace := labelGrace
	defer func() { labelGrace = grace }()
	specs := fleetOf("a", 14)
	setFleet(r, specs...)
	withRemote(r.s, studioStatus(studioAgents()...))
	r.s.syncLabels()
	zed, alpha := r.s.LabelOf("remote:studio:claude:z"), r.s.LabelOf("remote:studio:claude:a")
	if len(zed) != 2 || len(alpha) != 2 {
		t.Fatalf("remote labels %q %q, want two letters", zed, alpha)
	}
	labelGrace = 0
	setFleet(r, specs[1:]...) // one single is freed
	r.s.syncLabels()          // seen missing
	time.Sleep(2 * time.Millisecond)
	r.s.syncLabels()
	nz, na := r.s.LabelOf("remote:studio:claude:z"), r.s.LabelOf("remote:studio:claude:a")
	if len(nz) != 1 || len(na) != 2 {
		t.Fatalf("after one single is free: zed %q alpha %q (the first remote row moves)", nz, na)
	}
	fs.origins = map[string]string{"%7": "ag"}
	_, used := r.key(nz)
	if !used || len(fs.toggles) != 0 || fs.focuses != 0 || !strings.Contains(r.h.notice, "another machine") {
		t.Errorf("zed's label: used %v toggles %+v focuses %d notice %q", used, fs.toggles, fs.focuses, r.h.notice)
	}
}

func TestAShownRemoteAgentsBorderFollowsItsLabel(t *testing.T) {
	r, fs := labelRig(t)
	grace := labelGrace
	defer func() { labelGrace = grace }()
	specs := fleetOf("a", 14)
	setFleet(r, specs...)
	withRemote(r.s, studioStatus(studioAgents()...))
	r.s.syncLabels()
	zedRow := Row{Key: "remote:studio:claude:z", Remote: &RemoteRef{Machine: "studio", ID: "claude:z"}}
	r.s.viewers.open = []openViewer{{Viewer: tmuxdesk.Viewer{Pane: "%900"}, Machine: "studio", ID: "claude:z", Who: remoteIdent(zedRow)}}
	fs.origins = map[string]string{"%900": "viewer"}
	labelGrace = 0
	setFleet(r, specs[1:]...)
	r.s.syncLabels() // seen missing
	time.Sleep(2 * time.Millisecond)
	r.s.syncLabels()
	want := r.s.LabelOf("remote:studio:claude:z")
	if len(want) != 1 || len(fs.labels) == 0 || !strings.HasPrefix(fs.labels[len(fs.labels)-1], " "+want+" · zed · studio") {
		t.Errorf("zed's label is %q; border writes %q", want, fs.labels)
	}
}
