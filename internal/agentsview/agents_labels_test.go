package agentsview

import (
	"fmt"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// labelRig is the live rig with a second tmux agent (s2 in pane %8, session
// "bg") beside s1 (pane %7, session "ag"), both in the open project.
func labelRig(t *testing.T) (*answerRig, *fakeSidebar) {
	t.Helper()
	r, fs := liveRig(t)
	a := &r.s.agents
	s1 := a.Sessions[0]
	s2 := claudecode.Session{ID: "s2", Name: "s2", Kind: claudecode.KindInteractive, PID: 4343, State: claudecode.StateWorking, Started: time.Now()}
	place(r.s, map[string]workspace.Project{"s1": r.s.host.Project(), "s2": r.s.host.Project()}, s1, s2)
	a.TmuxNames["s2"], a.TmuxPanes["s2"] = "bg", "%8"
	return r, fs
}

func TestEveryTmuxAgentGetsItsOwnLetter(t *testing.T) {
	r, _ := labelRig(t)
	r.s.syncLabels()
	l1, l2 := r.s.LabelOf("claude:s1"), r.s.LabelOf("claude:s2")
	if l1 == "" || l2 == "" || l1 == l2 {
		t.Fatalf("letters = %q and %q", l1, l2)
	}
	if !ui.IsLabelKey(l1) || !ui.IsLabelKey(l2) {
		t.Errorf("%q and %q are not from the letter pool", l1, l2)
	}
}

func TestAnAgentKeepsItsLetterThroughRefreshAndSort(t *testing.T) {
	r, _ := labelRig(t)
	r.s.syncLabels()
	l1, l2 := r.s.LabelOf("claude:s1"), r.s.LabelOf("claude:s2")

	// The states swap, so the sort order of the two rows flips.
	a := &r.s.agents
	a.Sessions[0].State, a.Sessions[1].State = claudecode.StateIdle, claudecode.StateNeedsYou
	r.s.syncLabels()
	// And a third agent turns up first in the list.
	s3 := claudecode.Session{ID: "s3", Name: "a-first", Kind: claudecode.KindInteractive, PID: 4444, State: claudecode.StateNeedsYou, Started: time.Now()}
	place(r.s, map[string]workspace.Project{"s1": r.s.host.Project(), "s2": r.s.host.Project(), "s3": r.s.host.Project()}, s3, a.Sessions[0], a.Sessions[1])
	a.TmuxNames["s3"], a.TmuxPanes["s3"] = "cc", "%9"
	for i := 0; i < 3; i++ {
		r.s.syncLabels()
	}
	if got := r.s.LabelOf("claude:s1"); got != l1 {
		t.Errorf("s1 letter changed from %q to %q", l1, got)
	}
	if got := r.s.LabelOf("claude:s2"); got != l2 {
		t.Errorf("s2 letter changed from %q to %q", l2, got)
	}
	if l3 := r.s.LabelOf("claude:s3"); l3 == "" || l3 == l1 || l3 == l2 {
		t.Errorf("new agent letter = %q (others %q %q)", l3, l1, l2)
	}
}

func TestALetterIsKeptThroughABlipAndFreedAfterTheGrace(t *testing.T) {
	r, _ := labelRig(t)
	r.s.syncLabels()
	l2 := r.s.LabelOf("claude:s2")
	grace := labelGrace
	defer func() { labelGrace = grace }()
	a := &r.s.agents

	// s2 drops out of one poll: its letter is still its own.
	labelGrace = time.Hour
	place(r.s, map[string]workspace.Project{"s1": r.s.host.Project()}, a.Sessions[0])
	r.s.syncLabels()
	if got := r.s.LabelOf("claude:s2"); got != l2 {
		t.Fatalf("a blip freed the letter: %q", got)
	}
	// It stays gone past the grace: the letter is freed and the next new
	// agent takes it.
	labelGrace = 0
	time.Sleep(2 * time.Millisecond)
	r.s.syncLabels()
	if got := r.s.LabelOf("claude:s2"); got != "" {
		t.Fatalf("a gone agent keeps %q", got)
	}
	s4 := claudecode.Session{ID: "s4", Name: "s4", Kind: claudecode.KindInteractive, PID: 4545, State: claudecode.StateWorking, Started: time.Now()}
	place(r.s, map[string]workspace.Project{"s1": r.s.host.Project(), "s4": r.s.host.Project()}, a.Sessions[0], s4)
	a.TmuxNames["s4"], a.TmuxPanes["s4"] = "dd", "%10"
	r.s.syncLabels()
	if got := r.s.LabelOf("claude:s4"); got != l2 {
		t.Errorf("new agent letter = %q, want the freed %q", got, l2)
	}
}

func TestAFoldedProjectKeepsItsAgentsLetters(t *testing.T) {
	r, _ := labelRig(t)
	r.s.syncLabels()
	l1 := r.s.LabelOf("claude:s1")
	r.s.agents.Folded = map[string]bool{r.s.host.Project().ID: true}
	for i := 0; i < 2; i++ {
		r.s.syncLabels()
	}
	if got := r.s.LabelOf("claude:s1"); got != l1 {
		t.Errorf("folding changed the letter %q to %q", l1, got)
	}
}

func TestTheLetterKeyShowsThatAgentAndLabelsItsBorder(t *testing.T) {
	r, fs := labelRig(t)
	fs.outcome = tmuxdesk.Shown
	r.s.syncLabels()
	l2 := r.s.LabelOf("claude:s2")

	cmd, used := r.key(l2)
	if !used || cmd != nil {
		t.Fatalf("letter %s: used %v", l2, used)
	}
	if len(fs.toggles) != 1 || fs.toggles[0].PaneID != "%8" || fs.toggles[0].Session != "bg" {
		t.Fatalf("toggles = %+v; notice %q", fs.toggles, r.h.notice)
	}
	if len(fs.labels) != 1 || !strings.HasPrefix(strings.TrimSpace(fs.labels[0]), l2) {
		t.Errorf("border labels = %q, want one starting with %q", fs.labels, l2)
	}
	if fs.focuses != 1 {
		t.Errorf("focus moves = %d, want 1 (typing goes to the agent)", fs.focuses)
	}

	// The other letter swaps to the other agent.
	l1 := r.s.LabelOf("claude:s1")
	fs.outcome = tmuxdesk.Switched
	r.key(l1)
	if len(fs.toggles) != 2 || fs.toggles[1].PaneID != "%7" {
		t.Errorf("second swap toggles = %+v", fs.toggles)
	}
}

func TestTheLetterOfTheShownAgentOnlyMovesIntoIt(t *testing.T) {
	r, fs := labelRig(t)
	fs.origins = map[string]string{"%8": "bg"} // s2 is the one beside Arbor
	r.s.syncLabels()
	if _, used := r.key(r.s.LabelOf("claude:s2")); !used {
		t.Fatal("letter not used")
	}
	if len(fs.toggles) != 0 {
		t.Errorf("pressing the shown agent's letter put it back: %+v", fs.toggles)
	}
	if fs.focuses != 1 {
		t.Errorf("focus moves = %d, want 1", fs.focuses)
	}
}

func TestALetterNobodyHoldsIsNotTaken(t *testing.T) {
	r, fs := labelRig(t)
	if cmd, used := r.key("Z"); used || cmd != nil || len(fs.toggles) != 0 {
		t.Errorf("unheld letter: used %v toggles %d", used, len(fs.toggles))
	}
}

// manyAgents puts n tmux agents in the open project (s1 is the first), named
// a01, a02 ... so the list order is their order, and syncs the labels after
// each one turns up, so they are handed out in that order.
func manyAgents(t *testing.T, r *answerRig, n int) []claudecode.Session {
	t.Helper()
	a := &r.s.agents
	sessions := []claudecode.Session{a.Sessions[0]}
	groups := map[string]workspace.Project{"s1": r.s.host.Project()}
	r.s.syncLabels()
	for i := 2; i <= n; i++ {
		id := fmt.Sprintf("s%d", i)
		s := claudecode.Session{ID: id, Name: fmt.Sprintf("a%02d", i), Kind: claudecode.KindInteractive, PID: 5000 + i, State: claudecode.StateWorking, Started: time.Now()}
		sessions = append(sessions, s)
		groups[id] = r.s.host.Project()
		place(r.s, groups, sessions...)
		a.TmuxNames[id], a.TmuxPanes[id] = "t"+id, fmt.Sprintf("%%%d", 100+i)
		r.s.syncLabels()
	}
	return sessions
}

// The labels are handed out in ui.LabelOrder: fourteen single letters (never
// O or I alone), then O and a second letter, then I and a second letter; past
// 46 an agent has none.
func TestLabelsGoSingleFirstThenTwoLetters(t *testing.T) {
	r, _ := labelRig(t)
	delete(r.s.agents.TmuxNames, "s2") // labelRig's s2 is replaced by manyAgents's own
	sessions := manyAgents(t, r, 48)
	var got []string
	for _, s := range sessions {
		got = append(got, r.s.LabelOf("claude:"+s.ID))
	}
	want := append([]string{}, ui.LabelOrder()...)
	want = append(want, "", "")
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Fatalf("labels in hand-out order:\n%q\nwant\n%q", got, want)
	}
	for _, l := range got[:14] {
		if l == "O" || l == "I" || len(l) != 1 {
			t.Errorf("single label %q", l)
		}
	}
	if got[14] != "OF" || got[29] != "OO" || got[30] != "IF" || got[45] != "IO" {
		t.Errorf("two-letter labels: %q", got[14:46])
	}
}

