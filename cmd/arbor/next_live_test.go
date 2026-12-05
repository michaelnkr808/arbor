package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

// arbor next live: on one private tmux server, a second session's client is
// switched to Arbor's own session and window. Every tmux command here (the
// cleanup too) goes to a private server: its own socket name (-L) in its own
// socket folder, so nothing reaches the owner's tmux, Arbor home or ~/.claude.
// Only runs with ARBOR_LIVE_TMUX=1:
//
//	ARBOR_LIVE_TMUX=1 go test ./cmd/arbor -run TestNextLive -count=1 -v
func TestNextLive(t *testing.T) {
	if os.Getenv("ARBOR_LIVE_TMUX") != "1" {
		t.Skip("set ARBOR_LIVE_TMUX=1 to drive a private tmux")
	}
	tmuxBin, err := exec.LookPath("tmux")
	if err != nil {
		t.Skip("tmux is not installed")
	}
	sockDir, err := os.MkdirTemp("/tmp", "arbn")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(sockDir) })
	home := t.TempDir()
	sock := fmt.Sprintf("arbor-next-live-%d", time.Now().UnixNano())
	// priv builds a tmux command that can only reach the private server.
	priv := func(args ...string) *exec.Cmd {
		cmd := exec.Command(tmuxBin, append([]string{"-L", sock, "-f", "/dev/null"}, args...)...)
		cmd.Env = []string{"PATH=/usr/bin:/bin:/usr/sbin:/sbin", "HOME=" + home, "TMUX_TMPDIR=" + sockDir}
		return cmd
	}
	run := func(args ...string) string {
		t.Helper()
		out, err := priv(args...).CombinedOutput()
		if err != nil {
			t.Fatalf("tmux %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	run("new-session", "-d", "-s", "arbor", "-x", "100", "-y", "30", "sleep 300")
	t.Cleanup(func() { priv("kill-server").Run() })
	run("set-option", "-t", "=arbor:", "@arbor-desk", "1")
	run("new-window", "-t", "=arbor:", "sleep 300") // Arbor's window is not the current one
	run("select-window", "-t", "=arbor:1")
	run("new-session", "-d", "-s", "other", "-x", "100", "-y", "30", "sleep 300")
	arborPane := run("list-panes", "-t", "=arbor:0", "-F", "#{pane_id}")
	arborWin := run("display-message", "-p", "-t", arborPane, "#{window_id}")

	// A client on "other": a control-mode client is enough for switch-client.
	ctl := priv("-C", "attach-session", "-t", "=other")
	in, err := ctl.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := ctl.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { in.Close(); ctl.Process.Kill(); ctl.Wait() })
	time.Sleep(500 * time.Millisecond)
	clients := run("list-clients", "-F", "#{client_name} #{client_session}")
	name, session, _ := strings.Cut(clients, " ")
	if session != "other" {
		t.Fatalf("the control client is on %q (%q)", session, clients)
	}

	if err := workspace.WriteWaiting(home, workspace.Waiting{WrittenAt: time.Now(), Need: 1, Pane: arborPane}); err != nil {
		t.Fatal(err)
	}
	ops := realNextOps(home)
	ops.InTmux = true
	// The tmux commands go to the private server; the switch is for the
	// second session's client, as a key binding there would do.
	ops.Tmux = func(args ...string) (string, error) {
		if args[0] == "switch-client" {
			args = append([]string{"switch-client", "-c", name}, args[1:]...)
		}
		out, err := priv(args...).Output()
		return string(out), err
	}
	var errb strings.Builder
	if code := runNext(nil, &errb, ops); code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	time.Sleep(300 * time.Millisecond)
	got := run("list-clients", "-F", "#{client_session} #{window_id}")
	if got != "arbor "+arborWin {
		t.Errorf("client is at %q, want %q", got, "arbor "+arborWin)
	}
	if _, err := os.Stat(filepath.Join(home, workspace.NextRequestFile)); err != nil {
		t.Errorf("no request was left for Arbor: %v", err)
	}
}
