package tmuxdesk

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// These tests recreate a user's run on a real private tmux server: an
// agent's pane was respawned as an interactive shell and "sh launch.sh" was
// typed into it, where the script runs claude without exec. Arbor's record
// followed the process (claude's pid, not the pane's), and :close and :restart
// then failed at the stop with "pane %N now runs another process". The agent
// is sleep started through a link named claude, so its command line is
// claude's.

// wrappedAgentPane starts session name with an interactive shell, types
// "sh launch.sh" into it and returns the pane, the shell's pid and the pid of
// the "claude" the script runs as a child.
func wrappedAgentPane(t *testing.T, d *Desk, run func(...string) string, name string) (pane string, shellPID, claudePID int) {
	t.Helper()
	pane, shellPID, claudePID, _ = wrappedIn(t, d, run, name, false)
	return pane, shellPID, claudePID
}

// wrappedIn is wrappedAgentPane; with bare the pane is started with no
// command (the server's default shell, a plain sh), as tmux-resurrect or a
// plain new-session would, and it also returns the folder the shell is in.
func wrappedIn(t *testing.T, d *Desk, run func(...string) string, name string, bare bool) (pane string, shellPID, claudePID int, dir string) {
	t.Helper()
	// Any interactive shell with job control will do: zsh, else bash, else sh.
	var args []string
	if shell, err := exec.LookPath("zsh"); err == nil {
		args = []string{shell, "-f"}
	} else if shell, err := exec.LookPath("bash"); err == nil {
		args = []string{shell, "--norc", "--noprofile", "-i"}
	} else if shell, err := exec.LookPath("sh"); err == nil {
		args = []string{shell, "-i"}
	} else {
		t.Skip("no zsh, bash or sh to run as the pane's interactive shell")
	}
	if bare {
		run("set-option", "-g", "default-shell", "/bin/sh")
		run("set-environment", "-g", "ENV", "")
		args = nil
	}
	dir = t.TempDir()
	// A stand-in program named claude, built here (viewer_test.go), so its
	// command line is claude's on every system: a link to sleep is not
	// (coreutils built as one program picks the tool by that name).
	claude := namedSleep(t, "claude")
	if err := os.WriteFile(filepath.Join(dir, "launch.sh"), []byte(claude+" 600\necho launch done\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out := run(append([]string{"new-session", "-d", "-s", name, "-c", dir, "-P", "-F", "#{pane_id}\t#{pane_pid}"}, args...)...)
	p, pid, _ := strings.Cut(strings.TrimSpace(out), "\t")
	shellPID, _ = strconv.Atoi(pid)
	pane = p
	// Let the shell draw its prompt before typing.
	time.Sleep(300 * time.Millisecond)
	run("send-keys", "-t", pane, "-l", "sh launch.sh")
	run("send-keys", "-t", pane, "Enter")
	ctx := context.Background()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		parents, err := d.ParentTable(ctx)
		if err == nil {
			var below []int
			for child := range parents {
				if _, ok := walkToPane(parents, child, func(p int) bool { return p == shellPID }); ok && child != shellPID {
					below = append(below, child)
				}
			}
			args, _ := d.ProcessArgs(ctx, below)
			for pid, line := range args {
				if strings.HasPrefix(line, claude+" ") {
					claudePID = pid
				}
			}
		}
		// Ready once the script is the terminal's foreground job (its own
		// process group, not the interactive shell's) and tmux names a shell.
		cmd := strings.TrimSpace(run("display-message", "-p", "-t", pane, "#{pane_current_command}"))
		if claudePID > 0 && shells[cmd] {
			if j, err := d.ReadJob(ctx, claudePID); err == nil && j.PGID == j.TPGID && j.PGID != shellPID {
				return pane, shellPID, claudePID, dir
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	ps, _ := exec.Command("ps", "-o", "pid,ppid,pgid,tpgid,tty,args", "-t", strings.TrimPrefix(strings.TrimSpace(run("display-message", "-p", "-t", pane, "#{pane_tty}")), "/dev/")).CombinedOutput()
	t.Fatalf("the wrapped claude did not start (pane %s, shell %d, claude %d, tmux says %q)\nscreen:\n%s\nps:\n%s", pane, shellPID, claudePID,
		strings.TrimSpace(run("display-message", "-p", "-t", pane, "#{pane_current_command}")), run("capture-pane", "-p", "-t", pane), ps)
	return
}

func alive(t *testing.T, d *Desk, pid int) bool {
	t.Helper()
	parents, err := d.ParentTable(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	_, ok := parents[pid]
	return ok
}

// Regression: the stop ends only claude; the shell and the pane stay,
// and the script's next line runs (the wrapper ended on its own).
func TestStopStartedStopsAWrappedAgentOnly(t *testing.T) {
	d, run := privateDesk(t)
	pane, shellPID, claudePID := wrappedAgentPane(t, d, run, "z4")
	out, err := d.StopStarted(context.Background(), "z4", pane, claudePID)
	if err != nil || out != Stopped {
		t.Fatalf("stop = %v %v, want Stopped", out, err)
	}
	if alive(t, d, claudePID) {
		t.Error("the agent still runs")
	}
	if !alive(t, d, shellPID) || !d.paneExists(context.Background(), pane) || !hasSessionNamed(run, "z4") {
		t.Error("the wrapper shell, its pane or its session was stopped")
	}
	parents, err := d.ParentTable(context.Background())
	if err != nil || hasChild(parents, shellPID) {
		t.Errorf("the wrapper script still runs below the shell (%v)", err)
	}
	if !strings.Contains(run("capture-pane", "-p", "-t", pane), "launch done") {
		t.Error("the wrapper script did not go on after the agent ended")
	}
}

// Every other refusal holds for a pane running a shell: the agent in the
// background, a pid that is not below the pane, the pane's own shell as the
// record. Nothing is stopped.
func TestStopStartedKeepsRefusingAroundAWrapper(t *testing.T) {
	d, run := privateDesk(t)
	ctx := context.Background()
	pane, shellPID, claudePID := wrappedAgentPane(t, d, run, "z4")

	t.Run("not the foreground job", func(t *testing.T) {
		job := d.ReadJob
		d.ReadJob = func(ctx context.Context, pid int) (Job, error) {
			j, err := job(ctx, pid)
			j.TPGID = j.PGID + 1
			return j, err
		}
		defer func() { d.ReadJob = job }()
		if _, err := d.StopStarted(ctx, "z4", pane, claudePID); !errors.Is(err, ErrNotStartedHere) {
			t.Fatalf("err = %v, want ErrNotStartedHere", err)
		}
	})
	t.Run("a claude in another pane", func(t *testing.T) {
		other, _, otherPID := wrappedAgentPane(t, d, run, "other")
		if _, err := d.StopStarted(ctx, "z4", pane, otherPID); !errors.Is(err, ErrNotStartedHere) {
			t.Fatalf("err = %v, want ErrNotStartedHere", err)
		}
		if !alive(t, d, otherPID) || !d.paneExists(ctx, other) {
			t.Fatal("the other agent was stopped")
		}
	})
	t.Run("pid reused by another program", func(t *testing.T) {
		args := d.ReadArgs
		d.ReadArgs = func(context.Context, []int) (map[int]string, error) {
			return map[int]string{claudePID: "/usr/bin/vim notes.txt"}, nil
		}
		defer func() { d.ReadArgs = args }()
		if _, err := d.StopStarted(ctx, "z4", pane, claudePID); !errors.Is(err, ErrNotStartedHere) {
			t.Fatalf("err = %v, want ErrNotStartedHere", err)
		}
	})
	if !alive(t, d, claudePID) || !alive(t, d, shellPID) || !d.paneExists(ctx, pane) {
		t.Fatal("a refused stop stopped something")
	}
	// A recorded process that is gone.
	if _, err := d.StopStarted(ctx, "z4", pane, 999999); !errors.Is(err, ErrNotStartedHere) {
		t.Fatalf("a pid that does not exist: err = %v", err)
	}
}

// The signal is SIGTERM to the agent alone, and an agent that does not end is
// reported, not killed harder.
func TestStopWrappedAgentThatWontEnd(t *testing.T) {
	d, run := privateDesk(t)
	pane, _, claudePID := wrappedAgentPane(t, d, run, "z4")
	var sent []string
	d.signal = func(pid int, sig syscall.Signal) error {
		sent = append(sent, strconv.Itoa(pid)+" "+sig.String())
		return nil // ignored
	}
	d.stopWait = 300 * time.Millisecond
	if _, err := d.StopStarted(context.Background(), "z4", pane, claudePID); err == nil || !strings.Contains(err.Error(), "still running") {
		t.Fatalf("err = %v, want still running", err)
	}
	if len(sent) != 1 || sent[0] != strconv.Itoa(claudePID)+" terminated" {
		t.Fatalf("signals = %v, want one SIGTERM to %d", sent, claudePID)
	}
}

// Option 2 of the owner's: after the stop, the restart (:close's and
// :restart's both go through RestoreRecorded) starts the agent again in the
// pane the wrapper shell was left in, when that shell is provably idle: it
// is back under its own name and session, with no name-2 and no row for the
// shell. Before, the session was taken by the shell and the agent came back
// as z4-2.
func TestRestartReusesTheIdleWrapperShellsPane(t *testing.T) {
	d, run := privateDesk(t)
	ctx := context.Background()
	pane, shellPID, claudePID := wrappedAgentPane(t, d, run, "z4")
	if out, err := d.StopStarted(ctx, "z4", pane, claudePID); err != nil || out != Stopped {
		t.Fatalf("stop = %v %v", out, err)
	}
	st, reused, err := d.RestoreRecorded(ctx, StartOptions{Name: "z4", Dir: t.TempDir(), Resume: "conv-1"}, claudePID)
	if err != nil || !reused || st.Name != "z4" || st.Pane != pane || st.PID == shellPID || st.Note != "" {
		t.Fatalf("restart = %+v reused %v err %v, want z4 in pane %s", st, reused, err, pane)
	}
	if hasSessionNamed(run, "z4-2") {
		t.Fatal("a z4-2 was started")
	}
	if start := run("display-message", "-p", "-t", pane, "#{pane_start_command}"); !strings.Contains(start, "--resume conv-1") {
		t.Errorf("the pane now runs %q", start)
	}
	if mark := strings.TrimSpace(run("display-message", "-p", "-t", pane, "#{"+wrapperOption+"}")); mark != "" {
		t.Errorf("the mark stayed: %q", mark)
	}
}

// A shell left busy (something runs in it) is not touched: the agent starts
// as z4-2 and the start says why.
func TestRestartLeavesABusyWrapperShellAlone(t *testing.T) {
	d, run := privateDesk(t)
	ctx := context.Background()
	pane, shellPID, claudePID := wrappedAgentPane(t, d, run, "z4")
	if out, err := d.StopStarted(ctx, "z4", pane, claudePID); err != nil || out != Stopped {
		t.Fatalf("stop = %v %v", out, err)
	}
	run("send-keys", "-t", pane, "-l", "sleep 600")
	run("send-keys", "-t", pane, "Enter")
	for i := 0; i < 100; i++ {
		parents, _ := d.ParentTable(ctx)
		if hasChild(parents, shellPID) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	st, reused, err := d.RestoreRecorded(ctx, StartOptions{Name: "z4", Dir: t.TempDir(), Resume: "conv-1"}, claudePID)
	if err != nil || reused || st.Name != "z4-2" || st.Note == "" || st.Left != "z4" {
		t.Fatalf("restart = %+v reused %v err %v, want z4-2 with a note, leaving z4", st, reused, err)
	}
	parents, _ := d.ParentTable(ctx)
	if pid := strings.TrimSpace(run("display-message", "-p", "-t", pane, "#{pane_pid}")); pid != strconv.Itoa(shellPID) || !hasChild(parents, shellPID) {
		t.Fatal("the busy shell was touched")
	}
	// The mark is gone, so a later restart never takes the shell.
	if mark := strings.TrimSpace(run("display-message", "-p", "-t", pane, "#{"+wrapperOption+"}")); mark != "" {
		t.Errorf("the mark stayed: %q", mark)
	}
}

// A pane whose mark is not its process's pid (respawned by someone) is no
// wrapper pane; nor is one in another session.
func TestWrapperLeftNeedsTheMarkOfItsOwnShell(t *testing.T) {
	d, run := privateDesk(t)
	ctx := context.Background()
	pane, _, claudePID := wrappedAgentPane(t, d, run, "z4")
	if _, err := d.StopStarted(ctx, "z4", pane, claudePID); err != nil {
		t.Fatal(err)
	}
	if _, _, found, err := d.wrapperLeft(ctx, "keeper"); found || err != nil {
		t.Fatalf("another session: found %v err %v", found, err)
	}
	run("set-option", "-p", "-t", pane, wrapperOption, "12345")
	if _, _, found, err := d.wrapperLeft(ctx, "z4"); found || err != nil {
		t.Fatalf("a stale mark: found %v err %v", found, err)
	}
}

// The proof is made again right before the signal: a process that changed
// in between (here: its command line is no longer claude's at the second
// look) is not signalled.
func TestStopWrappedChecksAgainBeforeTheSignal(t *testing.T) {
	d, run := privateDesk(t)
	pane, _, claudePID := wrappedAgentPane(t, d, run, "z4")
	args, looks := d.ReadArgs, 0
	d.ReadArgs = func(ctx context.Context, pids []int) (map[int]string, error) {
		looks++
		if looks > 1 {
			return map[int]string{claudePID: "/usr/bin/vim notes.txt"}, nil
		}
		return args(ctx, pids)
	}
	signalled := false
	d.signal = func(int, syscall.Signal) error { signalled = true; return nil }
	if _, err := d.StopStarted(context.Background(), "z4", pane, claudePID); !errors.Is(err, ErrNotStartedHere) {
		t.Fatalf("err = %v, want ErrNotStartedHere", err)
	}
	if signalled {
		t.Fatal("a process that changed was signalled")
	}
}

// stoppedWrapped is a wrapped z4 that Arbor stopped: its pane, now its idle
// shell, carries the mark for the restart right after.
func stoppedWrapped(t *testing.T) (d *Desk, run func(...string) string, pane string, shellPID, claudePID int) {
	t.Helper()
	d, run = privateDesk(t)
	pane, shellPID, claudePID = wrappedAgentPane(t, d, run, "z4")
	if out, err := d.StopStarted(context.Background(), "z4", pane, claudePID); err != nil || out != Stopped {
		t.Fatalf("stop = %v %v", out, err)
	}
	if mark := strings.TrimSpace(run("display-message", "-p", "-t", pane, "#{"+wrapperOption+"}")); !wrapperMarkPattern.MatchString(mark) {
		t.Fatalf("the stop left the mark %q", mark)
	}
	return d, run, pane, shellPID, claudePID
}

// typeInto runs a command in the shell and waits until the screen shows mark.
func typeInto(t *testing.T, run func(...string) string, pane, command, mark string) {
	t.Helper()
	run("send-keys", "-t", pane, "-l", command)
	run("send-keys", "-t", pane, "Enter")
	for i := 0; i < 100 && !strings.Contains(run("capture-pane", "-p", "-t", pane), mark); i++ {
		time.Sleep(50 * time.Millisecond)
	}
}

// Review must-fix 1: a command started in the shell after the idle check but
// before the respawn is not killed. tmux's own check in the respawn step sees
// the pane changed, nothing is touched, and the agent starts as z4-2.
func TestTheRespawnChecksTheShellAgainInsideTmux(t *testing.T) {
	d, run, pane, shellPID, claudePID := stoppedWrapped(t)
	restoreBeforeRespawn = func() {
		run("send-keys", "-t", pane, "-l", "sleep 777")
		run("send-keys", "-t", pane, "Enter")
		for i := 0; i < 100 && strings.TrimSpace(run("display-message", "-p", "-t", pane, "#{pane_current_command}")) != "sleep"; i++ {
			time.Sleep(50 * time.Millisecond)
		}
	}
	defer func() { restoreBeforeRespawn = nil }()
	st, reused, err := d.RestoreRecorded(context.Background(), StartOptions{Name: "z4", Dir: t.TempDir(), Resume: "conv-1"}, claudePID)
	if err != nil || reused || st.Name != "z4-2" || !strings.Contains(st.Note, "used just before") {
		t.Fatalf("restart = %+v reused %v err %v, want z4-2 with a note", st, reused, err)
	}
	pid := strings.TrimSpace(run("display-message", "-p", "-t", pane, "#{pane_pid}"))
	cmd := strings.TrimSpace(run("display-message", "-p", "-t", pane, "#{pane_current_command}"))
	if pid != strconv.Itoa(shellPID) || cmd != "sleep" {
		t.Fatalf("the shell's job was killed: pane runs %s (%s)", cmd, pid)
	}
}

// Review must-fix 2: the mark is good for the restart right after the stop
// only. A shell the owner has used since (here: one command) is not taken,
// and neither is one marked longer ago than wrapperMarkTTL (a pause, a fold,
// then w or R much later).
func TestTheMarkDoesNotOutliveTheRestartAfterTheStop(t *testing.T) {
	t.Run("used since", func(t *testing.T) {
		d, run, pane, shellPID, claudePID := stoppedWrapped(t)
		typeInto(t, run, pane, "cd / && export FOO=1 && echo OWNER-WORK", "OWNER-WORK\n")
		st, reused, err := d.RestoreRecorded(context.Background(), StartOptions{Name: "z4", Dir: t.TempDir(), Resume: "conv-1"}, claudePID)
		if err != nil || reused || st.Name != "z4-2" || !strings.Contains(st.Note, "used since") {
			t.Fatalf("restart = %+v reused %v err %v, want z4-2 with a note", st, reused, err)
		}
		if pid := strings.TrimSpace(run("display-message", "-p", "-t", pane, "#{pane_pid}")); pid != strconv.Itoa(shellPID) {
			t.Fatal("the owner's shell was replaced")
		}
	})
	t.Run("too long ago", func(t *testing.T) {
		d, run, pane, shellPID, claudePID := stoppedWrapped(t)
		wrapperNow = func() time.Time { return time.Now().Add(wrapperMarkTTL + time.Minute) }
		defer func() { wrapperNow = time.Now }()
		st, reused, err := d.RestoreRecorded(context.Background(), StartOptions{Name: "z4", Dir: t.TempDir(), Resume: "conv-1"}, claudePID)
		if err != nil || reused || st.Name != "z4-2" || !strings.Contains(st.Note, "too long") {
			t.Fatalf("restart = %+v reused %v err %v, want z4-2 with a note", st, reused, err)
		}
		if pid := strings.TrimSpace(run("display-message", "-p", "-t", pane, "#{pane_pid}")); pid != strconv.Itoa(shellPID) {
			t.Fatal("the shell was replaced")
		}
		// Used once: the mark is gone.
		if mark := strings.TrimSpace(run("display-message", "-p", "-t", pane, "#{"+wrapperOption+"}")); mark != "" {
			t.Errorf("the mark stayed: %q", mark)
		}
	})
}

// Follow-up review must-fix: a wrapper shell that is refused (used since the
// stop, or marked too long ago) in a pane started with no command, idle again
// at its prompt, looks like a leftover shell too. The restart took it anyway
// (respawn-pane -k killed it), the agent ran in that session after all, and
// the note said the shell was left alone and asked to forget the session it
// had landed in. A session whose wrapper shell was refused is never reused.
func TestARefusedWrapperShellIsNotTakenAsALeftover(t *testing.T) {
	d, run := privateDesk(t)
	ctx := context.Background()
	pane, shellPID, claudePID, dir := wrappedIn(t, d, run, "z4", true)
	if out, err := d.StopStarted(ctx, "z4", pane, claudePID); err != nil || out != Stopped {
		t.Fatalf("stop = %v %v", out, err)
	}
	typeInto(t, run, pane, "echo OWNER-WORK", "OWNER-WORK\n")
	// The shell is a provable leftover by Leftover's own checks.
	if _, why, err := d.Leftover(ctx, "z4", dir, claudePID); err != nil || why != "" {
		t.Fatalf("the setup's shell is no leftover: %q %v", why, err)
	}
	st, reused, err := d.RestoreRecorded(ctx, StartOptions{Name: "z4", Dir: dir, Resume: "conv-1"}, claudePID)
	if err != nil || reused || st.Name != "z4-2" || st.Left != "z4" || !strings.Contains(st.Note, "used since") {
		t.Fatalf("restart = %+v reused %v err %v, want z4-2 leaving z4", st, reused, err)
	}
	if pid := strings.TrimSpace(run("display-message", "-p", "-t", pane, "#{pane_pid}")); pid != strconv.Itoa(shellPID) {
		t.Fatal("the owner's shell was replaced")
	}
}

func TestLeftNoteNeverNamesTheSessionLandedIn(t *testing.T) {
	if n, l, w := leftNote("z4", "note", "z4", "is busy"); n != "" || l != "" || w != "" {
		t.Errorf("landed in the left session: %q %q %q", n, l, w)
	}
	if n, l, w := leftNote("z4-2", "note", "z4", "is busy"); n != "note" || l != "z4" || w != "is busy" {
		t.Errorf("landed elsewhere: %q %q %q", n, l, w)
	}
}

// OnlyShell: false while the wrapper and its claude run in front of the
// shell, true once claude has quit and the wrapper ended.
func TestOnlyShellOnceTheWrappedAgentQuit(t *testing.T) {
	d, run := privateDesk(t)
	ctx := context.Background()
	pane, _, claudePID := wrappedAgentPane(t, d, run, "z4")
	if d.OnlyShell(ctx, pane) {
		t.Fatal("OnlyShell while the wrapped claude runs")
	}
	if err := syscall.Kill(claudePID, syscall.SIGTERM); err != nil { // as /exit: claude ends by itself
		t.Fatal(err)
	}
	for i := 0; i < 100 && !d.OnlyShell(ctx, pane); i++ {
		time.Sleep(50 * time.Millisecond)
	}
	if !d.OnlyShell(ctx, pane) {
		t.Fatalf("OnlyShell is false with only the shell left; screen:\n%s", run("capture-pane", "-p", "-t", pane))
	}
	if d.OnlyShell(ctx, "%999") {
		t.Error("OnlyShell on a pane that does not exist")
	}
}