// A freed single letter goes to the first agent on a two-letter label (it
// moves up), the next new agent takes the two-letter label that frees, and
// nobody else is re-lettered.
func TestAFreedSingleLetterGoesToTheNextNewAgent(t *testing.T) {
	r, _ := labelRig(t)
	delete(r.s.agents.TmuxNames, "s2")
	sessions := manyAgents(t, r, 16)
	before := map[string]string{}
	for _, s := range sessions {
		before[s.ID] = r.s.LabelOf("claude:" + s.ID)
	}
	grace := labelGrace
	defer func() { labelGrace = grace }()
	labelGrace = 0
	gone := sessions[3] // a single letter
	keep := append(append([]claudecode.Session{}, sessions[:3]...), sessions[4:]...)
	groups := map[string]workspace.Project{}
	for _, s := range keep {
		groups[s.ID] = r.s.host.Project()
	}
	place(r.s, groups, keep...)
	r.s.syncLabels()
	time.Sleep(2 * time.Millisecond)
	r.s.syncLabels()
	if got := r.s.LabelOf("claude:" + gone.ID); got != "" {
		t.Fatalf("a gone agent keeps %q", got)
	}
	fresh := claudecode.Session{ID: "new", Name: "zz-new", Kind: claudecode.KindInteractive, PID: 7777, State: claudecode.StateWorking, Started: time.Now()}
	keep = append(keep, fresh)
	groups["new"] = r.s.host.Project()
	place(r.s, groups, keep...)
	r.s.agents.TmuxNames["new"], r.s.agents.TmuxPanes["new"] = "tnew", "%999"
	r.s.syncLabels()
	if got := r.s.LabelOf("claude:s15"); got != before[gone.ID] {
		t.Errorf("s15 (on %q) got %q, want the freed single %q", before["s15"], got, before[gone.ID])
	}
	if got := r.s.LabelOf("claude:new"); got != before["s15"] {
		t.Errorf("the new agent got %q, want the two-letter label %q that s15 left", got, before["s15"])
	}
	for _, s := range keep[:len(keep)-1] {
		if s.ID == "s15" {
			continue
		}
		if got := r.s.LabelOf("claude:" + s.ID); got != before[s.ID] {
			t.Errorf("%s was re-lettered from %q to %q", s.ID, before[s.ID], got)
		}
	}
}

