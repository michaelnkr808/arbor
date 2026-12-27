package app

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/agentops"
	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

const otherThread = "0199c0de-0000-7000-8000-00000000beef"

func eachRealProgram(t *testing.T, run func(t *testing.T, r *foundRig)) {
	t.Helper()
	was := agentops.ProcessGone
	agentops.ProcessGone = claudecode.PIDGone
	t.Cleanup(func() { agentops.ProcessGone = was })
	eachFoundProgram(t, run)
}

func (r *foundRig) leftRecord(pane string) *tree.Node {
	r.t.Helper()
	n := r.endedRecord()
	n.ResumeID = otherThread
	n.Process.TmuxPane = pane
	r.m.persist()
	return n
}

func (r *foundRig) freshInShell(not int) int {
	r.t.Helper()
	r.tmux("send-keys", "-t", r.pane, "-l", r.bin)
	r.tmux("send-keys", "-t", r.pane, "Enter")
	for deadline := time.Now().Add(20 * time.Second); r.front() != r.k.Process() || r.job() == not; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			r.t.Fatalf("waited for a fresh program in its shell; notice %q, panes:\n%s\n%s", r.m.notice, r.panes(), r.terminal())
		}
	}
	return r.job()
}

func (r *foundRig) tty() *os.File {
	r.t.Helper()
	tty, err := os.OpenFile(r.tmux("display-message", "-p", "-t", r.pane, "#{pane_tty}"), os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		r.t.Fatal(err)
	}
	return tty
}

func (r *foundRig) terminal() string {
	r.t.Helper()
	tty := r.tty()
	defer tty.Close()
	stty := exec.Command("stty", "-a")
	stty.Stdin = tty
	modes, _ := stty.CombinedOutput()
	ps, _ := exec.Command("ps", "-t", strings.TrimPrefix(tty.Name(), "/dev/"), "-o", "pid,ppid,pgid,tpgid,stat,comm").CombinedOutput()
	return fmt.Sprintf("its screen:\n%s\nits modes:\n%s\nits processes:\n%s", r.tmux("capture-pane", "-p", "-t", r.pane), modes, ps)
}

func (r *foundRig) heldBelow() (*tree.Node, int) {
	r.t.Helper()
	n := r.endedRecord()
	agent := r.resumeInShell(true)
	r.open()
	r.until("its record on the process below the shell", func() bool { r.polled(1); return r.m.tree.Get(n.ID).Process.TmuxPID == agent })
	r.point()
	return n, agent
}

func (r *foundRig) pressD() {
	r.t.Helper()
	r.press("d")
	_ = oneScreenText(r.m)
}

func (r *foundRig) keeps(n *tree.Node, conversation string) {
	r.t.Helper()
	if now := r.m.tree.Get(n.ID); now == nil || now.EndedByYou || now.ResumeID != conversation {
		r.t.Errorf("the record %+v, want its conversation %s kept; notice %q", now, conversation, r.m.notice)
	}
}

func TestDNeverEndsAnotherConversationResumedByHandUnderTheSameName(t *testing.T) {
	for name, same := range map[string]bool{"in another pane": false, "in the pane on record": true} {
		t.Run(name, func(t *testing.T) {
			eachRealProgram(t, func(t *testing.T, r *foundRig) {
				ended := r.endedRecord()
				ended.Status = tree.StatusKilled
				agent := r.resumeInShell(true)
				pane := "%99"
				if same {
					pane = r.pane
				}
				left := r.leftRecord(pane)
				r.open()
				r.polled(3)
				r.point()
				r.pressD()
				asked := r.m.tv.StopPrompt()
				if asked != "" && r.k.IsCodex() {
					r.press("y")
					r.keeps(left, otherThread)
					r.shellStays()
					if r.runs(agent) || !r.m.tree.Get(ended.ID).EndedByYou {
						t.Errorf("its own record's conversation: agent runs %v, notice %q", r.runs(agent), r.m.notice)
					}
					return
				}
				if asked != "" {
					t.Errorf("d asks %q", asked)
					r.press("y")
				} else if r.m.notice == "" {
					t.Error("d says nothing")
				}
				r.shellStays()
				r.keeps(left, otherThread)
				if !r.runs(agent) {
					t.Errorf("the other conversation's program ended; notice %q", r.m.notice)
				}
			})
		})
	}
}

