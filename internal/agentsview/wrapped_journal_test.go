package agentsview

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

const wrapperPID, wrapperStart = 4500, "Fri Nov 13 04:21:05 2026"

func wrappedClaude(r *pollRig, id, conv string, pid int) pollAgent {
	return pollAgent{id: id, sid: conv, session: "cw", pane: "%50", pid: pid, cwd: r.web.Path, wrappers: []int{wrapperPID}}
}

func readsShells(r *pollRig) {
	r.procs.starts[wrapperPID] = wrapperStart
	r.procs.starts[os.Getpid()] = "Fri Nov 13 04:00:00 2026"
}

func journalStarted(t *testing.T, r *pollRig, claude int) {
	t.Helper()
	readsShells(r)
	at, err := time.ParseInLocation(tracking.PSTimeLayout, r.procs.starts[claude], time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	r.s.agents.Started["cw"] = StartedAgent{At: at, ProjectID: r.web.ID, Pane: "%50", PID: wrapperPID, Start: wrapperStart, Conv: "conv-named"}
}

func recordStart(t *testing.T, r *pollRig, listID string, claude tracking.Proc, learn bool) *tree.Node {
	t.Helper()
	n, err := r.h.tree.AddAgentNode(tree.RootID, "cw", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.AgentRuntime, n.ClaudeID, n.Kept = tree.RuntimeClaude, listID, true
	tracking.WriteStarted(n, tracking.Written{Pane: tracking.Pane{Session: "cw", ID: "%50", First: tracking.Proc{PID: wrapperPID, Start: wrapperStart}}, At: time.Now()}, claude, learn)
	return n
}

func entryOf(t *testing.T, r *pollRig, id string) TreeEntry {
	t.Helper()
	for _, es := range r.s.TreeEntriesByProject() {
		for _, e := range es {
			if e.ID == id {
				return e
			}
		}
	}
	t.Fatalf("no entry for %s", id)
	return TreeEntry{}
}

func TestAStartIntoAShellNamesItsClaude(t *testing.T) {
	r := newPollRig(t)
	r.add(t, wrappedClaude(r, "term-c", "conv-c", 4501))
	journalStarted(t, r, 4501)
	r.poll(t)
	if e := entryOf(t, r, "term-c"); !e.StartedHere || e.StartedPID != wrapperPID || e.StartedPane != "%50" || e.StartedStart != wrapperStart || e.StartedConv != "conv-named" {
		t.Errorf("the claude below the started shell: %+v", e)
	}
}

func TestAWrappedStartWhoseAnswerCameLateStillNamesItsClaude(t *testing.T) {
	r := newPollRig(t)
	r.add(t, wrappedClaude(r, "term-c", "conv-c", 4501))
	journalStarted(t, r, 4501)
	st := r.s.agents.Started["cw"]
	st.Began, st.At = st.At.Add(-time.Second), st.At.Add(3*time.Second)
	r.s.agents.Started["cw"] = st
	r.poll(t)
	if e := entryOf(t, r, "term-c"); !e.StartedHere || e.StartedPID != wrapperPID {
		t.Errorf("the claude of a start answered three seconds after it ran: %+v", e)
	}
}

func TestAClaudeThatStartedBeforeTheAskIsNeverTheStarts(t *testing.T) {
	r := newPollRig(t)
	r.add(t, wrappedClaude(r, "term-c", "conv-c", 4501))
	journalStarted(t, r, 4501)
	st := r.s.agents.Started["cw"]
	st.Began, st.At = st.At.Add(2*time.Second), st.At.Add(3*time.Second)
	r.s.agents.Started["cw"] = st
	r.poll(t)
	if e := entryOf(t, r, "term-c"); e.StartedHere {
		t.Errorf("a claude that started two seconds before the start was asked is taken for it: %+v", e)
	}
	if w := r.s.whoIs(sessionOf(t, r.s, "term-c")); w.journal != "" || w.origin == tracking.ByJournal {
		t.Errorf("a claude that started before the ask is named by the journal: %+v", w)
	}
}

func TestAStartKeepsTheConversationItNamed(t *testing.T) {
	r := newPollRig(t)
	r.s.HandleAgentStarted(AgentStartedMsg{Name: "cw", ProjectID: r.web.ID, Pane: "%50", PID: wrapperPID, Conv: "conv-named"})
	if st := r.s.agents.Started["cw"]; st.Conv != "conv-named" {
		t.Errorf("the start record's conversation = %q", st.Conv)
	}
}

func TestAStartCarriesTheConversationItNamed(t *testing.T) {
	r := newPollRig(t)
	r.s.SetBranchOps(nil, func(context.Context, tmuxdesk.StartOptions) (tmuxdesk.Started, error) {
		return tmuxdesk.Started{Name: "cw", Pane: "%50", PID: wrapperPID, SessionID: "conv-named"}, nil
	})
	msg, ok := r.s.startAgentWith(tmuxdesk.StartOptions{Name: "cw", Dir: r.web.Path}, r.web.ID, "", false, "")().(AgentStartedMsg)
	if !ok || msg.Conv != "conv-named" {
		t.Errorf("the start's answer = %+v, want conversation conv-named", msg)
	}
}

func TestASecondClaudeInAStartedPaneIsNotArbors(t *testing.T) {
	for _, conv := range []string{"conv-c", "conv-other"} {
		r := newPollRig(t)
		r.add(t, wrappedClaude(r, "term-c", "conv-c", 4501))
		journalStarted(t, r, 4501)
		r.poll(t)
		recordStart(t, r, "term-c", tracking.Proc{PID: 4501, Start: r.procs.starts[4501]}, true)
		r.add(t, wrappedClaude(r, "term-d", conv, 4502))
		r.poll(t)
		if e := entryOf(t, r, "term-c"); !e.StartedHere || e.StartedPID != wrapperPID {
			t.Errorf("%s: the claude its record learned lost its start: %+v", conv, e)
		}
		if w := r.s.whoIs(sessionOf(t, r.s, "term-d")); w.journal != "" || w.origin == tracking.ByJournal {
			t.Errorf("%s: the second claude is taken for the start: %+v", conv, w)
		}
		if e := entryOf(t, r, "term-d"); e.StartedHere {
			t.Errorf("%s: the second claude's entry carries the start: %+v", conv, e)
		}
	}
}

func TestAStartWhoseRecordLearnedNothingIsUsed(t *testing.T) {
	r := newPollRig(t)
	r.add(t, wrappedClaude(r, "term-c", "conv-c", 4501))
	r.add(t, wrappedClaude(r, "term-d", "conv-d", 4502))
	journalStarted(t, r, 4501)
	r.poll(t)
	for _, id := range []string{"term-c", "term-d"} {
		if !entryOf(t, r, id).StartedHere {
			t.Fatalf("%s is not the start's before its record is written", id)
		}
	}
	recordStart(t, r, "", tracking.Proc{PID: 4501, Start: r.procs.starts[4501]}, false)
	r.poll(t)
	for _, id := range []string{"term-c", "term-d"} {
		if e := entryOf(t, r, id); e.StartedHere {
			t.Errorf("%s still carries a start its record has used: %+v", id, e)
		}
	}
}

func TestAClaudeStartedByHandInAStartedShellBeforeTheFirstPollIsTheStarts(t *testing.T) {
	r := newPollRig(t)
	r.add(t, wrappedClaude(r, "term-h", "conv-h", 4503))
	journalStarted(t, r, 4503)
	r.poll(t)
	if w := r.s.whoIs(sessionOf(t, r.s, "term-h")); w.journal != "cw" || w.origin != tracking.ByJournal {
		t.Errorf("the hand-started claude: %+v", w)
	}
	if e := entryOf(t, r, "term-h"); !e.StartedHere || e.StartedPID != wrapperPID {
		t.Errorf("the hand-started claude's entry: %+v", e)
	}
}

func TestAWindowWithNoStartOfAWrappedClaudeDoesNotTakeIt(t *testing.T) {
	for _, learned := range []bool{true, false} {
		r := newPollRig(t)
		r.add(t, wrappedClaude(r, "term-c", "conv-c", 4501))
		readsShells(r)
		listID := ""
		if learned {
			listID = "term-c"
		}
		recordStart(t, r, listID, tracking.Proc{PID: 4501, Start: r.procs.starts[4501]}, learned)
		r.poll(t)
		if e := entryOf(t, r, "term-c"); e.StartedHere {
			t.Errorf("learned %v: a window with no start of it takes the claude for its own start: %+v", learned, e)
		}
	}
}

func TestAWrappedClaudeAfterAQuitBeforeTheFirstPollIsNotTakenForAStart(t *testing.T) {
	r := newPollRig(t)
	r.add(t, wrappedClaude(r, "term-c", "conv-c", 4501))
	readsShells(r)
	r.poll(t)
	w := r.s.whoIs(sessionOf(t, r.s, "term-c"))
	if w.startedByArbor() || w.origin == tracking.ByJournal || w.origin == tracking.ByMarks {
		t.Errorf("the claude after a reopen: %+v", w)
	}
	if e := entryOf(t, r, "term-c"); e.StartedHere {
		t.Errorf("the claude after a reopen carries a start: %+v", e)
	}
}

func TestASecondClaudeUnderAWrapperIsNotTheStartWhenTheMarksRecordedTheFirst(t *testing.T) {
	asked := time.Now()
	n := &tree.Node{ID: "1.1", Type: tree.NodeAgent, AgentRuntime: tree.RuntimeClaude}
	tracking.WriteProcess(n, tracking.Written{Pane: tracking.Pane{Server: "srv", Session: "cw", ID: "%50", First: tracking.Proc{PID: 4501, Start: "S4501"}}, At: asked.Add(time.Second)})
	shell := tracking.Proc{PID: wrapperPID, Start: wrapperStart}
	f := whoFacts{journal: []tracking.JournalEntry{{Pane: tracking.Pane{Server: "srv", Session: "cw", ID: "%50", First: shell}, Written: asked}}, names: []string{"cw"},
		ix: tracking.Build([]tracking.RecordFacts{tracking.FactsOf("p", n, false)}, nil, nil)}
	if j := f.journalFor("term-d", 4502); !j[0].Used {
		t.Error("a second claude under the wrapper finds the start unused")
	}
}

func TestAStartOnAnUnnamedServerIsUsedByARecordOnANamedOne(t *testing.T) {
	n := &tree.Node{ID: "1.1", Type: tree.NodeAgent, AgentRuntime: tree.RuntimeClaude}
	shell := tracking.Proc{PID: wrapperPID, Start: wrapperStart}
	tracking.WriteStarted(n, tracking.Written{Pane: tracking.Pane{Server: "srv", Session: "cw", ID: "%50", First: shell}, At: time.Now()}, tracking.Proc{PID: 4501, Start: "S4501"}, true)
	f := whoFacts{journal: []tracking.JournalEntry{{Pane: tracking.Pane{Server: unknownServer, Session: "cw", ID: "%50", First: shell}}}, names: []string{"cw"},
		ix: tracking.Build([]tracking.RecordFacts{tracking.FactsOf("p", n, false)}, nil, nil)}
	if j := f.journalFor("term-d", 4502); !j[0].Used {
		t.Error("a second claude finds the start unused")
	}
	if j := f.journalFor("term-w", wrapperPID); j[0].Used {
		t.Error("the shell's own process finds its start used")
	}
}