// O waits for the second letter when some label starts with O; the second
// letter shows that agent (the same swap as a single letter).
func TestOWaitsAndTheSecondLetterShowsTheAgent(t *testing.T) {
	r, fs := labelRig(t)
	delete(r.s.agents.TmuxNames, "s2")
	manyAgents(t, r, 16)
	fs.outcome = tmuxdesk.Shown
	if r.s.LabelOf("claude:s15") != "OF" || r.s.LabelOf("claude:s16") != "OJ" {
		t.Fatalf("s15 and s16 have %q and %q", r.s.LabelOf("claude:s15"), r.s.LabelOf("claude:s16"))
	}
	cmd, used := r.key("O")
	if !used || cmd != nil || len(fs.toggles) != 0 {
		t.Fatalf("O: used %v, toggles %+v", used, fs.toggles)
	}
	if r.s.LabelWaiting() != "O" || !strings.Contains(r.h.notice, "second letter") {
		t.Fatalf("O does not wait: waiting %q, notice %q", r.s.LabelWaiting(), r.h.notice)
	}
	if got := r.s.LabelTarget("J"); got != "OJ" {
		t.Errorf("LabelTarget(J) while waiting = %q", got)
	}
	if _, used := r.key("J"); !used {
		t.Fatal("the second letter was not used")
	}
	if len(fs.toggles) != 1 || fs.toggles[0].PaneID != "%116" {
		t.Fatalf("OJ showed %+v (notice %q)", fs.toggles, r.h.notice)
	}
	if len(fs.labels) != 1 || !strings.HasPrefix(strings.TrimSpace(fs.labels[0]), "OJ ") {
		t.Errorf("border label %q, want it to start with OJ", fs.labels)
	}
	if r.s.LabelWaiting() != "" {
		t.Errorf("still waiting after the second letter: %q", r.s.LabelWaiting())
	}
	// Once more while it is shown: only moves into it.
	fs.origins = map[string]string{"%116": "ts16"}
	focuses := fs.focuses
	r.key("O")
	r.key("J")
	if len(fs.toggles) != 1 || fs.focuses != focuses+1 {
		t.Errorf("OJ on the shown agent: toggles %d, focus moves %d (was %d)", len(fs.toggles), fs.focuses, focuses)
	}
	// A second letter no label has: nothing is shown, and the notice says so.
	r.key("O")
	if _, used := r.key("Z"); !used || len(fs.toggles) != 1 || !strings.Contains(r.h.notice, "OZ") {
		t.Errorf("OZ: used %v, toggles %d, notice %q", used, len(fs.toggles), r.h.notice)
	}
}

