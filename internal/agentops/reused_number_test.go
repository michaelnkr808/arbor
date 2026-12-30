package agentops

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/codexcli"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func giveNumberAway(t *testing.T, h *fakeHost, id, runtime string) (*tree.Node, *tree.Node) {
	t.Helper()
	parent := h.tree.Get(id).ParentID
	if err := h.tree.RemoveNode(id); err != nil {
		t.Fatal(err)
	}
	other, err := h.tree.AddAgentNode(parent, "newcomer", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	if other.ID != id {
		t.Fatalf("the new agent got %s, want the number %s", other.ID, id)
	}
	other.ClaudeID, other.ClaudeName, other.AgentRuntime, other.Kept = "newcomer", "newcomer", runtime, true
	other.ClaudeState, other.Status = "working", tree.StatusRunning
	was := *other
	return other, &was
}

func untouched(t *testing.T, h *fakeHost, other, was *tree.Node, name string) {
	t.Helper()
	if !reflect.DeepEqual(other, was) {
		t.Errorf("the agent that took the number was changed:\n was %+v\n now %+v", *was, *other)
	}
	if h.claimsOut != 0 {
		t.Errorf("%d start claims still held", h.claimsOut)
	}
	if strings.Contains(h.notice, "newcomer") || !strings.Contains(h.notice, name) || !strings.Contains(strings.ToLower(h.notice), "record was removed") {
		t.Errorf("notice %q, want it to say what became of %s", h.notice, name)
	}
}

func TestALateStoppedAdoptedResumeLeavesTheAgentThatTookItsNumber(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(map[bool]string{false: "back", true: "failed"}[fail], func(t *testing.T) {
			st, h, n := adopted(t)
			drain(t, st, st.PauseOrResume())
			drain(t, st, st.StopKey(keyOf("y")))
			h.ws = newWorkspace(t)
			name := agentName(n)
			var other, was *tree.Node
			h.duringStart = func() { other, was = giveNumberAway(t, h, n.ID, tree.RuntimeClaude) }
			if fail {
				h.resumeErr = tmuxdesk.NothingStarted(errors.New("tmux wasn't found"))
			}
			drain(t, st, st.PauseOrResume())
			if other == nil {
				t.Fatalf("no start: %q", h.notice)
			}
			untouched(t, h, other, was, name)
		})
	}
}

func TestALateResumeLeavesTheAgentThatTookItsNumber(t *testing.T) {
	wasCodex, wasAgy, wasMuse := codexStanding, agyStanding, museRefusal
	t.Cleanup(func() { codexStanding, agyStanding, museRefusal = wasCodex, wasAgy, wasMuse })
	codexStanding = func(string, string, time.Time, []string) codexcli.Standing { return codexcli.Alone }
	agyStanding = func(string, string) codexcli.Standing { return codexcli.Alone }
	museRefusal = func(string, string, int) string { return "" }
	for _, k := range programs.All() {
		if !k.Allows(programs.Pause) {
			continue
		}
		for _, fail := range []bool{false, true} {
			t.Run(k.ID+map[bool]string{false: " back", true: " failed"}[fail], func(t *testing.T) {
				r := newFoldRig(t, true)
				r.paused(t)
				n := r.child
				n.AgentRuntime, n.ResumeID = k.Runtime, "conv-a"
				if k.Learns(programs.ConversationNamed) {
					n.ResumeID, _ = tmuxdesk.NewNamedSessionID(k)
				}
				name := agentName(n)
				var other, was *tree.Node
				r.h.duringStart = func() { other, was = giveNumberAway(t, r.h, n.ID, k.Runtime) }
				if fail {
					r.h.resumeErr = tmuxdesk.NothingStarted(errors.New("tmux wasn't found"))
				}
				r.pause(t)
				if other == nil {
					t.Fatalf("no start: %q", r.h.notice)
				}
				untouched(t, r.h, other, was, name)
				if r.st.AgentFoldOpen() {
					t.Error("the pane stays open")
				}
			})
		}
	}
}

func TestTheLookGivesAnUnrecordedResumedAgentARecord(t *testing.T) {
	st, h, n := adopted(t)
	drain(t, st, st.PauseOrResume())
	drain(t, st, st.StopKey(keyOf("y")))
	h.ws = newWorkspace(t)
	h.duringStart = func() { giveNumberAway(t, h, n.ID, tree.RuntimeClaude) }
	drain(t, st, st.PauseOrResume())
	resumed := outsideEntry("sid-1", 7777, startB, "/work/repo", "idle")
	resumed.Outside, resumed.StartedHere, resumed.Pane, resumed.PanePID, resumed.StartedPane, resumed.StartedPID = false, true, "%77", 7777, "%77", 7777
	polled(h, resumed)
	st.SyncClaudeNodes(time.Now())
	recs := recordsOf(h, "sid-1")
	if len(recs) != 1 || recs[0].ID == n.ID || recs[0].Outside || recs[0].Process.TmuxPane != "%77" {
		for _, rec := range recs {
			t.Logf("record %+v", *rec)
		}
		t.Errorf("the resumed agent has %d records, want one of its own", len(recs))
	}
}

func TestTheLookGivesAnUnrecordedResumedPaneARecordForEveryProgram(t *testing.T) {
	for _, k := range programs.All() {
		if !k.Allows(programs.Pause) || k.IsClaudeCode() {
			continue
		}
		t.Run(k.ID, func(t *testing.T) {
			st, h := newState(t, newFakeProvider("x"))
			polled(h, AgentEntry{Key: k.RowKey("add-b"), Runtime: k.Runtime, ID: "add-b", Name: "add-b", TmuxName: "add-b",
				State: "idle", StartedHere: true, Pane: "%77", PanePID: 7777, PID: 7777, ProcStart: startB, StartedPane: "%77", StartedPID: 7777})
			st.SyncClaudeNodes(time.Now())
			n := nodeWithKey(t, h, k.RowKey("add-b"))
			if n.Outside || n.Process.TmuxPane != "%77" || n.Process.TmuxPID != 7777 {
				t.Errorf("record %+v", *n)
			}
		})
	}
}
