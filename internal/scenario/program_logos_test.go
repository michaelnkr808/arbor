package scenario

import (
	"io"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

func kittyLooks(d *Desk, session string) {
	d.T.Helper()
	cmd := exec.Command(d.bins.tmux, "-L", d.socket, "-f", "/dev/null", "-C", "attach-session", "-t", "="+session)
	for _, kv := range d.env {
		if !strings.HasPrefix(kv, "TERM=") {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	cmd.Env = append(cmd.Env, "TERM=xterm-kitty")
	in, err := cmd.StdinPipe()
	if err != nil {
		d.T.Fatal(err)
	}
	cmd.Stdout, cmd.Stderr = io.Discard, io.Discard
	if err := cmd.Start(); err != nil {
		d.T.Fatal(err)
	}
	d.T.Cleanup(func() {
		in.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	d.Wait("a kitty to look", Timeout, func() bool {
		out, _ := d.TmuxErr("list-clients", "-F", "#{client_termname}")
		return strings.Contains(out, "xterm-kitty")
	})
}

func paneOptions(d *Desk, pane string) string {
	d.T.Helper()
	var ours []string
	for _, l := range strings.Split(d.Tmux("show-options", "-p", "-t", pane), "\n") {
		if strings.Contains(l, "passthrough") {
			ours = append(ours, l)
		}
	}
	return strings.Join(ours, ", ")
}

func waitPaneOptions(d *Desk, pane, what, want string) {
	d.T.Helper()
	d.Wait(what, Timeout, func() bool { return paneOptions(d, pane) == want })
}

const logoOptionsSet = "@arbor-passthrough 1, allow-passthrough on"

func logoDesk(t *testing.T) (*Desk, string) {
	t.Helper()
	d, pane := open(t)
	d.Tmux("set-option", "-p", "-t", pane, "remain-on-exit", "on")
	kittyLooks(d, d.Tmux("display-message", "-p", "-t", pane, "#{session_name}"))
	waitPaneOptions(d, pane, "Arbor to turn passthrough on for its pane", logoOptionsSet)
	return d, pane
}

func paneDead(d *Desk, pane string) func() bool {
	return func() bool { return d.Tmux("display-message", "-p", "-t", pane, "#{pane_dead}") == "1" }
}

func TestArborTurnsPassthroughOnForItsPaneOnlyAndTakesItBackWhenItQuits(t *testing.T) {
	d, pane := logoDesk(t)
	other := d.Tmux("split-window", "-d", "-t", pane, "-P", "-F", "#{pane_id}", "sleep", "600")
	for _, look := range [][]string{
		{"show-options", "-p", "-t", other},
		{"show-options", "-w", "-t", pane},
		{"show-options", "-t", pane},
		{"show-options", "-g"},
		{"show-options", "-s"},
	} {
		if out := d.Tmux(look...); strings.Contains(out, "passthrough") {
			t.Errorf("tmux %v: %s", look, out)
		}
	}
	if out := d.Tmux("show-options", "-gwv", "allow-passthrough"); out != "off" {
		t.Errorf("the global option is %q", out)
	}
	d.Tmux("kill-pane", "-t", other)
	toList(d, pane)
	d.Keys(pane, "q")
	d.Wait("Arbor to quit", Timeout, paneDead(d, pane))
	if left := paneOptions(d, pane); left != "" {
		t.Errorf("left on the pane: %s", left)
	}
}

func TestPassthroughIsTakenBackAfterASignalAndAfterACrash(t *testing.T) {
	d, pane := logoDesk(t)
	signal := func(s syscall.Signal) {
		t.Helper()
		pid, err := strconv.Atoi(d.Tmux("display-message", "-p", "-t", pane, "#{pane_pid}"))
		if err != nil || pid <= 1 {
			t.Fatalf("pid %d: %v", pid, err)
		}
		if err := syscall.Kill(pid, s); err != nil {
			t.Fatal(err)
		}
		d.Wait("Arbor to end", Timeout, paneDead(d, pane))
	}
	signal(syscall.SIGKILL)
	if left := paneOptions(d, pane); left != logoOptionsSet {
		t.Fatalf("after a crash: %q", left)
	}
	d.Tmux("respawn-pane", "-t", pane)
	d.WaitScreen(pane, "the next Arbor", func(s string) bool { return onHome(s) || onList(s) })
	signal(syscall.SIGTERM)
	if left := paneOptions(d, pane); left != "" {
		t.Errorf("left on the pane: %s", left)
	}
}
