package agentops

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

type endedHost struct {
	*fakeHost
	stop      func() (string, error)
	stops     []string
	forgotten []string
}

func (h *endedHost) StopEndedAgentPane(_ context.Context, session, pane string, pid int) (string, error) {
	h.stops = append(h.stops, fmt.Sprintf("%s %s %d", session, pane, pid))
	return h.stop()
}

func (h *endedHost) EndedRowForgotten(session string) { h.forgotten = append(h.forgotten, session) }

func endedAgent(h *fakeHost, session, pane string, pid int) *tree.Node {
	n, _ := h.tree.AddAgentNode(tree.RootID, session, tree.NodeAgent, "")
	n.ClaudeID, n.ClaudeName, n.Kept, n.AgentRuntime = "id-"+session+pane, session, true, tree.RuntimeClaude
	tracking.WriteProcess(n, tracking.Written{Pane: tracking.Pane{Server: h.server, Session: session, ID: pane, First: tracking.Proc{PID: pid, Start: "S"}}, At: time.Now()})
	return n
}

func endedRig(t *testing.T) (*State, *endedHost, *tree.Node) {
	t.Helper()
	h := newFakeHost(t)
	eh := &endedHost{fakeHost: h}
	st := &State{}
	h.self = st
	st.Start(eh)
	n := endedAgent(h, "z4", "%2", 4100)
	return st, eh, n
}

func deleteEndedWithY(t *testing.T, st *State, h *endedHost, n *tree.Node) {
	t.Helper()
	drain(t, st, st.BeginDeleteEnded(n.ID, false))
	if !st.StopPending() {
		t.Fatalf("d did not ask; notice %q", h.notice)
	}
	drain(t, st, st.StopKey(keyOf("y")))
}

func TestDOnAnEndedRowKeepsTheRecordWhenTmuxFails(t *testing.T) {
	st, h, n := endedRig(t)
	h.stop = func() (string, error) { return "", errors.New("tmux did not answer in time") }
	deleteEndedWithY(t, st, h, n)
	if len(h.stops) != 1 {
		t.Fatalf("closes asked: %v", h.stops)
	}
	if !strings.HasPrefix(h.notice, "Not deleted: z4: tmux did not answer in time") {
		t.Errorf("notice %q", h.notice)
	}
	if n.EndedByYou || len(h.forgotten) != 0 || n.Process.TmuxPID != 4100 {
		t.Errorf("a failed tmux call forgot the record: %+v, forgotten %v", n, h.forgotten)
	}
}

func TestDOnAnEndedRowRefusesWhenTwoRecordsHoldItsSession(t *testing.T) {
	st, h, n := endedRig(t)
	endedAgent(h.fakeHost, "z4", "%7", 4700)
	h.stop = func() (string, error) { t.Fatal("tmux was asked"); return "", nil }
	drain(t, st, st.BeginDeleteEnded(n.ID, false))
	if st.StopPending() {
		t.Fatal("d asked about a session two records hold")
	}
	if !strings.HasPrefix(h.notice, "Arbor has no record of starting that agent") {
		t.Errorf("notice %q", h.notice)
	}
	if n.EndedByYou || len(h.stops) != 0 {
		t.Errorf("record %+v, closes %v", n, h.stops)
	}
}

func TestDOnAnEndedRowSaysThePaneClosedWhenTheRecordChangedMeanwhile(t *testing.T) {
	st, h, n := endedRig(t)
	h.stop = func() (string, error) {
		n.Process.TmuxPID = 5100
		return "was closed", nil
	}
	deleteEndedWithY(t, st, h, n)
	if want := "Closed z4's ended pane, but its record changed meanwhile, so it was not deleted"; h.notice != want {
		t.Errorf("notice %q, want %q", h.notice, want)
	}
	if n.EndedByYou || len(h.forgotten) != 0 {
		t.Errorf("a changed record was forgotten: %+v", n)
	}
}

func TestDOnAnEndedRowWithoutProofForgetsItAndLogsWhy(t *testing.T) {
	st, h, n := endedRig(t)
	h.stop = func() (string, error) {
		return "", fmt.Errorf("%w: pane %%2 has ended, and it has no record of Arbor's from the start, so it was left as it is", tmuxdesk.ErrNotStartedHere)
	}
	deleteEndedWithY(t, st, h, n)
	if !n.EndedByYou || len(h.forgotten) != 1 {
		t.Fatalf("not forgotten: %+v", n)
	}
	if !strings.Contains(h.notice, "Its ended pane was not closed") {
		t.Errorf("notice %q", h.notice)
	}
	logged := false
	for _, e := range h.events {
		if strings.Contains(e, "was not closed") && strings.Contains(e, "left as it is") {
			logged = true
		}
	}
	if !logged {
		t.Errorf("the daily log does not say the pane was left: %q", h.events)
	}
}