// With no two-letter label, O and I are not labels and nothing waits.
func TestOAndIDoNothingWithoutTwoLetterLabels(t *testing.T) {
	r, fs := labelRig(t)
	r.s.syncLabels()
	for _, k := range []string{"O", "I"} {
		if _, used := r.key(k); used || r.s.LabelWaiting() != "" || len(fs.toggles) != 0 {
			t.Errorf("%s: used %v, waiting %q, toggles %d", k, used, r.s.LabelWaiting(), len(fs.toggles))
		}
	}
	for _, label := range r.s.labels.byKey {
		if label == "O" || label == "I" {
			t.Errorf("%q was handed out alone", label)
		}
	}
	// I with only O labels held: nothing waits either.
	delete(r.s.agents.TmuxNames, "s2")
	manyAgents(t, r, 15)
	if _, used := r.key("I"); used || r.s.LabelWaiting() != "" {
		t.Errorf("I with no I label: used %v, waiting %q", used, r.s.LabelWaiting())
	}
}

// ---- restarts and moving up ----

type fleetSpec struct{ id, tmux string }

var fleetPID = 6000

// setFleet makes these the only agents of the open project, each in its own
// tmux pane.
func setFleet(r *answerRig, specs ...fleetSpec) {
	a := &r.s.agents
	proj := r.s.host.Project()
	var ses []claudecode.Session
	groups := map[string]workspace.Project{}
	for _, sp := range specs {
		fleetPID++
		ses = append(ses, claudecode.Session{ID: sp.id, Name: sp.id, Kind: claudecode.KindInteractive, PID: fleetPID, State: claudecode.StateWorking, Started: time.Now()})
		groups[sp.id] = proj
	}
	place(r.s, groups, ses...)
	a.TmuxNames, a.TmuxPanes = map[string]string{}, map[string]string{}
	for i, sp := range specs {
		a.TmuxNames[sp.id], a.TmuxPanes[sp.id] = sp.tmux, fmt.Sprintf("%%%d", 300+i)
	}
}

