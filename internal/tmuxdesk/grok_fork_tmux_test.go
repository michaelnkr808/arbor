package tmuxdesk

import (
	"context"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const gkStand = `#!/bin/sh
if [ "$1" = --help ]; then
  echo '      --fork-session  Copy the resumed session'
  exit 0
fi
{ printf '%s\n' "$@"; echo end; } > "$GK_OUT/$$.args.tmp"
mv "$GK_OUT/$$.args.tmp" "$GK_OUT/$$.args"
case "$*" in *refuse*) echo 'a fork was refused' >&2; exit 1 ;; esac
sleep 30
`

func TestTwoGrokBuildBranchesAtOnceInARealTmuxLeaveTheOldAgentAlone(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux is not installed")
	}
	tmux, _ := exec.LookPath("tmux")
	socket := fmt.Sprintf("arbor-gkfork-%d", rand.Intn(1_000_000))
	bin, out, dir := t.TempDir(), t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "grok"), []byte(gkStand), 0o755); err != nil {
		t.Fatal(err)
	}
	idle, err := filepath.Abs(filepath.Join("testdata", "grok", "turn-finished.txt"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = exec.Command(tmux, "-L", socket, "kill-server").Run() })
	base := exec.Command(tmux, "-L", socket, "-f", "/dev/null", "new-session", "-d", "-x", "130", "-y", "42", "-P", "-F", "#{pane_id} #{pane_pid}", "-s", "old", "cat '"+idle+"'; exec sleep 60")
	base.Env = append(cleanEnv(), "TMUX=", "GK_OUT="+out)
	first, err := base.CombinedOutput()
	if err != nil {
		t.Fatalf("starting the server: %v %s", err, first)
	}
	pane, pid, _ := strings.Cut(strings.TrimSpace(string(first)), " ")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("GK_OUT", out)
	d := New()
	d.Socket, d.TmuxBin = socket, tmux
	d.Getenv = func(string) string { return "" }
	d.Timeout, d.StartTimeout = 10*time.Second, 10*time.Second
	waitFor(t, "the old agent's screen", 10*time.Second, func() bool {
		screen, err := d.CapturePaneByID(context.Background(), pane, 60)
		return err == nil && GrokNotIdle(screen) == ""
	})
	before, _ := d.CapturePaneByID(context.Background(), pane, 60)

	says := []string{"first way; it's \"quoted\" $HOME `id` #{pane_id};", "second way\nover two lines \\;", "refuse this one"}
	started := make([]Started, len(says))
	errs := make([]error, len(says))
	var wg sync.WaitGroup
	for i, say := range says {
		wg.Go(func() {
			started[i], errs[i] = d.StartRecorded(context.Background(), StartOptions{Program: "grok", Name: fmt.Sprintf("gb%d", i), Dir: dir, Fork: &ForkOptions{From: gkParent, Instruction: say, Pane: pane}})
		})
	}
	wg.Wait()
	for i, say := range says {
		if errs[i] != nil {
			t.Fatalf("%q: %v", say, errs[i])
		}
		want := strings.Join([]string{"--resume", gkParent, "--fork-session", "--", say, "end", ""}, "\n")
		path, got := filepath.Join(out, fmt.Sprintf("%d.args", started[i].PID)), ""
		waitFor(t, "the stand-in to run", 10*time.Second, func() bool {
			b, err := os.ReadFile(path)
			got = string(b)
			return err == nil
		})
		if got != want {
			t.Errorf("args %q, want %q", got, want)
		}
		if started[i].SessionID != "" {
			t.Errorf("branch %d got the id %q", i, started[i].SessionID)
		}
	}
	waitFor(t, "the refused copy to end", 10*time.Second, func() bool {
		return exec.Command(tmux, "-L", socket, "has-session", "-t", "=gb2").Run() != nil
	})
	now, err := exec.Command(tmux, "-L", socket, "display-message", "-p", "-t", pane, "#{pane_id} #{pane_pid}").Output()
	if err != nil || strings.TrimSpace(string(now)) != pane+" "+pid {
		t.Errorf("the old agent is %q (%v), was %s %s", now, err, pane, pid)
	}
	if after, _ := d.CapturePaneByID(context.Background(), pane, 60); after != before {
		t.Errorf("the old agent's screen changed:\n%s", after)
	}
	for i := range 2 {
		if err := exec.Command(tmux, "-L", socket, "has-session", "-t", fmt.Sprintf("=gb%d", i)).Run(); err != nil {
			t.Errorf("branch %d is gone: %v", i, err)
		}
	}
}
