package app

import (
	"context"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
)

type foundRig struct {
	*claudeEnv
	t      *testing.T
	k      programs.Kind
	desk   *tmuxdesk.Desk
	bin    string
	socket string
	env    map[string]string
	pane   string
	pid    int
}

func buildFoundStandIn(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	src := filepath.Join(dir, "main.go")
	if err := os.WriteFile(src, []byte("package main\n\nimport \"time\"\n\nfunc main() { time.Sleep(10 * time.Minute) }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "standin")
	build := exec.Command("go", "build", "-o", path, src)
	build.Env = append(os.Environ(), "GOFLAGS=", "GO111MODULE=off")
	if out, err := build.CombinedOutput(); err != nil {
		t.Skipf("can't build a stand-in program: %v %s", err, out)
	}
	return path
}

func eachFoundProgram(t *testing.T, run func(t *testing.T, r *foundRig)) {
	t.Helper()
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux is not installed")
	}
	stand := buildFoundStandIn(t)
	for _, k := range programs.All() {
		if k.IsClaudeCode() {
			continue
		}
		t.Run(k.Runtime, func(t *testing.T) { run(t, newFoundRig(t, k, stand)) })
	}
}

func newFoundRig(t *testing.T, k programs.Kind, stand string) *foundRig {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("TMUX", "")
	t.Setenv("TMUX_PANE", "")
	agentsview.SetStandInPS(claudecode.PSStart)
	t.Cleanup(func() { agentsview.SetStandInPS(psStandIn) })
	r := &foundRig{claudeEnv: newClaudeEnv(t), t: t, k: k, socket: fmt.Sprintf("arbor-found-%d", rand.Intn(1_000_000)), env: map[string]string{}}
	dir := t.TempDir()
	program := filepath.Join(dir, k.Process())
	data, err := os.ReadFile(stand)
	if err == nil {
		err = os.WriteFile(program, data, 0o755)
	}
	if err != nil {
		t.Fatal(err)
	}
	r.bin = filepath.Join(dir, k.Program)
	if k.Program != k.Process() {
		if err := os.WriteFile(r.bin, []byte("#!/bin/sh\nexec \""+program+"\" \"$@\"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	r.tmux("new-session", "-d", "-s", "arbor", "-x", "160", "-y", "40", "sleep", "600")
	t.Cleanup(func() {
		out, _ := exec.Command("tmux", "-L", r.socket, "list-sessions", "-F", "#{session_name}").Output()
		for _, name := range strings.Fields(string(out)) {
			_ = exec.Command("tmux", "-L", r.socket, "kill-session", "-t", "="+name).Run()
		}
	})
	r.desk = tmuxdesk.New()
	r.desk.Socket = r.socket
	r.desk.Getenv = func(name string) string { return r.env[name] }
	return r
}

func (r *foundRig) tmux(args ...string) string {
	r.t.Helper()
	cmd := exec.Command("tmux", append([]string{"-L", r.socket, "-f", "/dev/null"}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		r.t.Fatalf("tmux %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (r *foundRig) until(what string, ok func() bool) {
	r.t.Helper()
	for deadline := time.Now().Add(20 * time.Second); !ok(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			r.t.Fatalf("waited for %s; notice %q, panes:\n%s", what, r.m.notice, r.panes())
		}
	}
}

func (r *foundRig) panes() string {
	out, _ := exec.Command("tmux", "-L", r.socket, "list-panes", "-a", "-F", "#{session_name} #{pane_id} #{pane_pid} #{pane_current_command}").CombinedOutput()
	return string(out)
}

func (r *foundRig) start(argv ...string) {
	r.t.Helper()
	out := r.tmux(append([]string{"new-session", "-d", "-s", "keen", "-x", "120", "-y", "30", "-c", r.a.Path, "-P", "-F", "#{pane_id} #{pane_pid}"}, argv...)...)
	pane, pid, _ := strings.Cut(out, " ")
	r.pane = pane
	r.pid, _ = strconv.Atoi(pid)
}

func (r *foundRig) typeInShell() {
	r.t.Helper()
	shell := []string{"/bin/sh", "-i"}
	if path, err := exec.LookPath("zsh"); err == nil {
		shell = []string{path, "-f"}
	} else if path, err := exec.LookPath("bash"); err == nil {
		shell = []string{path, "--norc", "--noprofile", "-i"}
	}
	r.start(shell...)
	time.Sleep(300 * time.Millisecond)
	r.tmux("send-keys", "-t", r.pane, "-l", r.bin)
	r.tmux("send-keys", "-t", r.pane, "Enter")
	r.until("the program in its shell", func() bool { return r.front() == r.k.Process() })
}

func (r *foundRig) front() string {
	return filepath.Base(r.tmux("display-message", "-p", "-t", r.pane, "#{pane_current_command}"))
}

func (r *foundRig) job() int {
	r.t.Helper()
	out, err := exec.Command("ps", "-o", "tpgid=", "-p", strconv.Itoa(r.pid)).Output()
	pid, _ := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil || pid <= 1 || pid == r.pid {
		r.t.Fatalf("no program in front of the shell %d: %q %v", r.pid, out, err)
	}
	return pid
}

func (r *foundRig) runs(pid int) bool { return syscall.Kill(pid, 0) == nil }

func (r *foundRig) shellStays() {
	r.t.Helper()
	if !r.runs(r.pid) || !strings.Contains(r.panes(), "keen "+r.pane+" "+strconv.Itoa(r.pid)+" ") {
		r.t.Fatalf("the shell %d or its pane %s was ended; notice %q, panes:\n%s", r.pid, r.pane, r.m.notice, r.panes())
	}
}

func (r *foundRig) open() {
	r.t.Helper()
	r.m.EnableDesk(r.desk)
	goView(r.m, common.ViewAgents)
	send(r.m, tea.WindowSizeMsg{Width: 160, Height: 40})
	r.point()
}

func (r *foundRig) point() {
	r.t.Helper()
	key := r.k.RowKey("keen")
	r.until("the agent's row", func() bool {
		r.m.agents.Inner().Polling = false
		r.poll(r.t)
		r.m.agents.PointAgentsAt(key)
		row, ok := r.m.agents.CursorRow()
		return ok && row.Key == key
	})
	_ = oneScreenText(r.m)
}

func (r *foundRig) press(key string) {
	r.t.Helper()
	_, cmd := r.m.Update(namedKey(key))
	r.settle(cmd)
}

func (r *foundRig) settle(cmd tea.Cmd) {
	r.t.Helper()
	for queue, steps := []tea.Cmd{cmd}, 0; len(queue) > 0 && steps < 50; steps++ {
		c := queue[0]
		queue = queue[1:]
		if c == nil {
			continue
		}
		done := make(chan tea.Msg, 1)
		go func() { done <- c() }()
		select {
		case msg := <-done:
			if batch, ok := msg.(tea.BatchMsg); ok {
				queue = append(queue, batch...)
			} else if msg != nil {
				_, next := r.m.Update(msg)
				if strings.HasPrefix(fmt.Sprintf("%T", msg), "agentops.") {
					queue = append(queue, next)
				}
			}
		case <-time.After(30 * time.Second):
			r.t.Fatal("a command did not answer")
		}
	}
}

func (r *foundRig) ask() {
	r.t.Helper()
	r.press("d")
	_ = oneScreenText(r.m)
	if r.m.tv.StopPrompt() == "" {
		r.t.Fatalf("d did not ask; notice %q, panes:\n%s", r.m.notice, r.panes())
	}
}

func (r *foundRig) deleted() bool {
	for _, n := range r.m.tree.State().Nodes {
		if n.Type == tree.NodeAgent && n.EndedByYou {
			return true
		}
	}
	return false
}

func TestDOnAnAgentTypedInAShellEndsOnlyTheAgentAndTheTerminalStays(t *testing.T) {
	eachFoundProgram(t, func(t *testing.T, r *foundRig) {
		r.typeInShell()
		agent := r.job()
		r.open()
		r.ask()
		if q := r.m.tv.StopPrompt(); !strings.Contains(q, "below a shell") || !strings.Contains(q, "your terminal stays") {
			t.Errorf("the question does not say the terminal stays: %q", q)
		}
		r.press("y")
		r.shellStays()
		if r.runs(agent) || !r.deleted() || !strings.HasPrefix(r.m.notice, "Deleted keen.") || !strings.Contains(r.m.notice, "your terminal is as it was") {
			t.Errorf("agent runs %v, deleted %v, notice %q", r.runs(agent), r.deleted(), r.m.notice)
		}
	})
}

func TestDEndsNothingWhenTheAgentQuitToItsShellBeforeTheAnswer(t *testing.T) {
	eachFoundProgram(t, func(t *testing.T, r *foundRig) {
		r.typeInShell()
		agent := r.job()
		r.open()
		r.ask()
		if err := syscall.Kill(agent, syscall.SIGTERM); err != nil {
			t.Fatal(err)
		}
		r.until("the shell's prompt", func() bool { return !r.runs(agent) && r.front() != r.k.Process() })
		r.press("y")
		r.shellStays()
		if r.deleted() || !strings.HasPrefix(r.m.notice, "Not deleted: keen: ") || !strings.Contains(r.m.notice, "no "+r.k.Name+" process runs in its pane now") {
			t.Errorf("deleted %v, notice %q", r.deleted(), r.m.notice)
		}
	})
}

func TestDOnAnAgentThatIsItsPanesOwnProcessEndsItsPane(t *testing.T) {
	eachFoundProgram(t, func(t *testing.T, r *foundRig) {
		r.start("/usr/bin/env", r.bin)
		r.until("the program", func() bool { return r.front() == r.k.Process() })
		r.open()
		r.ask()
		if q := r.m.tv.StopPrompt(); strings.Contains(q, "shell") {
			t.Errorf("question %q", q)
		}
		r.press("y")
		r.until("the end of its pane", func() bool { return !r.runs(r.pid) })
		if strings.Contains(r.panes(), r.pane+" ") || !r.deleted() || !strings.HasPrefix(r.m.notice, "Deleted keen.") {
			t.Errorf("deleted %v, notice %q, panes:\n%s", r.deleted(), r.m.notice, r.panes())
		}
	})
}

func TestDOnAnAgentShownBesideArborPutsItBackAndEndsIt(t *testing.T) {
	for _, typed := range []bool{false, true} {
		t.Run(fmt.Sprintf("typed in a shell %v", typed), func(t *testing.T) {
			eachFoundProgram(t, func(t *testing.T, r *foundRig) {
				if typed {
					r.typeInShell()
				} else {
					r.start("/usr/bin/env", r.bin)
					r.until("the program", func() bool { return r.front() == r.k.Process() })
				}
				own, ownPID, _ := strings.Cut(r.tmux("list-panes", "-t", "=arbor:", "-F", "#{pane_id} #{pane_pid}"), " ")
				r.env["TMUX"], r.env["TMUX_PANE"] = r.tmux("display-message", "-p", "#{socket_path},#{pid},0"), own
				read := r.desk.ReadProcessTable
				r.desk.ReadProcessTable = func(ctx context.Context) (map[int]int, error) {
					table, err := read(ctx)
					if err == nil {
						table[os.Getpid()], _ = strconv.Atoi(ownPID)
					}
					return table, err
				}
				r.open()
				r.press("enter")
				r.until("the agent beside Arbor", func() bool { return strings.Contains(r.panes(), "arbor "+r.pane+" ") })
				r.point()
				r.ask()
				r.press("y")
				if !r.deleted() || !strings.HasPrefix(r.m.notice, "Deleted keen.") {
					t.Fatalf("notice %q, panes:\n%s", r.m.notice, r.panes())
				}
				if typed {
					r.shellStays()
				} else if strings.Contains(r.panes(), r.pane+" ") {
					t.Errorf("its pane stayed:\n%s", r.panes())
				}
				if !strings.Contains(r.panes(), "arbor "+own+" ") {
					t.Errorf("Arbor's own pane was ended:\n%s", r.panes())
				}
			})
		})
	}
}