func fleetOf(prefix string, n int) []fleetSpec {
	var out []fleetSpec
	for i := 0; i < n; i++ {
		out = append(out, fleetSpec{fmt.Sprintf("%s%02d", prefix, i), fmt.Sprintf("t%02d", i)})
	}
	return out
}

func tmuxLabels(s *State, specs []fleetSpec) map[string]string {
	out := map[string]string{}
	for _, sp := range specs {
		out[sp.tmux] = s.LabelOf("claude:" + sp.id)
	}
	return out
}

func TestARestartWaveKeepsEveryLabel(t *testing.T) {
	r, _ := labelRig(t)
	old := fleetOf("a", 22)
	setFleet(r, old...)
	r.s.syncLabels()
	before := tmuxLabels(r.s, old)
	// 16 restart at once: new identities in the same tmux sessions, while the
	// old ones are still inside their grace.
	var now []fleetSpec
	for i, sp := range old {
		if i < 16 {
			sp = fleetSpec{"b" + sp.id, sp.tmux}
		}
		now = append(now, sp)
	}
	setFleet(r, now...)
	for i := 0; i < 3; i++ {
		r.s.syncLabels()
	}
	after := tmuxLabels(r.s, now)
	seen := map[string]bool{}
	for tm, l := range before {
		if l == "" || after[tm] != l {
			t.Errorf("%s had %q, has %q after the restart", tm, l, after[tm])
		}
		if seen[after[tm]] {
			t.Errorf("label %q held twice", after[tm])
		}
		seen[after[tm]] = true
	}
}

func TestAnAmbiguousRestartIsAnOrdinaryHandOut(t *testing.T) {
	r, _ := labelRig(t)
	setFleet(r, fleetSpec{"a", "same"}, fleetSpec{"z", "other"})
	r.s.syncLabels()
	oldLabel := r.s.LabelOf("claude:a")
	// Two new agents in the session of the one that went: nobody is told apart.
	setFleet(r, fleetSpec{"n1", "same"}, fleetSpec{"n2", "same"}, fleetSpec{"z", "other"})
	r.s.syncLabels()
	l1, l2 := r.s.LabelOf("claude:n1"), r.s.LabelOf("claude:n2")
	if l1 == "" || l2 == "" || l1 == l2 || l1 == oldLabel || l2 == oldLabel {
		t.Errorf("ambiguous restart: %q and %q (the missing agent still holds %q)", l1, l2, oldLabel)
	}
}

// fillSingles puts 14 agents on the single letters and one more on a
// two-letter label; it returns the specs.
func fillSingles(t *testing.T, r *answerRig) []fleetSpec {
	t.Helper()
	specs := fleetOf("a", 15)
	setFleet(r, specs...)
	r.s.syncLabels()
	if got := r.s.LabelOf("claude:a14"); len(got) != 2 {
		t.Fatalf("the fifteenth agent has %q, want a two-letter label", got)
	}
	return specs
}

func TestATwoLetterAgentMovesUpWhenASingleIsFree(t *testing.T) {
	r, _ := labelRig(t)
	grace := labelGrace
	defer func() { labelGrace = grace }()
	specs := fillSingles(t, r)
	freed := r.s.LabelOf("claude:a03")

	labelGrace = time.Hour // a03 is gone, but its label is not free yet
	setFleet(r, append(append([]fleetSpec{}, specs[:3]...), specs[4:]...)...)
	r.s.syncLabels()
	if got := r.s.LabelOf("claude:a14"); len(got) != 2 {
		t.Fatalf("moved to %q while the old holder is inside its grace", got)
	}
	labelGrace = 0
	time.Sleep(2 * time.Millisecond)
	r.s.syncLabels()
	if got := r.s.LabelOf("claude:a14"); got != freed {
		t.Errorf("after the grace a14 has %q, want %q", got, freed)
	}
}

