package app

import (
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/agentops"
	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func (r *cutRig) stoppedFor(why string, paused bool) {
	r.t.Helper()
	was := agentops.ProcessGone
	agentops.ProcessGone = claudecode.PIDGone
	r.t.Cleanup(func() { agentops.ProcessGone = was })
	if err := r.restore(); err != nil {
		r.t.Fatal(err)
	}
	r.reopen()
	r.polls(3)
	r.oneOf("before the stop")
	n := agentNamed(r.m.tree, "keen")
	if paused {
		n.Paused = true
		if err := r.m.tree.SetClaudeState(n.ID, "paused", tree.StatusIdle); err != nil {
			r.t.Fatal(err)
		}
	}
	r.m.persist()
	p := tracking.ProcessOf(n)
	note := workspace.StopNote{Token: strings.Repeat("ef", 16), Project: r.a.ID, Node: n.ID, PID: p.PID, Start: p.Start, For: why, At: time.Now()}
	if err := r.ws.PutStopNote(note); err != nil {
		r.t.Fatal(err)
	}
	r.tmux("kill-session", "-t", "=keen")
	time.Sleep(300 * time.Millisecond)
	r.reopen()
	r.polls(4)
}

func TestACloseCutOffBeforeItsNewStartSaysSoAndROffersIt(t *testing.T) {
	eachCutProgram(t, func(t *testing.T, r *cutRig) {
		r.stoppedFor("close", true)
		n := agentNamed(r.m.tree, "keen")
		if n == nil || !n.StoppedByRestart || n.Paused || !strings.Contains(r.m.notice, "keen was stopped by :close, and Arbor was cut off before it started it again; R brings it back") {
			t.Fatalf("record %+v, notice %q", n, r.m.notice)
		}
		press(r.m, "R")
		if !r.m.tv.RestorePending() {
			t.Errorf("R does not offer it: %q", r.m.notice)
		}
	})
}

func TestAPauseCutOffAfterTheAgentEndedStaysAPause(t *testing.T) {
	eachCutProgram(t, func(t *testing.T, r *cutRig) {
		r.stoppedFor("pause", false)
		n := agentNamed(r.m.tree, "keen")
		if n == nil || !n.Paused || n.StoppedByRestart || !strings.Contains(r.m.notice, "keen is paused: Arbor was cut off while it was pausing it; w brings it back") {
			t.Fatalf("record %+v, notice %q", n, r.m.notice)
		}
		if saved := onDisk(t, r.ws, r.a).Get(n.ID); saved == nil || !saved.Paused {
			t.Errorf("on disk %+v", saved)
		}
	})
}

func TestADeleteCutOffAfterTheAgentEndedStaysADelete(t *testing.T) {
	eachCutProgram(t, func(t *testing.T, r *cutRig) {
		r.stoppedFor("delete", false)
		for _, n := range onDisk(t, r.ws, r.a).State().Nodes {
			if n.Type == tree.NodeAgent && (n.Status != tree.StatusKilled || !n.EndedByYou || n.ResumeID != "") {
				t.Errorf("on disk %+v", n)
			}
		}
		if !strings.Contains(r.m.notice, "Deleted keen.") || !strings.Contains(r.m.notice, "Arbor was cut off while it was deleting it") || strings.Contains(r.m.notice, "stopped by a restart") {
			t.Errorf("notice %q", r.m.notice)
		}
		for _, row := range r.m.agents.AgentRows() {
			if !row.Header && !row.Head {
				t.Errorf("a row is left: %+v", row)
			}
		}
	})
}
