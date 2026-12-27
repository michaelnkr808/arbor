package app

import (
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

const belowShellNext = "quit it in its own pane, then start it again from Arbor"

func endedPID(t *testing.T) int {
	t.Helper()
	cmd := exec.Command("true")
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	return cmd.Process.Pid
}

func (r *foundRig) endedRecord() *tree.Node {
	r.t.Helper()
	n, err := r.m.tree.AddAgentNode(tree.RootID, "keen", tree.NodeAgent, "")
	if err != nil {
		r.t.Fatal(err)
	}
	n.Kept, n.AgentRuntime, n.ClaudeID, n.ClaudeName, n.ClaudeCwd, n.ResumeID, n.SkipPermissions = true, r.k.Runtime, "keen", "keen", r.a.Path, firstThread, true
	tracking.WriteProcess(n, tracking.Written{Pane: tracking.Pane{Session: "keen", ID: "%99", First: tracking.Proc{PID: endedPID(r.t), Start: "Tue Dec  1 10:00:00 2026"}}, At: time.Now().Add(-time.Hour)})
	r.m.persist()
	return n
}

func (r *foundRig) resumeInShell(first bool) int {
	r.t.Helper()
	if first {
		r.start("/bin/sh", "-i")
		time.Sleep(300 * time.Millisecond)
	}
	r.tmux("send-keys", "-t", r.pane, "-l", r.bin+" "+r.k.Launch().Resume[0]+" "+firstThread)
	r.tmux("send-keys", "-t", r.pane, "Enter")
	r.until("the program in its shell", func() bool { return r.front() == r.k.Process() })
	return r.job()
}

func (r *foundRig) polled(n int) {
	r.t.Helper()
	for range n {
		r.m.agents.Inner().Polling = false
		r.poll(r.t)
	}
}

func (r *foundRig) quits(pid int) {
	r.t.Helper()
	if err := syscall.Kill(pid, syscall.SIGTERM); err != nil {
		r.t.Fatal(err)
	}
	r.until("the shell's prompt", func() bool { return !r.runs(pid) && r.front() != r.k.Process() })
}

func TestARecordResumedByHandBelowAShellHoldsTheProcessThatRunsThere(t *testing.T) {
	eachFoundProgram(t, func(t *testing.T, r *foundRig) {
		id := r.endedRecord().ID
		agent := r.resumeInShell(true)
		r.open()
		holds := func(pid int) func() bool {
			return func() bool {
				r.polled(1)
				n := r.m.tree.Get(id)
				return n != nil && tracking.LiveClaim(n) && n.Process.TmuxPID == pid && n.Process.TmuxPane == r.pane
			}
		}
		r.until("its record on the process below the shell", holds(agent))
		r.polled(3)
		if !holds(agent)() {
			t.Fatalf("the record left its process: %+v", r.m.tree.Get(id))
		}
		r.quits(agent)
		again := r.resumeInShell(false)
		r.until("its record on the next process below the shell", holds(again))
		r.quits(again)
		r.until("the end of its record", func() bool { r.polled(1); return !tracking.LiveClaim(r.m.tree.Get(id)) })
		r.shellStays()
	})
}

func TestCloseRestartAndPauseSayOneTrueReasonForAnAgentResumedBelowAShell(t *testing.T) {
	eachFoundProgram(t, func(t *testing.T, r *foundRig) {
		r.endedRecord()
		agent := r.resumeInShell(true)
		r.open()
		r.polled(3)
		said := map[string]string{}
		for name, act := range map[string]func(){
			":close":        func() { colon(r.m, "close") },
			":restart":      func() { colon(r.m, "restart keen") },
			"w":             func() { r.press("w") },
			"p in Messages": func() { r.settle(r.m.tv.StopLikeRestart(r.k.RowKey("keen"))) },
		} {
			r.point()
			r.m.notice = ""
			act()
			said[name] = r.m.notice
		}
		for name, notice := range said {
			if !strings.Contains(notice, "resumed by hand below a shell") || !strings.Contains(notice, belowShellNext) {
				t.Errorf("%s says %q", name, notice)
			}
		}
		if !r.runs(agent) || r.m.closing.phase != closeNone || r.m.tv.AgentFoldOpen() {
			t.Errorf("the agent runs %v, a question is open", r.runs(agent))
		}
		r.shellStays()
	})
}

func TestDOnAnAgentResumedBelowAShellEndsOnlyTheAgent(t *testing.T) {
	eachFoundProgram(t, func(t *testing.T, r *foundRig) {
		id := r.endedRecord().ID
		agent := r.resumeInShell(true)
		r.open()
		r.until("its record on the process below the shell", func() bool { r.polled(1); return r.m.tree.Get(id).Process.TmuxPID == agent })
		r.point()
		r.ask()
		if q := r.m.tv.StopPrompt(); !strings.HasPrefix(q, "keen was resumed by hand below a shell") || !strings.Contains(q, "your terminal stays") {
			t.Errorf("question %q", q)
		}
		r.press("y")
		r.shellStays()
		if r.runs(agent) || !r.m.tree.Get(id).EndedByYou || !strings.HasPrefix(r.m.notice, "Deleted keen.") {
			t.Errorf("agent runs %v, notice %q", r.runs(agent), r.m.notice)
		}
	})
}
