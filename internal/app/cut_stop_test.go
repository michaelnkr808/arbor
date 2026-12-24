package app

import (
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/agentops"
	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func (r *cutRig) pane() string { return strings.Fields(r.agents()[0])[1] }

func (r *cutRig) cutStop() {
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
	n.Paused, n.BaseBranch, n.ForkPoint = true, "main", strings.Repeat("a", 40)
	if err := r.m.tree.SetClaudeState(n.ID, "paused", tree.StatusIdle); err != nil {
		r.t.Fatal(err)
	}
	r.m.persist()
	p := tracking.ProcessOf(n)
	note := workspace.StopNote{Token: strings.Repeat("ef", 16), Project: r.a.ID, Node: n.ID, PID: p.PID, Start: p.Start, Typed: "/exit", For: "restart", At: time.Now()}
	if err := r.ws.PutStopNote(note); err != nil {
		r.t.Fatal(err)
	}
	r.tmux("send-keys", "-t", r.pane(), "-l", "/exit")
	r.reopen()
}

func TestAStopArborWasCutOffInLeavesOneRunningAgent(t *testing.T) {
	eachCutProgram(t, func(t *testing.T, r *cutRig) {
		r.cutStop()
		r.polls(1)
		if !strings.Contains(r.m.notice, "keen still runs: Arbor was cut off while stopping it (/exit may stand in its box") {
			t.Errorf("notice %q", r.m.notice)
		}
		r.polls(3)
		if n := r.oneOf("after the cut"); n.ResumeID != r.conv {
			t.Errorf("the record is in %q, want %q", n.ResumeID, r.conv)
		}
		if text := dayLog(t, r.claudeEnv); strings.Count(text, "Agent \"keen\" still runs") != 1 {
			t.Errorf("the log does not say once that the agent still runs:\n%s", text)
		}
		if screen := r.tmux("capture-pane", "-p", "-t", r.pane()); strings.Count(screen, "/exit") != 1 {
			t.Errorf("its box was touched: %q", screen)
		}
		press(r.m, "R")
		if r.m.tv.RestorePending() {
			t.Errorf("R offers %q while the agent runs", r.m.tv.RestorePrompt())
		}
	})
}

func TestAStopThatEndsJustAfterTheCutLeavesAPausedRecord(t *testing.T) {
	eachCutProgram(t, func(t *testing.T, r *cutRig) {
		r.cutStop()
		r.polls(2)
		r.oneOf("after the cut")
		r.tmux("kill-session", "-t", "=keen")
		time.Sleep(300 * time.Millisecond)
		r.polls(4)
		if n := agentNamed(r.m.tree, "keen"); n == nil || !n.Paused && !n.StoppedByRestart || n.Status == tree.StatusKilled {
			t.Fatalf("record %+v, notice %q", n, r.m.notice)
		}
	})
}

func TestARestartCutOffBeforeTheNewStartSaysSoOnItsRowAndROffersIt(t *testing.T) {
	eachCutProgram(t, func(t *testing.T, r *cutRig) {
		r.cutStop()
		r.tmux("kill-session", "-t", "=keen")
		time.Sleep(300 * time.Millisecond)
		r.polls(3)
		n := agentNamed(r.m.tree, "keen")
		if n == nil || !n.StoppedByRestart || !strings.Contains(r.m.notice, "keen was stopped by :restart, and Arbor was cut off before it started it again; R brings it back") {
			t.Fatalf("record %+v, notice %q", n, r.m.notice)
		}
		said := ""
		for _, row := range r.m.agents.AgentRows() {
			if !row.Header && !row.Head {
				said += row.State
			}
		}
		if said != agentsview.StoppedByRestartWords {
			t.Errorf("its row says %q", said)
		}
		press(r.m, "R")
		if !r.m.tv.RestorePending() {
			t.Errorf("R does not offer it: %q", r.m.notice)
		}
	})
}
