package app

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

// :close on a project's heading (close_project.go): the pane, the team before
// the lead, at most closeAllAtOnce at once, :close off, the refusals, and
// every reader of the close state outside close.go seeing every close.

// closeStartsApart makes each start of the close env's stand-in start in a
// pane and process of its own (the lead's is the env's new pane).
func (r *closeEnv) closeStartsApart() {
	closeStart = func(*Model) func(context.Context, string, string, bool, string) (tmuxdesk.Started, error) {
		return func(_ context.Context, dir, name string, skip bool, id string) (tmuxdesk.Started, error) {
			r.starts = append(r.starts, dir+" "+name)
			r.skips = append(r.skips, skip)
			r.ids = append(r.ids, id)
			if name == "boss" {
				return tmuxdesk.Started{Name: name, Pane: closeNewPane, PID: closeNewPID, SessionID: id}, nil
			}
			i := len(r.starts)
			return tmuxdesk.Started{Name: name, Pane: fmt.Sprintf("%%6100%d", i), PID: 71000 + i, SessionID: id}, nil
		}
	}
}

// sentTo is how many times text was typed, by pane.
func (r *closeEnv) closeTyped() []string {
	var out []string
	for _, s := range r.send.all() {
		if s.text == CloseText {
			out = append(out, s.pane)
		}
	}
	return out
}

// paneOf is the pane the listing shows for the agent name.
func (r *closeEnv) paneOf(name string) string {
	for _, x := range r.m.agents.RestartRows() {
		if x.ListID == closeIDs[name] {
			return x.Pane
		}
	}
	return ""
}

func TestCloseOnAHeadingClosesTheTeamThenTheLead(t *testing.T) {
	r := newCloseEnv(t)
	r.closeStartsApart()
	m := r.m
	specPane, soloPane, bossPane := r.paneOf("spec"), r.paneOf("solo"), r.paneOf("boss")
	m.agents.PointAgentsAt("head:" + r.a.ID)
	colon(m, "close")
	if m.one.overlay != ovCloseAll || m.closeAll == nil {
		t.Fatalf("no pane; notice %q", m.notice)
	}
	text := m.closeAllText(100, 40)
	for _, want := range []string{"Close 3 agents of", "Will close:", "spec", "solo", "boss (the lead, last)", "y closes   n cancels"} {
		if !strings.Contains(text, want) {
			t.Errorf("pane lacks %q:\n%s", want, text)
		}
	}
	if items := m.closeAll.items; items[len(items)-1].name != "boss" {
		t.Errorf("the lead is not last: %+v", items)
	}
	closeStep(m, pressCmd(m, "y"))
	typed := r.closeTyped()
	if len(typed) != 2 || strings.Join(typed, " ") == "" || inList(typed, bossPane) || !inList(typed, specPane) || !inList(typed, soloPane) {
		t.Fatalf("typed /close into %v (spec %s solo %s boss %s); notice %q", typed, specPane, soloPane, bossPane, m.notice)
	}
	if !strings.Contains(m.notice, "Closing 2 of 3 agents of") || !strings.Contains(m.notice, "spec") || !strings.Contains(m.notice, "solo") {
		t.Errorf("progress %q", m.notice)
	}
	// Both work on /close, then write their summary and are idle again.
	r.list(map[string]string{"spec": "working", "solo": "working"})
	r.poll(t)
	r.afterPoll()
	r.says(t, "spec", closeSummaryText)
	r.says(t, "solo", closeSummaryText)
	r.list(nil)
	r.poll(t)
	r.afterPoll()
	if r.stops != 2 || len(r.starts) != 2 {
		t.Fatalf("stops %d starts %v; notice %q", r.stops, r.starts, m.notice)
	}
	// Only now the lead: its /close sees what its team finished.
	if typed := r.closeTyped(); len(typed) != 3 || typed[2] != bossPane {
		t.Fatalf("the lead's /close: %v; notice %q", typed, m.notice)
	}
	r.set(t, "boss", "working")
	r.finish(t, "boss")
	if r.stops != 3 || len(r.starts) != 3 {
		t.Fatalf("the lead: stops %d starts %v; notice %q", r.stops, r.starts, m.notice)
	}
	r.list(nil, "boss")
	r.poll(t)
	r.afterPoll()
	if m.closeAll != nil || !strings.HasPrefix(m.notice, "Closed 3 of 3 agents of") {
		t.Fatalf("after: batch %v notice %q", m.closeAll != nil, m.notice)
	}
	if sent := r.send.all(); !strings.HasPrefix(sent[len(sent)-1].text, "You were closed by Arbor") {
		t.Errorf("the lead's first message was not typed: %v", sent)
	}
}

