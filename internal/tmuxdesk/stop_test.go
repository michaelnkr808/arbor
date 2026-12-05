package tmuxdesk

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// These tests run a real tmux on a private server (its own socket, no config
// file) with a sleep stand-in for the agent, so they never see the owner's
// sessions. The server is killed at the end. They skip when tmux is missing.

func privateDesk(t *testing.T) (*Desk, func(args ...string) string) {
	t.Helper()
	tmuxBin, err := exec.LookPath("tmux")
	if err != nil {
		t.Skip("tmux is not installed")
	}
	socket := fmt.Sprintf("arbor-stop-%d", rand.Intn(1_000_000))
	run := func(args ...string) string {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, tmuxBin, append([]string{"-L", socket, "-f", "/dev/null"}, args...)...)
		cmd.Env = append(cleanEnv(), "TMUX=")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("tmux %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	// A keeper session so the server stays up while sessions come and go.
	run("new-session", "-d", "-s", "keeper", "sleep", "600")
	t.Cleanup(func() {
		_ = exec.Command(tmuxBin, "-L", socket, "kill-server").Run()
		_ = os.Remove(filepath.Join("/tmp", fmt.Sprintf("tmux-%d", os.Getuid()), socket)) // the dead server's socket file
	})
	dir := t.TempDir()
	stand := filepath.Join(dir, "agent.sh")
	if err := os.WriteFile(stand, []byte("#!/bin/sh\nexec sleep 600\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	d := New()
	d.TmuxBin, d.Socket, d.ClaudeBin = tmuxBin, socket, stand
	d.Getenv = func(string) string { return "" }
	return d, run
}

func hasSessionNamed(run func(...string) string, name string) bool {
	return strings.Contains("\n"+run("list-sessions", "-F", "#{session_name}")+"\n", "\n"+name+"\n")
}

func TestStartRecordedAndStopStarted(t *testing.T) {
	d, run := privateDesk(t)
	ctx := context.Background()
	st, err := d.StartRecorded(ctx, StartOptions{Name: "kid", Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if st.Name != "kid" || !paneIDRe.MatchString(st.Pane) || st.PID <= 0 {
		t.Fatalf("started = %+v", st)
	}
	// A pane the user added to the session is left alone: only Arbor's pane goes.
	run("split-window", "-d", "-t", "=kid:", "sleep", "600")
	out, err := d.StopStarted(ctx, st.Name, st.Pane, st.PID)
	if err != nil || out != Stopped {
		t.Fatalf("stop = %v %v", out, err)
	}
	panes := run("list-panes", "-a", "-F", "#{session_name} #{pane_id}")
	if strings.Contains(panes, st.Pane+"\n") || !strings.Contains(panes, "kid ") {
		t.Errorf("after the stop the panes are %q", panes)
	}
	// Stopping again: it has already ended (the user's pane keeps the name).
	if out, err := d.StopStarted(ctx, st.Name, st.Pane, st.PID); err != nil || out != NameTaken {
		t.Errorf("second stop = %v %v", out, err)
	}
}

func TestStopStartedLeavesAnAgentThatTookTheName(t *testing.T) {
	d, run := privateDesk(t)
	ctx := context.Background()
	st, err := d.StartRecorded(ctx, StartOptions{Name: "kid", Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	run("kill-session", "-t", "=kid")
	// Another agent now runs under the same name.
	run("new-session", "-d", "-s", "kid", "sleep", "600")
	out, err := d.StopStarted(ctx, st.Name, st.Pane, st.PID)
	if err != nil || out != NameTaken {
		t.Fatalf("stop = %v %v, want NameTaken", out, err)
	}
	if !hasSessionNamed(run, "kid") {
		t.Fatal("the other agent under the name was stopped")
	}
	// A record that names that session but not its pane changes nothing either.
	other := strings.TrimSpace(run("list-panes", "-t", "=kid:", "-F", "#{pane_id}"))
	otherPID := strings.TrimSpace(run("list-panes", "-t", "=kid:", "-F", "#{pane_pid}"))
	if _, err := d.StopStarted(ctx, "kid", other, st.PID); !errors.Is(err, ErrNotStartedHere) {
		t.Errorf("a pane with another process: err = %v", err)
	}
	if !hasSessionNamed(run, "kid") {
		t.Fatalf("the other agent was stopped (pane %s pid %s)", other, otherPID)
	}
}

func TestStopStartedRefusesAPaneThatMovedOrNoRecord(t *testing.T) {
	d, run := privateDesk(t)
	ctx := context.Background()
	st, err := d.StartRecorded(ctx, StartOptions{Name: "kid", Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	run("new-session", "-d", "-s", "elsewhere", "sleep", "600")
	run("join-pane", "-d", "-s", st.Pane, "-t", "=elsewhere:")
	if _, err := d.StopStarted(ctx, st.Name, st.Pane, st.PID); !errors.Is(err, ErrNotStartedHere) {
		t.Errorf("moved pane: err = %v", err)
	}
	if !strings.Contains(run("list-panes", "-a", "-F", "#{pane_id}"), st.Pane) {
		t.Error("the moved pane was stopped")
	}
	for _, rec := range []Started{{Name: "", Pane: st.Pane, PID: st.PID}, {Name: "kid", Pane: "", PID: st.PID}, {Name: "kid", Pane: st.Pane}} {
		if _, err := d.StopStarted(ctx, rec.Name, rec.Pane, rec.PID); !errors.Is(err, ErrNotStartedHere) {
			t.Errorf("record %+v: err = %v", rec, err)
		}
	}
}

func TestPanesInFindsPanesWorkingInAFolder(t *testing.T) {
	d, run := privateDesk(t)
	ctx := context.Background()
	wt := t.TempDir()
	sub := filepath.Join(wt, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	st, err := d.StartRecorded(ctx, StartOptions{Name: "kid", Dir: wt})
	if err != nil {
		t.Fatal(err)
	}
	if hits, err := d.PanesIn(ctx, wt, st.Pane); err != nil || len(hits) != 0 {
		t.Fatalf("only the child's own pane is there: %v %v", hits, err)
	}
	run("new-session", "-d", "-s", "shell", "-c", sub, "sleep", "600")
	away := t.TempDir()
	run("new-session", "-d", "-s", "away", "-c", away, "sleep", "600")
	// tmux reads pane_current_path from the pane's foreground process. On
	// Linux (/proc) a pane that has only just been created can show no folder,
	// or the server's own, until its process has moved into the start folder:
	// wait until tmux reports each new pane in its folder.
	for s, dir := range map[string]string{"shell": sub, "away": away} {
		path := ""
		for i := 0; i < 250; i++ {
			if path = strings.TrimSpace(run("display-message", "-p", "-t", "="+s+":", "#{pane_current_path}")); realOrClean(path) == realOrClean(dir) {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		if realOrClean(path) != realOrClean(dir) {
			t.Fatalf("tmux reports session %s in %q, not %s", s, path, dir)
		}
	}
	hits, err := d.PanesIn(ctx, wt, st.Pane)
	if err != nil || len(hits) != 1 || !strings.HasPrefix(hits[0], "shell:%") {
		t.Errorf("panes in the folder = %v %v", hits, err)
	}
}

// The kill re-checks inside tmux: a pane respawned with another process keeps
// its id, and must not be stopped by the old record.
func TestStopStartedRefusesARespawnedPane(t *testing.T) {
	d, run := privateDesk(t)
	ctx := context.Background()
	st, err := d.StartRecorded(ctx, StartOptions{Name: "kid", Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	run("respawn-pane", "-k", "-t", st.Pane, "sleep", "600")
	if _, err := d.StopStarted(ctx, st.Name, st.Pane, st.PID); !errors.Is(err, ErrNotStartedHere) {
		t.Errorf("respawned pane: err = %v", err)
	}
	// The guard in the kill command itself, with the stale pid.
	cond := fmt.Sprintf("#{&&:#{==:#{pane_pid},%d},#{==:#{session_name},%s}}", st.PID, st.Name)
	if _, err := d.tmux(ctx, d.Timeout, "if-shell", "-F", "-t", st.Pane, cond, "kill-pane -t "+st.Pane); err != nil {
		t.Fatal(err)
	}
	if !d.paneExists(ctx, st.Pane) {
		t.Error("the guarded kill stopped a pane that runs another process")
	}
}
