package main

import (
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func sendTmux(t *testing.T) func(args ...string) (string, error) {
	t.Helper()
	bin, err := exec.LookPath("tmux")
	if err != nil {
		t.Skip("tmux is not installed")
	}
	socket := fmt.Sprintf("arbor-send-%d", rand.Intn(1_000_000))
	run := func(args ...string) (string, error) {
		cmd := exec.Command(bin, append([]string{"-L", socket, "-f", "/dev/null"}, args...)...)
		cmd.Env = envWithoutTmux()
		out, err := cmd.Output()
		return string(out), err
	}
	t.Cleanup(func() {
		out, _ := run("list-sessions", "-F", "#{session_name}")
		for _, s := range strings.Fields(out) {
			_, _ = run("kill-session", "-t", "="+s)
		}
	})
	return run
}

func sendStandIn(t *testing.T, program string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), program)
	if err := os.WriteFile(path, []byte("#!/bin/sh\nsleep 600\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func eachSendPane(t *testing.T, run func(t *testing.T, k programs.Kind, tmux func(...string) string, send func(extra string) string)) {
	t.Helper()
	for _, k := range programs.All() {
		t.Run(k.Name, func(t *testing.T) {
			real := sendTmux(t)
			tmux := func(args ...string) string {
				t.Helper()
				out, err := real(args...)
				if err != nil {
					t.Fatalf("tmux %v: %v", args, err)
				}
				return strings.TrimSpace(out)
			}
			boss := tmux("new-session", "-d", "-s", "boss", "-P", "-F", "#{pane_id}", "sleep", "600")
			run(t, k, tmux, func(extra string) string {
				t.Helper()
				e := newReqEnv(t)
				e.now = time.Now()
				e.saveAgents(t, e.project.ID, agentRecord("boss", "claude", ""), agentRecord("ag", k.Runtime, extra))
				ops := e.ops(boss)
				ops.Tmux = real
				var out, errb strings.Builder
				if code := runSend([]string{"ag", "the tests pass"}, strings.NewReader(""), &out, &errb, ops); code != 0 {
					t.Fatalf("exit %d: %s", code, errb.String())
				}
				_, mail, problem := e.ws.LoadHeldMail()
				if problem != "" || len(mail) != 1 {
					t.Fatalf("mail %+v, problem %q", mail, problem)
				}
				return fmt.Sprintf("%s %d", mail[0].Pane, mail[0].PanePID)
			})
		})
	}
}

func TestSendFindsTheAgentsPaneWhenAShellSplitHasTheCursor(t *testing.T) {
	eachSendPane(t, func(t *testing.T, k programs.Kind, tmux func(...string) string, send func(string) string) {
		own := tmux("new-session", "-d", "-s", "ag", "-P", "-F", "#{pane_id} #{pane_pid}", sendStandIn(t, k.Program))
		shell := tmux("split-window", "-t", "=ag:", "-P", "-F", "#{pane_id}", "/bin/sh")
		if active := tmux("display-message", "-p", "-t", "=ag:", "#{pane_id}"); active != shell {
			t.Fatalf("active %s, the shell is %s", active, shell)
		}
		if got := send(""); got != own {
			t.Errorf("a split: sent to %s, the agent is %s", got, own)
		}
		tmux("new-window", "-t", "=ag:", "/bin/sh")
		if got := send(""); got != own {
			t.Errorf("another window: sent to %s, the agent is %s", got, own)
		}
	})
}

func TestSendFindsAnAgentTmuxNamesByItsShellFromItsRecord(t *testing.T) {
	eachSendPane(t, func(t *testing.T, k programs.Kind, tmux func(...string) string, send func(string) string) {
		own := tmux("new-session", "-d", "-s", "ag", "-P", "-F", "#{pane_id} #{pane_pid}", "/bin/sh")
		tmux("split-window", "-t", "=ag:", "/bin/sh")
		pane, pid, _ := strings.Cut(own, " ")
		if got := send(`,"tmux_pane":"` + pane + `","tmux_pid":` + pid); got != own {
			t.Errorf("sent to %s, the record names %s", got, own)
		}
	})
}

func TestSendFindsAnAgentShownBesideArbor(t *testing.T) {
	eachSendPane(t, func(t *testing.T, k programs.Kind, tmux func(...string) string, send func(string) string) {
		own := tmux("new-session", "-d", "-s", "ag", "-P", "-F", "#{pane_id} #{pane_pid}", sendStandIn(t, k.Program))
		pane, _, _ := strings.Cut(own, " ")
		tmux("new-session", "-d", "-s", "desk", "sleep", "600")
		stand := tmux("split-window", "-t", "=desk:", "-P", "-F", "#{pane_id}", "sleep", "600")
		tmux("set-option", "-p", "-t", stand, "@arbor-holder", pane)
		tmux("swap-pane", "-d", "-s", pane, "-t", stand)
		if in := tmux("display-message", "-p", "-t", pane, "#{session_name}"); in != "desk" {
			t.Fatalf("the agent's pane sits in %s", in)
		}
		if got := send(""); got != own {
			t.Errorf("sent to %s, the agent is %s", got, own)
		}
	})
}
