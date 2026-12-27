package agentops

import (
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func TestTheRunningRecordAnswersForANameItSharesWithPausedOnes(t *testing.T) {
	eachByNameProgram(t, func(t *testing.T, k programs.Kind) {
		for name, c := range map[string]struct {
			change func(old, now *tree.Node)
			want   string
		}{
			"one paused, one running":           {func(old, _ *tree.Node) { old.Paused = true }, "now"},
			"one stopped by a restart":          {func(old, _ *tree.Node) { old.StoppedByRestart = true }, "now"},
			"both running":                      {func(_, _ *tree.Node) {}, ""},
			"both paused":                       {func(old, now *tree.Node) { old.Paused, now.Paused = true, true }, ""},
			"the running one names no process":  {func(old, now *tree.Node) { old.Paused = true; tracking.ClearProcess(now) }, ""},
			"the first ended, the other paused": {func(old, now *tree.Node) { old.Status = tree.StatusKilled; now.Paused = true }, "now"},
		} {
			t.Run(name, func(t *testing.T) {
				st, h, first, second := sameNameRig(t)
				record := func(s nameStart, conv string) *tree.Node {
					n, err := h.tree.AddAgentNode(tree.RootID, "lyra", tree.NodeAgent, "")
					if err != nil {
						t.Fatal(err)
					}
					n.Kept, n.AgentRuntime, n.ClaudeID, n.ResumeID = true, k.Runtime, "lyra", conv
					tracking.WriteProcess(n, tracking.Written{Pane: tracking.Pane{Session: "lyra", ID: s.pane, First: tracking.Proc{PID: s.pid, Start: startedAtOf(s.pid)}}, At: time.Now().Add(-time.Hour)})
					return n
				}
				old, now := record(first, "conv-first"), record(second, "conv-second")
				c.change(old, now)
				got := st.nodeOfRow(RestartRow{Key: k.RowKey("lyra"), Runtime: k.Runtime})
				if c.want == "" && got != nil || c.want == "now" && got != now {
					t.Errorf("the name stands for %+v, want %q", got, c.want)
				}
			})
		}
	})
}

func TestWOnAPausedRecordWhoseNameIsTakenStartsItBesideTheRunningOne(t *testing.T) {
	eachByNameProgram(t, func(t *testing.T, k programs.Kind) {
		st, h, first, second := sameNameRig(t)
		dir := h.Project().Path
		polled(h, first.listed(k, dir))
		syncTimes(st, 2)
		old := recordsHolding(h, 100)[0]
		old.Paused = true
		h.running = map[int]string{200: startedAtOf(200)}
		now, err := h.tree.AddAgentNode(tree.RootID, "lyra", tree.NodeAgent, "")
		if err != nil {
			t.Fatal(err)
		}
		now.Kept, now.AgentRuntime, now.ClaudeID, now.ResumeID = true, k.Runtime, "lyra", "conv-second"
		tracking.WriteProcess(now, tracking.Written{Pane: tracking.Pane{Session: "lyra", ID: "%9", First: tracking.Proc{PID: 200, Start: startedAtOf(200)}}, At: time.Now().Add(-time.Hour)})
		polled(h, second.listed(k, dir))
		syncTimes(st, 4)
		if !old.Paused || !tracking.LiveClaim(now) || now.Process.TmuxPID != 200 {
			t.Fatalf("paused %v, the running record %+v", old.Paused, now.Process)
		}
		f := &agentFold{Mode: modeResume, Phase: foldWorking, Plan: foldPlan{Project: h.Project().ID, ChildID: old.ID, ChildName: "lyra", Session: "lyra", InFolder: true, Worktree: dir}}
		st.fold = f
		st.handleResumeDone(resumeDoneMsg{NodeID: old.ID, Project: h.Project().ID, ID: "conv-first", Pane: tracking.Pane{Session: "lyra-2", ID: "%10", First: tracking.Proc{PID: 300, Start: startedAtOf(300)}}})
		if old.Paused || old.Process.TmuxSession != "lyra-2" || old.Process.TmuxPID != 300 || !strings.Contains(h.notice, "as lyra-2 (the name lyra is taken)") {
			t.Errorf("w: paused %v, process %+v, notice %q", old.Paused, old.Process, h.notice)
		}
		if now.Process.TmuxSession != "lyra" || now.Process.TmuxPID != 200 || now.ResumeID == "conv-first" {
			t.Errorf("the running record changed: %+v", now)
		}
	})
}