func inList(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// n and Esc in the pane start nothing.
func TestCloseOnAHeadingCancelled(t *testing.T) {
	for _, key := range []string{"n", "esc"} {
		r := newCloseEnv(t)
		m := r.m
		m.agents.PointAgentsAt("head:" + r.a.ID)
		colon(m, "close")
		closeStep(m, pressCmd(m, key))
		if m.closeAll != nil || m.one.overlay != ovNone || len(r.closeTyped()) != 0 || m.notice != "Nothing was closed" {
			t.Errorf("%s: batch %v overlay %v typed %v notice %q", key, m.closeAll != nil, m.one.overlay, r.closeTyped(), m.notice)
		}
	}
}

// The skipped agents are listed with a single :close's reason.
func TestCloseOnAHeadingListsTheSkipped(t *testing.T) {
	r := newCloseEnv(t)
	m := r.m
	r.list(map[string]string{"solo": "working"})
	r.poll(t)
	m.agents.PointAgentsAt("head:" + r.a.ID)
	colon(m, "close")
	if m.closeAll == nil {
		t.Fatalf("no pane: %q", m.notice)
	}
	text := m.closeAllText(100, 40)
	if !strings.Contains(text, "Skipped:") || !strings.Contains(text, "solo: working right now") || strings.Contains(text, "Close 3") {
		t.Errorf("pane:\n%s", text)
	}
}

// fakeItem is an agent of a project's close; phase closeNone leaves it to
// start (its key names no agent, so its start is refused at once).
func fakeItem(project, name string, lead bool, phase closePhase) *closeItem {
	it := &closeItem{key: "k-" + name, name: name, lead: lead}
	if phase != closeNone {
		it.run = &closeState{phase: phase, key: it.key, label: name, projectID: project}
	}
	return it
}

// At most closeAllAtOnce at once, and the lead only once every other close
// is done.
func TestCloseOnAHeadingStaggersAndKeepsTheLeadLast(t *testing.T) {
	r := newCloseEnv(t)
	m := r.m
	p := r.a.ID
	a, b, c := fakeItem(p, "a", false, closeWaiting), fakeItem(p, "b", false, closeWaiting), fakeItem(p, "c", false, closeGreeting)
	d, e, lead := fakeItem(p, "d", false, closeNone), fakeItem(p, "e", false, closeNone), fakeItem(p, "lead", true, closeNone)
	m.closeAll = &closeBatch{projectID: p, project: "proj", items: []*closeItem{a, b, c, d, e, lead}}
	m.closeAllStep()
	if d.run != nil || e.run != nil || lead.run != nil {
		t.Fatalf("more than %d at once", closeAllAtOnce)
	}
	if line := m.closeLine(); !strings.Contains(line, "Closing 3 of 6 agents of proj: a, b, c") {
		t.Errorf("line %q", line)
	}
	a.run.phase = closeNone // a ended
	m.closeAllStep()
	if d.run == nil || e.run == nil || !d.done || !strings.Contains(d.result, "not on the list") {
		t.Fatalf("d and e did not start: %+v %+v", d, e)
	}
	if lead.run != nil {
		t.Fatal("the lead started while b and c still run")
	}
	b.run.phase, c.run.phase = closeNone, closeNone
	m.closeAllStep()
	if lead.run == nil || m.closeAll != nil {
		t.Fatalf("the lead did not start last, or the run did not end: %+v", lead)
	}
	if !strings.HasPrefix(m.notice, "Closed 0 of 6 agents of proj; not closed: ") || !strings.Contains(closeLogText(m), "lead (That agent is not on the list any more)") {
		t.Errorf("summary %q, log %s", m.notice, closeLogText(m))
	}
}

// :close off and Esc stop starting new ones; those under way finish, and
// the summary names the ones never started.
func TestCloseOnAHeadingOffStopsStartingMore(t *testing.T) {
	for _, how := range []string{"off", "esc"} {
		r := newCloseEnv(t)
		m := r.m
		p := r.a.ID
		a, d := fakeItem(p, "a", false, closeWaiting), fakeItem(p, "d", false, closeNone)
		m.closeAll = &closeBatch{projectID: p, project: "proj", items: []*closeItem{a, fakeItem(p, "b", false, closeWaiting), fakeItem(p, "c", false, closeWaiting), d}}
		m.closeAllStep()
		if how == "off" {
			colon(m, "close off")
		} else {
			closeStep(m, pressCmd(m, "esc"))
		}
		if !m.closeAll.stopped || !strings.Contains(m.notice, "still finishing: a, b, c") {
			t.Fatalf("%s: stopped %v notice %q", how, m.closeAll.stopped, m.notice)
		}
		if colon(m, "close"); !strings.Contains(m.notice, "is under way") {
			t.Errorf("%s: a second :close during the run: %q", how, m.notice)
		}
		for _, it := range m.closeAll.items[:3] {
			it.run.phase = closeNone
		}
		m.closeAllStep()
		if d.run != nil || m.closeAll != nil || !strings.Contains(m.notice, "not started: d") {
			t.Errorf("%s: d %+v notice %q", how, d.run, m.notice)
		}
	}
}

// A machine's heading, Recent and Other refuse :close with the reason.
func TestCloseOnHeadingsThatHoldNoProjectRefuses(t *testing.T) {
	m := newCloseEnv(t).m
	for _, row := range []agentsview.Row{
		{Head: true, Remote: &agentsview.RemoteRef{Machine: "framework"}},
		{Head: true, ProjectID: agentsview.RecentKey},
		{Head: true, ProjectID: ""},
	} {
		m.notice = ""
		if m.closeProjectCommand(row); m.closeAll != nil || m.notice == "" {
			t.Errorf("%+v: batch %v notice %q", row.AgentRow, m.closeAll != nil, m.notice)
		}
	}
	e := newDeskEnv(t)
	otherAgent(t, e, realDir(t))
	for _, r := range e.m.agents.AgentRows() {
		if r.Head && r.ProjectID == "" {
			e.m.agents.PointAgentsAt(r.Key)
		}
	}
	if row, ok := e.m.agents.CursorRow(); !ok || !row.Head {
		t.Fatalf("the cursor is not on Other's heading")
	}
	command(e.m, "close")
	if !strings.Contains(e.m.notice, "in no project") || e.m.closeAll != nil {
		t.Errorf("Other: %q", e.m.notice)
	}
}

// A single :close on an agent row is unchanged by a heading's: it still asks
// on the bottom line.
func TestCloseOnAnAgentRowIsStillOneAgent(t *testing.T) {
	r := newCloseEnv(t)
	selectAgent(t, r.m, "solo")
	colon(r.m, "close")
	if r.m.closing.phase != closeConfirm || r.m.closeAll != nil {
		t.Errorf("phase %v batch %v notice %q", r.m.closing.phase, r.m.closeAll != nil, r.m.notice)
	}
}

// ---- the readers ----

// runningBatch is a project's close in project p with one agent's close
// waiting for /close (key, node) and one more queued.
func runningBatch(p, key, node string) *closeBatch {
	run := &closeState{phase: closeWaiting, key: key, label: "a", projectID: p, node: node}
	return &closeBatch{projectID: p, project: "proj", items: []*closeItem{{key: key, name: "a", run: run}, {key: "queued", name: "q"}}}
}

// The store of a project a close works in is kept, for a project's close too.
func TestStoreBusyWhileAProjectCloseRuns(t *testing.T) {
	m := newCloseEnv(t).m
	if m.storeBusy("px") {
		t.Fatal("busy with nothing under way")
	}
	m.closeAll = runningBatch("px", "k", "n1")
	if !m.storeBusy("px") {
		t.Error("the store of a project's close is not kept")
	}
	m.closeAll.items[0].run.projectID = "py" // an agent's close in another project's store
	if !m.storeBusy("py") {
		t.Error("the store of one agent's close is not kept")
	}
}

// The stale-brief nudge types into no agent of a project's close: neither
// one under way nor one waiting for its turn.
func TestTheNudgeLeavesAProjectCloseAlone(t *testing.T) {
	l := newLeadEnv(t)
	l.setTimes(t, 3*24*time.Hour, time.Hour)
	key := ""
	for _, r := range l.m.leadRows() {
		key = r.Key
	}
	for _, running := range []bool{false, true} {
		b := runningBatch(l.a.ID, "other", "")
		b.items[1].key = key // the lead waits for its turn
		if running {
			b.items[0].key, b.items[0].run.key = key, key // the lead's close is under way
			b.items[1].key = "queued"
		}
		l.m.closeAll = b
		l.tick(t)
		if got := l.send.all(); len(got) != 0 {
			t.Fatalf("running %v: nudged an agent of a project's close: %v", running, got)
		}
	}
	l.m.closeAll = nil
	l.tick(t)
	if got := l.send.all(); len(got) != 1 {
		t.Fatalf("no nudge once the close ended: %v", got)
	}
}

// Esc does not open Home while a project's close still starts closes.
func TestEscKeepsToAProjectClose(t *testing.T) {
	m := newCloseEnv(t).m
	goView(m, common.ViewAgents)
	if !m.escOpensHome() {
		t.Fatal("Esc would not open Home with nothing under way")
	}
	m.closeAll = runningBatch(m.project.ID, "k", "")
	m.closeAll.items[0].run.phase = closeGreeting // none of its closes waits for /close
	if m.escOpensHome() {
		t.Error("Esc opens Home while the project's close starts more")
	}
	m.closeAll.stopped = true
	if !m.escOpensHome() {
		t.Error("Esc does not open Home once the run was stopped")
	}
	m.closeAll.items[0].run.phase = closeWaiting
	if m.escOpensHome() {
		t.Error("Esc opens Home while an agent of the run waits for /close")
	}
}

// A close's node that another window removed is forgotten, for every close
// under way (the store's reload and the open project's).
func TestEveryCloseForgetsAGoneNode(t *testing.T) {
	m := newCloseEnv(t).m
	m.closeAll = runningBatch(m.project.ID, "k", "gone-node")
	m.forgetGone(m.keyStore(), map[string]bool{"gone-node": true})
	if n := m.closeAll.items[0].run.node; n != "" {
		t.Errorf("store reload: node %q kept", n)
	}
	m.closeAll.items[0].run.node = "gone-node"
	m.afterReload(map[string]bool{"gone-node": true}, nil, "", nil)
	if n := m.closeAll.items[0].run.node; n != "" {
		t.Errorf("open project's reload: node %q kept", n)
	}
}

// The pane of a project's close counts as a question (busy) while it asks.
func TestAProjectClosesPaneIsBusy(t *testing.T) {
	m := newCloseEnv(t).m
	if m.heldBusy() {
		t.Fatal("busy with nothing open")
	}
	m.closeAll = &closeBatch{projectID: m.project.ID, project: "proj", confirm: true}
	if !m.heldBusy() || !m.closeAsking() {
		t.Error("the pane's question is not busy")
	}
}