func TestNoMoveWhileAPrefixWaitIsOn(t *testing.T) {
	r, _ := labelRig(t)
	grace := labelGrace
	defer func() { labelGrace = grace }()
	specs := fillSingles(t, r)
	two := r.s.LabelOf("claude:a14")
	labelGrace = 0
	setFleet(r, specs[1:]...)
	r.s.labels.prefix = two[:1]
	time.Sleep(2 * time.Millisecond)
	r.s.syncLabels()
	if got := r.s.LabelOf("claude:a14"); got != two {
		t.Fatalf("label changed from %q to %q during a prefix wait", two, got)
	}
	r.s.labels.prefix = ""
	r.s.syncLabels()
	if got := r.s.LabelOf("claude:a14"); len(got) != 1 {
		t.Errorf("after the wait the label is %q, want a single letter", got)
	}
}

func TestTheShownAgentsBorderFollowsItsLabel(t *testing.T) {
	r, fs := labelRig(t)
	grace := labelGrace
	defer func() { labelGrace = grace }()
	specs := fillSingles(t, r)
	fs.origins = map[string]string{"%314": "t14"} // a14 is the one beside Arbor
	labelGrace = 0
	setFleet(r, specs[1:]...)
	// The panes moved with the list: a14 is still the last, now at index 13.
	fs.origins = map[string]string{"%313": "t14"}
	r.s.syncLabels() // a00 is seen missing
	time.Sleep(2 * time.Millisecond)
	r.s.syncLabels()
	want := r.s.LabelOf("claude:a14")
	if len(want) != 1 || len(fs.labels) == 0 || !strings.HasPrefix(fs.labels[len(fs.labels)-1], " "+want+" ") {
		t.Errorf("label now %q; border writes %q", want, fs.labels)
	}
}