func TestDNeverEndsAFreshProgramStartedInTheSameShellSinceTheLastLook(t *testing.T) {
	for name, after := range map[string]bool{"before d": false, "between d and y": true} {
		t.Run(name, func(t *testing.T) {
			eachRealProgram(t, func(t *testing.T, r *foundRig) {
				n, agent := r.heldBelow()
				if after {
					r.ask()
				}
				r.quits(agent)
				fresh := r.freshInShell(agent)
				if !after {
					r.pressD()
					if q := r.m.tv.StopPrompt(); q != "" {
						t.Errorf("d asks %q", q)
					}
				}
				if r.m.tv.StopPrompt() != "" {
					r.press("y")
				}
				r.shellStays()
				r.keeps(n, firstThread)
				if !r.runs(fresh) {
					t.Errorf("the fresh program ended; notice %q", r.m.notice)
				}
				if !strings.Contains(r.m.notice, "not the one Arbor has on record") || !strings.Contains(r.m.notice, "nothing was ended") && !strings.Contains(r.m.notice, "Not deleted") {
					t.Errorf("notice %q", r.m.notice)
				}
				r.polled(3)
				r.point()
				r.pressD()
				if q := r.m.tv.StopPrompt(); q != "" && !strings.HasPrefix(q, "Arbor has no record of starting keen") {
					t.Errorf("after the next look d asks %q", q)
				}
				r.keeps(n, firstThread)
			})
		})
	}
}

func TestEveryActionLeavesTheProgramInFrontOfAStoppedOneAlone(t *testing.T) {
	eachRealProgram(t, func(t *testing.T, r *foundRig) {
		n, agent := r.heldBelow()
		if err := syscall.Kill(-agent, syscall.SIGSTOP); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = syscall.Kill(-agent, syscall.SIGKILL) })
		r.until("the shell's prompt", func() bool { return r.front() != r.k.Process() })
		fresh := r.freshInShell(agent)
		r.polled(3)
		if now := r.m.tree.Get(n.ID); !tracking.LiveClaim(now) || now.Process.TmuxPID != agent {
			t.Fatalf("the record left its stopped process: %+v, notice %q", now, r.m.notice)
		}
		for name, act := range map[string]func(){
			":close":        func() { colon(r.m, "close") },
			":restart":      func() { colon(r.m, "restart keen") },
			"w":             func() { r.press("w") },
			"p in Messages": func() { r.settle(r.m.tv.StopLikeRestart(r.k.RowKey("keen"))) },
		} {
			r.point()
			r.m.notice = ""
			act()
			if !strings.Contains(r.m.notice, "resumed by hand below a shell") {
				t.Errorf("%s says %q", name, r.m.notice)
			}
		}
		r.point()
		r.pressD()
		if q := r.m.tv.StopPrompt(); q != "" {
			t.Errorf("d asks %q", q)
			r.press("y")
		}
		if !strings.Contains(r.m.notice, "nothing was ended") {
			t.Errorf("d says %q", r.m.notice)
		}
		time.Sleep(200 * time.Millisecond)
		if !r.runs(fresh) || !r.runs(agent) {
			t.Errorf("fresh runs %v, the stopped one %v; notice %q", r.runs(fresh), r.runs(agent), r.m.notice)
		}
		r.keeps(n, firstThread)
		r.shellStays()
	})
}

func TestDNeverEndsAFreshProgramThatGotTheOldOnesProcessNumber(t *testing.T) {
	eachRealProgram(t, func(t *testing.T, r *foundRig) {
		n, agent := r.heldBelow()
		r.quits(agent)
		fresh := r.freshInShell(agent)
		const before = "Tue Dec  1 10:00:00 2020"
		p := &r.m.tree.Get(n.ID).Process
		p.TmuxPID, p.AgentPID, p.PaneStart, p.AgentStart, p.ClaudeStart = fresh, fresh, before, before, before
		r.m.persist()
		r.polled(2)
		r.point()
		r.pressD()
		if q := r.m.tv.StopPrompt(); q != "" {
			t.Errorf("d asks %q", q)
			r.press("y")
		}
		r.shellStays()
		r.keeps(n, firstThread)
		if !r.runs(fresh) || !strings.Contains(r.m.notice, "nothing was ended") {
			t.Errorf("fresh runs %v, notice %q", r.runs(fresh), r.m.notice)
		}
	})
}
