package agentsview

import (
	"context"
	"fmt"
	"io"
	"math/rand"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

// The poll puts back a status line that a viewer from another computer left
// off when it died (arbor attach, tmuxdesk/statusnote.go): askTmux reads which
// session carries the note from the list-sessions it makes anyway, and heals
// it. On a private tmux server (its own socket, no config file).
func TestPollPutsBackABarADeadViewerLeft(t *testing.T) {
	tmuxBin, err := exec.LookPath("tmux")
	if err != nil {
		t.Skip("tmux is not installed")
	}
	socket := fmt.Sprintf("arbor-poll-heal-%d", rand.Intn(1_000_000))
	run := func(args ...string) string {
		t.Helper()
		out, err := exec.Command(tmuxBin, append([]string{"-u", "-L", socket, "-f", "/dev/null"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("tmux %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	run("new-session", "-d", "-s", "agent", "sleep", "600")
	t.Cleanup(func() { exec.Command(tmuxBin, "-L", socket, "kill-server").Run() })
	id := run("display-message", "-p", "-t", "=agent:", "#{session_id}")
	// A viewer turned the bar off and died: no process 999999 runs.
	run("set-option", "-t", id, "status", "off", ";",
		"set-option", "-t", id, tmuxdesk.StatusPrevOption, "-", ";",
		"set-option", "-t", id, tmuxdesk.StatusViewersOption, ".999999-1")
	d := tmuxdesk.New()
	d.TmuxBin, d.Socket = tmuxBin, socket
	d.Getenv = func(string) string { return "" }

	// arbor report's poll only reads: the bar stays off.
	d.ReadOnly = true
	if res := askTmux(context.Background(), d, nil, "", nil); !res.Ok || !res.ServerRead {
		t.Fatalf("askTmux = %+v", res)
	}
	if got := run("show-options", "-q", "-v", "-t", id, "status"); got != "off" {
		t.Fatalf("a read-only poll changed the status: %q", got)
	}

	d.ReadOnly = false
	askTmux(context.Background(), d, nil, "", nil)
	if got := run("show-options", "-q", "-v", "-t", id, "status"); got != "" {
		t.Errorf("after the poll the session's status is %q, want not set again", got)
	}
	if got := run("display-message", "-p", "-t", id, "[#{"+tmuxdesk.StatusPrevOption+"}][#{"+tmuxdesk.StatusViewersOption+"}]"); got != "[][]" {
		t.Errorf("notes left: %q", got)
	}
}

// The poll also moves a viewed session between hidden and shown: while
// someone at this computer is on it (a tmux client that is not a live
// viewer's), the bar is shown as it was; when they go, it is hidden again for
// the viewer. The viewer here is a live stand-in process whose command line
// ends like arbor attach's, and the client a control-mode one (no terminal),
// whose parent is this test, not the viewer.
func TestPollShowsTheBarForSomeoneHere(t *testing.T) {
	tmuxBin, err := exec.LookPath("tmux")
	if err != nil {
		t.Skip("tmux is not installed")
	}
	socket := fmt.Sprintf("arbor-poll-shown-%d", rand.Intn(1_000_000))
	var env []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "TMUX=") && !strings.HasPrefix(kv, "TMUX_PANE=") {
			env = append(env, kv)
		}
	}
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.Command(tmuxBin, append([]string{"-u", "-L", socket, "-f", "/dev/null"}, args...)...)
		cmd.Env = env
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("tmux %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	run("new-session", "-d", "-s", "agent", "sleep", "600")
	t.Cleanup(func() { exec.Command(tmuxBin, "-L", socket, "kill-server").Run() })
	id := run("display-message", "-p", "-t", "=agent:", "#{session_id}")

	viewer := exec.Command("/bin/sh", "-c", "sleep 60; :", "arbor", "attach", "%12") // "; :" keeps sh from becoming sleep
	if err := viewer.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { viewer.Process.Kill(); viewer.Wait() })
	// Right after the start, Linux can still show the test's own command line
	// for the new process (it has not run sh yet): wait for the stand-in's.
	var starts map[int]int64
	for deadline := time.Now().Add(2 * time.Second); ; {
		starts, err = tmuxdesk.ViewerStarts(context.Background(), []int{viewer.Process.Pid})
		if err == nil && starts[viewer.Process.Pid] != 0 || time.Now().After(deadline) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil || starts[viewer.Process.Pid] == 0 {
		t.Fatalf("ViewerStarts = %v %v", starts, err)
	}
	// The viewer turned the bar off (the session had no status of its own).
	run("set-option", "-t", id, "status", "off", ";",
		"set-option", "-t", id, tmuxdesk.StatusPrevOption, "-", ";",
		"set-option", "-t", id, tmuxdesk.StatusViewersOption, fmt.Sprintf(".%d-%d", viewer.Process.Pid, starts[viewer.Process.Pid]))

	client := exec.Command(tmuxBin, "-L", socket, "-f", "/dev/null", "-C", "attach-session", "-t", id)
	client.Env = env
	in, err := client.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	client.Stdout, client.Stderr = io.Discard, io.Discard
	if err := client.Start(); err != nil {
		t.Fatal(err)
	}
	for i := 0; run("display-message", "-p", "-t", id, "#{session_attached}") != "1"; i++ {
		if i > 200 {
			t.Fatal("the client never attached")
		}
		time.Sleep(10 * time.Millisecond)
	}
	d := tmuxdesk.New()
	d.TmuxBin, d.Socket = tmuxBin, socket
	d.Getenv = func(string) string { return "" }
	state := func() string {
		return run("display-message", "-p", "-t", id, "[#{status}][#{"+tmuxdesk.StatusShownOption+"}]") + " own " +
			run("show-options", "-q", "-v", "-t", id, "status")
	}

	d.ReadOnly = true // arbor report: only reads
	askTmux(context.Background(), d, nil, "", nil)
	if got := state(); got != "[off][] own off" {
		t.Fatalf("a read-only poll moved it: %s", got)
	}
	d.ReadOnly = false
	askTmux(context.Background(), d, nil, "", nil)
	if got := state(); got != "[on][1] own " {
		t.Errorf("someone here: after the poll %s, want the bar as before (not set on the session) and shown", got)
	}
	in.Close()
	client.Wait()
	for i := 0; run("display-message", "-p", "-t", id, "#{session_attached}") != "0"; i++ {
		if i > 200 {
			t.Fatal("the client never left")
		}
		time.Sleep(10 * time.Millisecond)
	}
	askTmux(context.Background(), d, nil, "", nil)
	if got := state(); got != "[off][] own off" {
		t.Errorf("they left: after the poll %s, want hidden again", got)
	}
}