// Regression: :restart gave every agent a new letter. The new process
// lists under a new row key while the old one is still listed for a poll, so
// the letter went to a "new" agent. The letter is kept by the agent's record.
func TestAnAgentKeepsItsLetterWhenARestartListsItUnderANewKey(t *testing.T) {
	r, _ := labelRig(t)
	a := &r.s.agents
	// The record Arbor wrote of s1's process (tracking binds the listing).
	rec, err := r.h.tree.AddAgentNode(tree.RootID, "s1", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	s1 := a.Sessions[0]
	a.PanePIDs = map[string]int{"s1": s1.PID}
	a.restore.starts = map[string]string{"s1": "S-s1"}
	a.restore.server, a.restore.serverOK = "srv", true
	tracking.WriteProcess(rec, tracking.Written{Pane: tracking.Pane{Server: "srv", Session: a.TmuxNames["s1"], ID: a.TmuxPanes["s1"], First: tracking.Proc{PID: s1.PID, Start: "S-s1"}}, At: time.Now()})
	r.s.syncLabels()
	l1 := r.s.LabelOf("claude:s1")
	// :restart: the new process (s1b, the same record) is listed beside the
	// old one for a poll, then the old one goes.
	s1b := claudecode.Session{ID: "s1b", Name: "s1", Kind: claudecode.KindInteractive, PID: 5151, State: claudecode.StateIdle, Started: time.Now()}
	tracking.WriteProcess(rec, tracking.Written{Pane: tracking.Pane{Server: "srv", Session: a.TmuxNames["s1"], ID: "%11", First: tracking.Proc{PID: 5151, Start: "S5151"}}, At: time.Now()})
	place(r.s, map[string]workspace.Project{"s1": r.s.host.Project(), "s2": r.s.host.Project(), "s1b": r.s.host.Project()}, a.Sessions[0], a.Sessions[1], s1b)
	a.TmuxNames["s1b"], a.TmuxPanes["s1b"], a.PanePIDs["s1b"], a.restore.starts["s1b"] = a.TmuxNames["s1"], "%11", 5151, "S5151"
	r.s.syncLabels()
	place(r.s, map[string]workspace.Project{"s2": r.s.host.Project(), "s1b": r.s.host.Project()}, a.Sessions[1], s1b)
	r.s.syncLabels()
	if got := r.s.LabelOf("claude:s1b"); got != l1 || l1 == "" {
		t.Errorf("after :restart the agent's letter is %q, it was %q", got, l1)
	}
}

// letteredRecord is the label rig with a record of s1's process (the rule
// binds the listing), lettered by a sync; it returns the record and its
// letter identity and letter.
func letteredRecord(t *testing.T, r *answerRig) (*tree.Node, string, string) {
	t.Helper()
	a := &r.s.agents
	rec, err := r.h.tree.AddAgentNode(tree.RootID, "s1", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	s1 := a.Sessions[0]
	a.PanePIDs = map[string]int{"s1": s1.PID}
	a.restore.starts = map[string]string{"s1": "S-s1"}
	a.restore.server, a.restore.serverOK = "srv", true
	tracking.WriteProcess(rec, tracking.Written{Pane: tracking.Pane{Server: "srv", Session: a.TmuxNames["s1"], ID: a.TmuxPanes["s1"], First: tracking.Proc{PID: s1.PID, Start: "S-s1"}}, At: time.Now()})
	r.s.syncLabels()
	id := recordIdent(r.s.host.Project().ID, rec.ID)
	if r.s.labels.ident["claude:s1"] != id || r.s.labels.byKey[id] == "" {
		t.Fatalf("the bound listing is lettered by %q (%q), want its record %q", r.s.labels.ident["claude:s1"], r.s.labels.byKey[id], id)
	}
	return rec, id, r.s.labels.byKey[id]
}

// listIn lists a new process of session in pane, beside s2, in place of s1.
func listIn(r *answerRig, id, session, pane string, pid int, start string) {
	a := &r.s.agents
	s := claudecode.Session{ID: id, Name: id, Kind: claudecode.KindInteractive, PID: pid, State: claudecode.StateIdle, Started: time.Now()}
	place(r.s, map[string]workspace.Project{id: r.s.host.Project(), "s2": r.s.host.Project()}, s, a.Sessions[1])
	delete(a.TmuxNames, "s1")
	delete(a.TmuxPanes, "s1")
	a.TmuxNames[id], a.TmuxPanes[id], a.PanePIDs[id], a.restore.starts[id] = session, pane, pid, start
}

// Regression: the second Arbor window, whose copy of the
// record still holds the process the first window's :close replaced (it
// reads the write a moment later), let the new process's listing take a
// letter of its own and gave the record a fresh one. The record keeps its
// letter; the listing it can't tie to the record yet waits for a letter
// (labelSettle) and never gets one the record holds; once the window reads
// the write, it is the record's row, with the record's letter.
func TestALetterStaysWithTheRecordWhileThisWindowLagsItsWrite(t *testing.T) {
	settle := labelSettle
	defer func() { labelSettle = settle }()
	labelSettle = time.Hour
	r, _ := labelRig(t)
	rec, id, letter := letteredRecord(t, r)
	listIn(r, "s1n", "ag", "%7", 5252, "S-new") // the other window's :close started it
	for i := 0; i < 3; i++ {
		r.s.syncLabels()
	}
	if got := r.s.LabelOf("claude:s1n"); got != "" {
		t.Errorf("the listing this window can't tie to the record yet has letter %q", got)
	}
	if r.s.labels.byKey[id] != letter {
		t.Errorf("the record's letter is %q, was %q", r.s.labels.byKey[id], letter)
	}
	// The window reads the other window's write.
	tracking.WriteProcess(rec, tracking.Written{Pane: tracking.Pane{Server: "srv", Session: "ag", ID: "%7", First: tracking.Proc{PID: 5252, Start: "S-new"}}, At: time.Now()})
	r.s.syncLabels()
	if got := r.s.LabelOf("claude:s1n"); got != letter {
		t.Errorf("once bound, the agent's letter is %q, want the record's %q", got, letter)
	}
}

// Review: a claude the owner starts by hand in the tmux
// session of a paused agent is no listing of that agent's record. It never
// gets the record's letter: it waits labelSettle, then gets its own; the
// paused record keeps its letter.
func TestAHandClaudeInAPausedAgentsSessionNeverGetsItsLetter(t *testing.T) {
	settle := labelSettle
	defer func() { labelSettle = settle }()
	labelSettle = time.Hour
	r, _ := labelRig(t)
	rec, id, letter := letteredRecord(t, r)
	rec.Paused = true
	listIn(r, "hand", "ag", "%12", 6161, "S-hand")
	r.s.agents.Outside = map[string]OutsideSession{"hand": {PID: 6161, ProcStart: "S-hand", TmuxSession: "ag", Pane: "%12", PanePID: 6161}}
	for i := 0; i < 3; i++ {
		r.s.syncLabels()
	}
	if got := r.s.LabelOf("claude:hand"); got != "" {
		t.Errorf("the hand claude got letter %q while it waits (the paused agent's is %q)", got, letter)
	}
	labelSettle = 0
	r.s.syncLabels()
	if got := r.s.LabelOf("claude:hand"); got == "" || got == letter {
		t.Errorf("the hand claude's letter is %q, want its own (the paused agent's is %q)", got, letter)
	}
	if r.s.labels.byKey[id] != letter {
		t.Errorf("the paused record's letter is %q, was %q", r.s.labels.byKey[id], letter)
	}
	if ident := r.s.labels.ident["claude:hand"]; ident == id {
		t.Errorf("the hand claude is lettered by the paused agent's record")
	}
}

// w on a paused agent in this window: until the list shows the new process,
// its row is the start alone (unlistedRows, key tmux:<session>). That row is
// the record's (the start's pane and process are the ones written on it), so
// it shows the record's letter and no tmux:<session> key takes it (the key kept the old letter and the
// record got a new one).
func TestAStartNotListedYetShowsItsRecordsLetter(t *testing.T) {
	r, _ := labelRig(t)
	rec, id, letter := letteredRecord(t, r)
	a := &r.s.agents
	place(r.s, map[string]workspace.Project{"s2": r.s.host.Project()}, a.Sessions[1])
	delete(a.TmuxNames, "s1")
	a.Started = map[string]StartedAgent{"ag": {At: time.Now(), Pane: "%30", PID: 7070, Start: "S7070", Server: "srv", ProjectID: r.s.host.Project().ID}}
	tracking.WriteProcess(rec, tracking.Written{Pane: tracking.Pane{Server: "srv", Session: "ag", ID: "%30", First: tracking.Proc{PID: 7070, Start: "S7070"}}, At: time.Now()})
	r.s.syncLabels()
	if got := r.s.labels.ident["tmux:ag"]; got != id {
		t.Fatalf("the start's row is lettered by %q, want its record %q (idents %v)", got, id, r.s.labels.ident)
	}
	if got := r.s.LabelOf("tmux:ag"); got != letter {
		t.Errorf("the start's row has letter %q, want the record's %q", got, letter)
	}
	// A start in that session the record was not written for (another
	// pane) is no row of the record.
	a.Started["ag"] = StartedAgent{At: time.Now(), Pane: "%31", PID: 7171, Start: "S7171", Server: "srv", ProjectID: r.s.host.Project().ID}
	r.s.syncLabels()
	if got := r.s.labels.ident["tmux:ag"]; got == id {
		t.Errorf("a start the record was not written for is lettered by the record")
	}
}

// Regression: labels.json kept tmux:<session> keys holding the
// agents' old letters, never cleared. Such a key, in a session a record holds
// and with no row of it, goes at the next sync; the record keeps its letter.
func TestAStaleStartKeyInARecordsSessionGoes(t *testing.T) {
	r, _ := labelRig(t)
	_, id, letter := letteredRecord(t, r)
	r.s.labels.byKey["tmux:ag"] = "J"
	if letter == "J" {
		r.s.labels.byKey["tmux:ag"] = "K"
	}
	r.s.syncLabels()
	if l, ok := r.s.labels.byKey["tmux:ag"]; ok {
		t.Errorf("the stale key tmux:ag still holds %q", l)
	}
	if r.s.labels.byKey[id] != letter {
		t.Errorf("the record's letter is %q, was %q", r.s.labels.byKey[id], letter)
	}
}
