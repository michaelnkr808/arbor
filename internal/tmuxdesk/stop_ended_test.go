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

func endedPaneDesk(t *testing.T, agent string, noteAfterDeath bool) (*Desk, func(args ...string) string) {
	t.Helper()
	realTmux, err := exec.LookPath("tmux")
	if err != nil {
		t.Fatal("tmux is not installed")
	}
	socket := fmt.Sprintf("arbor-ended-%d", rand.Intn(1_000_000))
	run := func(args ...string) string {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, realTmux, append([]string{"-L", socket, "-f", "/dev/null"}, args...)...)
		cmd.Env = append(cleanEnv(), "TMUX=", "TMUX_PANE=")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("tmux %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	run("new-session", "-d", "-s", "keeper", "sleep", "600")
	run("set-option", "-g", "remain-on-exit", "on")
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		list := exec.CommandContext(ctx, realTmux, "-L", socket, "-f", "/dev/null", "list-sessions", "-F", "#{session_name}")
		list.Env = append(cleanEnv(), "TMUX=", "TMUX_PANE=")
		names, _ := list.Output()
		for _, s := range strings.Fields(string(names)) {
			kill := exec.CommandContext(ctx, realTmux, "-L", socket, "-f", "/dev/null", "kill-session", "-t", "="+s)
			kill.Env = list.Env
			_ = kill.Run()
		}
		_ = os.Remove(filepath.Join("/tmp", fmt.Sprintf("tmux-%d", os.Getuid()), socket))
	})
	dir := t.TempDir()
	slow := filepath.Join(dir, "tmux")
	script := "#!/bin/sh\nexec " + realTmux + " \"$@\"\n"
	if noteAfterDeath {
		script = "#!/bin/sh\n" +
			"case \"$*\" in *set-option*@arbor-pid*)\n" +
			"  prev=; pane=; for a in \"$@\"; do [ \"$prev\" = -t ] && pane=$a; prev=$a; done\n" +
			"  i=0\n" +
			"  while [ \"$(" + realTmux + " -L " + socket + " display-message -p -t \"$pane\" '#{pane_dead}')\" != 1 ]; do\n" +
			"    i=$((i+1)); [ $i -gt 1200 ] && break; sleep 0.05\n" +
			"  done ;;\n" +
			"esac\nexec " + realTmux + " \"$@\"\n"
	}
	if err := os.WriteFile(slow, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	stand := filepath.Join(dir, "agent.sh")
	if err := os.WriteFile(stand, []byte("#!/bin/sh\n"+agent+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	d := New()
	d.TmuxBin, d.Socket, d.ClaudeBin = slow, socket, stand
	d.Getenv = func(string) string { return "" }
	return d, run
}

func endedPaneListed(run func(...string) string, pane string) bool {
	return strings.Contains("\n"+run("list-panes", "-a", "-F", "#{pane_id}"), "\n"+pane+"\n")
}

func endedPaneWaitDead(t *testing.T, run func(...string) string, pane string) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); strings.TrimSpace(run("display-message", "-p", "-t", pane, "#{pane_dead}")) != "1"; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("pane %s did not end", pane)
		}
	}
}

func TestAnAgentThatEndsBeforeItsNoteIsWrittenIsStillProved(t *testing.T) {
	d, run := endedPaneDesk(t, "exit 0", true)
	st, err := d.StartRecorded(context.Background(), StartOptions{Name: "quick", Dir: t.TempDir()})
	if err != nil || st.Pane == "" {
		t.Fatalf("start = %+v %v", st, err)
	}
	endedPaneWaitDead(t, run, st.Pane)
	got, err := d.StopEndedPane(context.Background(), st.Name, st.Pane, st.PID)
	if err != nil || got != Stopped || endedPaneListed(run, st.Pane) {
		t.Fatalf("stop = %v %v (note %q), want the ended pane closed", got, err, run("show-options", "-p", "-t", st.Pane, "-qv", pidOption))
	}
}

func TestStopEndedPaneNeedsTheNote(t *testing.T) {
	d, run := endedPaneDesk(t, "exit 0", false)
	st, err := d.StartRecorded(context.Background(), StartOptions{Name: "quick", Dir: t.TempDir()})
	if err != nil || st.Pane == "" {
		t.Fatalf("start = %+v %v", st, err)
	}
	endedPaneWaitDead(t, run, st.Pane)
	run("set-option", "-p", "-u", "-t", st.Pane, pidOption)
	got, err := d.StopEndedPane(context.Background(), st.Name, st.Pane, st.PID)
	if !errors.Is(err, ErrNotStartedHere) || got != 0 || !strings.Contains(err.Error(), "no record of Arbor's from the start") {
		t.Fatalf("stop = %v %v, want a refusal for the missing note", got, err)
	}
	if !endedPaneListed(run, st.Pane) {
		t.Fatal("the ended pane was closed without its note")
	}
}

func TestStopEndedPaneLeavesALivePane(t *testing.T) {
	d, run := endedPaneDesk(t, "exec sleep 600", false)
	st, err := d.StartRecorded(context.Background(), StartOptions{Name: "live", Dir: t.TempDir()})
	if err != nil || st.Pane == "" {
		t.Fatalf("start = %+v %v", st, err)
	}
	got, err := d.StopEndedPane(context.Background(), st.Name, st.Pane, st.PID)
	if !errors.Is(err, ErrNotStartedHere) || got != 0 || !strings.Contains(err.Error(), "runs a program again") {
		t.Fatalf("stop = %v %v, want a refusal for a live pane", got, err)
	}
	if !endedPaneListed(run, st.Pane) {
		t.Fatal("a live pane was closed")
	}
}
