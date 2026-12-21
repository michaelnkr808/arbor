package app

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/agentops"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// endedAtOnce makes :close's watch find every new conversation whose pid
// ended says so ended right after it started, and has the first answer say
// what is true then (no waiting for the polls).
func endedAtOnce(t *testing.T, ended func(pid int) bool) {
	wasWatch, wasWait := closeWatch, agentops.EndedRowWait
	t.Cleanup(func() { closeWatch, agentops.EndedRowWait = wasWatch, wasWait })
	closeWatch = func(_ func(context.Context, int) (string, string), pid int, _, _ string) error {
		if ended(pid) {
			return errors.New("it ended right after it started")
		}
		return nil
	}
	agentops.EndedRowWait = 0
}

// A new conversation that ends right after :close started it (a person's
// /exit at once looks the same as a claude that could not start) keeps the
// record: it stays on the new conversation. The notice says only that it
// ended; once the polls made its row a stopped row (never seen running since
// the start), the notice names w, which starts it again.
func TestACloseWhoseNewConversationEndsAtOnceKeepsTheRecord(t *testing.T) {
	r := newCloseEnv(t)
	m := r.m
	endedAtOnce(t, func(int) bool { return true })
	r.ask(t, "solo")
	r.set(t, "solo", "working")
	r.finish(t, "solo")
	n := m.tree.Get(r.nodes["solo"])
	if len(r.ids) != 1 || n == nil || n.ResumeID != r.ids[0] || n.GivenID != r.ids[0] || n.StoppedByRestart || !slices.Contains(n.PrevResumeIDs, "sess-solo") {
		t.Fatalf("the watch changed the record: ids %v node %+v", r.ids, n)
	}
	if m.notice != "Closed solo, but its new conversation ended right after it started" {
		t.Errorf("notice %q", m.notice)
	}
	if m.closing.phase != closeNone {
		t.Errorf("the close is still under way: %v", m.closing.phase)
	}
	// Once the polls make it a stopped row on the new conversation (agentops'
	// tests run those polls; this env's processes can't be read), the next
	// look names w.
	n.StoppedByRestart = true
	m.Update(closeWatchedMsg{token: "gone", project: r.a.ID, node: n.ID, name: "solo", pid: closeNewPID, newID: r.ids[0],
		err: errors.New("it ended right after it started")})
	if m.notice != "Closed solo, but its new conversation ended right after it started; its row stays: w on it starts it again" {
		t.Errorf("notice %q", m.notice)
	}
	// Started again since (another start's record): nothing is said.
	m.notice = "kept"
	n.StoppedByRestart, n.Process.TmuxPID = false, closeNewPID+1
	m.Update(closeWatchedMsg{token: "gone", project: r.a.ID, node: n.ID, name: "solo", pid: closeNewPID, newID: r.ids[0],
		err: errors.New("it ended right after it started")})
	if m.notice != "kept" {
		t.Errorf("notice %q", m.notice)
	}
}

// A close of a project heading counts an agent whose new conversation ended
// right after it started as closed, and its summary names it: the summary
// waits for the watch, so the answer is not lost under the run's last line.
func TestCloseOnAHeadingCountsANewConversationThatEndedAtOnce(t *testing.T) {
	r := newCloseEnv(t)
	r.closeStartsApart()
	m := r.m
	endedAtOnce(t, func(pid int) bool { return pid != closeNewPID }) // every agent but the lead
	m.agents.PointAgentsAt("head:" + r.a.ID)
	colon(m, "close")
	if m.closeAll == nil {
		t.Fatalf("no project close; notice %q", m.notice)
	}
	closeStep(m, pressCmd(m, "y"))
	r.list(map[string]string{"spec": "working", "solo": "working"})
	r.poll(t)
	r.afterPoll()
	r.says(t, "spec", closeSummaryText)
	r.says(t, "solo", closeSummaryText)
	r.list(nil)
	r.poll(t)
	r.afterPoll()
	r.set(t, "boss", "working")
	r.finish(t, "boss")
	r.list(nil, "boss")
	r.poll(t)
	r.afterPoll()
	if m.closeAll != nil || !strings.HasPrefix(m.notice, "Closed 3 of 3 agents of") ||
		!strings.Contains(m.notice, "; ended right after it started: ") || !strings.Contains(m.notice, "spec") || !strings.Contains(m.notice, "solo") {
		t.Fatalf("after: batch %v notice %q", m.closeAll != nil, m.notice)
	}
	if strings.Contains(m.notice, "boss") {
		t.Errorf("the lead's new conversation runs on: %q", m.notice)
	}
	for _, name := range []string{"spec", "solo"} {
		if n := m.tree.Get(r.nodes[name]); n == nil || n.GivenID == "" || n.ResumeID != n.GivenID {
			t.Errorf("%s's record is not on its new conversation: %+v", name, n)
		}
	}
}

// After the first look said the new conversation ended, a later look whose
// row is still undecided (the wait ran out) does not set the same line again:
// whatever the bottom line says by then stays.
func TestACloseWatchSaysItsLineOnce(t *testing.T) {
	r := newCloseEnv(t)
	m := r.m
	endedAtOnce(t, func(int) bool { return true })
	r.ask(t, "solo")
	r.set(t, "solo", "working")
	r.finish(t, "solo")
	n := m.tree.Get(r.nodes["solo"])
	if n == nil || len(r.ids) != 1 || m.notice != "Closed solo, but its new conversation ended right after it started" {
		t.Fatalf("notice %q", m.notice)
	}
	m.notice = "something since"
	m.Update(closeWatchedMsg{token: "gone", project: r.a.ID, node: n.ID, name: "solo", pid: closeNewPID, newID: r.ids[0],
		err: errors.New("it ended right after it started"), waited: time.Second})
	if m.notice != "something since" {
		t.Errorf("the line was set again: %q", m.notice)
	}
}

// The watch of a new conversation records nothing: waiting for the project's
// lock (another window holds it), it is not a change that waits, so neither
// the status line nor the quit question speaks of one.
func TestAWatchIsNotAChangeThatWaits(t *testing.T) {
	m := &Model{}
	m.hold.waiting = []heldResult{{msg: closeWatchedMsg{token: "t"}}}
	if n := m.waitingChanges(); n != 0 {
		t.Errorf("a watch counts as %d waiting changes", n)
	}
	m.hold.waiting = append(m.hold.waiting, heldResult{msg: closeStartedMsg{token: "t"}})
	if n := m.waitingChanges(); n != 1 {
		t.Errorf("a start's answer and a watch count as %d waiting changes, want 1", n)
	}
}

// A node another window started again as a new conversation (its :close)
// is gone from this window's tree as a node, but what this run saw of that
// agent is kept: this window then ends its quick end as the closing window
// does, not as an agent a restart stopped.
func TestAnotherWindowsCloseKeepsWhatThisRunSaw(t *testing.T) {
	o := &tree.Node{ID: "1.2", Type: tree.NodeAgent, ClaudeID: "list-1", ResumeID: "conv-old"}
	f := &tree.Node{ID: "1.2", Type: tree.NodeAgent, ClaudeID: "tmux:solo", ResumeID: "conv-new", PrevResumeIDs: []string{"conv-old"}}
	if sameNode(o, f) || !continues(o, f) {
		t.Fatalf("same %v continues %v", sameNode(o, f), continues(o, f))
	}
	other := &tree.Node{ID: "1.2", Type: tree.NodeAgent, ClaudeID: "list-9", ResumeID: "conv-9"}
	if continues(o, other) {
		t.Error("another agent under the id continues it")
	}
	st := &tree.TreeState{Nodes: map[string]*tree.Node{"1.2": o}}
	fresh := &tree.TreeState{Nodes: map[string]*tree.Node{"1.2": f}}
	gone, continued := mergeFresh(st, fresh, map[string]bool{"1.2": true})
	if !gone["1.2"] || !continued["1.2"] {
		t.Errorf("gone %v continued %v", gone, continued)
	}
}
