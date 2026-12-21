package agentsview

import (
	"context"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func pausedKeen(t *testing.T, b *branchRig, server string) (dir string) {
	t.Helper()
	dir, _ = pausedKeenNode(t, b, server)
	return dir
}

func pausedKeenNode(t *testing.T, b *branchRig, server string) (dir string, n *tree.Node) {
	t.Helper()
	b.h.home = t.TempDir()
	dir = b.alpha.Path
	writeLines(t, filepath.Join(claudeSessionDir(b.h.home, dir), "conv.jsonl"), `{}`)
	b.s.SetOutsideOps(t.TempDir(), onlyArborRuns, nil)
	b.s.agents.startFn = nil
	n, err := b.h.tree.AddAgentNode(tree.RootID, "keen", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.AgentRuntime, n.Paused, n.ResumeID, n.ClaudeCwd = tree.RuntimeClaude, true, "conv", dir
	n.Process.TmuxSession, n.Process.TmuxPane, n.Process.TmuxPID, n.Process.ProcServer = "keen", "%3", 4242, server
	b.s.agents.restore.server, b.s.agents.restore.serverOK = "srv-now", true
	b.s.syncRoles()
	b.s.RefreshNameClaims()
	return dir, n
}

func TestWOnAPausedAgentUsesRsLeftoverRuleOnlyAfterTheServerChanged(t *testing.T) {
	for _, c := range []struct {
		server     string
		noLeftover bool
		oldPID     int
	}{
		{"srv-before", false, 4242},
		{"srv-now", true, 0},
		{"", true, 0},
	} {
		b := newBranchRig(t, tree.RuntimeClaude)
		dir := pausedKeen(t, b, c.server)
		var got []tmuxdesk.StartOptions
		var pids []int
		b.s.SetRestoreStart(func(_ context.Context, o tmuxdesk.StartOptions, oldPID int) (tmuxdesk.Started, bool, error) {
			got, pids = append(got, o), append(pids, oldPID)
			return tmuxdesk.Started{Name: o.Name, Pane: "%5", PID: 55}, false, nil
		})
		if _, _, err := b.s.ResumePaused(context.Background(), tree.RuntimeClaude, "conv", dir, "keen", false); err != nil {
			t.Fatal(err)
		}
		if len(got) != 1 || got[0].NoLeftover != c.noLeftover || pids[0] != c.oldPID {
			t.Errorf("paused on %q: starts %+v pids %v, want NoLeftover %v and old pid %d", c.server, got, pids, c.noLeftover, c.oldPID)
		}
	}
}

func TestWOnAPausedAgentThatLandsAsDashTwoLeavesItsReason(t *testing.T) {
	for server, want := range map[string]string{
		"":           "a tmux session named keen is already there, so Arbor left it alone",
		"srv-now":    "a tmux session named keen is already there; Arbor stopped keen itself",
		"srv-before": "a tmux session named keen is already there and isn't provably the empty shell a restart leaves",
	} {
		b := newBranchRig(t, tree.RuntimeClaude)
		dir := pausedKeen(t, b, server)
		b.s.SetRestoreStart(func(_ context.Context, o tmuxdesk.StartOptions, _ int) (tmuxdesk.Started, bool, error) {
			return tmuxdesk.Started{Name: o.Name + "-2", Pane: "%5", PID: 55}, false, nil
		})
		st, _, err := b.s.ResumePaused(context.Background(), tree.RuntimeClaude, "conv", dir, "keen", false)
		if err != nil || st.Name != "keen-2" {
			t.Fatalf("started %+v err %v", st, err)
		}
		why := b.s.StartNote("keen-2")
		if !strings.Contains(why, want) || (server == "" && why != want) {
			t.Errorf("paused on %q: StartNote = %q, want %q", server, why, want)
		}
	}
}

func wTmux(t *testing.T) (bin, socket string, run func(...string) string) {
	t.Helper()
	bin, err := exec.LookPath("tmux")
	if err != nil {
		t.Fatal("tmux is not installed")
	}
	socket = fmt.Sprintf("arbor-w-left-%d", rand.Intn(1_000_000))
	run = func(args ...string) string {
		t.Helper()
		cmd := exec.Command(bin, append([]string{"-L", socket, "-f", "/dev/null"}, args...)...)
		for _, kv := range os.Environ() {
			if name, _, _ := strings.Cut(kv, "="); name != "TMUX" && name != "TMUX_PANE" {
				cmd.Env = append(cmd.Env, kv)
			}
		}
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("tmux %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	run("new-session", "-d", "-s", "keeper", "sleep", "600")
	t.Cleanup(func() {
		for _, s := range strings.Fields(run("list-sessions", "-F", "#{session_name}")) {
			_ = exec.Command(bin, "-L", socket, "kill-session", "-t", "="+s).Run()
		}
	})
	run("set-option", "-g", "default-shell", "/bin/sh")
	run("set-environment", "-g", "ENV", "")
	return bin, socket, run
}

func wBareShell(t *testing.T, run func(...string) string, name, dir string) (pane, pid string) {
	t.Helper()
	run("new-session", "-d", "-s", name, "-c", dir)
	quiet := 0
	for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline) && quiet < 2; {
		out := run("list-panes", "-t", "="+name, "-F", "#{pane_id} #{pane_pid} #{pane_current_command}")
		f := strings.Fields(out)
		if len(f) == 3 && (f[2] == "sh" || f[2] == "bash") {
			pane, pid = f[0], f[1]
			ps, _ := exec.Command("ps", "-A", "-o", "ppid=").Output()
			if strings.Contains(" "+strings.Join(strings.Fields(string(ps)), " ")+" ", " "+pid+" ") {
				quiet = 0
			} else {
				quiet++
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	if quiet < 2 {
		t.Fatalf("the shell of %s never settled", name)
	}
	return pane, pid
}

func wRealDesk(t *testing.T, b *branchRig, bin, socket string) {
	t.Helper()
	stand := filepath.Join(t.TempDir(), "claude")
	if err := os.WriteFile(stand, []byte("#!/bin/sh\nexec sleep 600\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	d := tmuxdesk.New()
	d.TmuxBin, d.Socket, d.ClaudeBin = bin, socket, stand
	d.Getenv = func(string) string { return "" }
	b.s.EnableDesk(d)
	b.s.agents.restore.fn = nil
}

func TestWAfterATmuxRestartTakesTheLeftoverShellLikeR(t *testing.T) {
	bin, socket, run := wTmux(t)
	b := newBranchRig(t, tree.RuntimeClaude)
	dir := pausedKeen(t, b, "srv-before")
	wRealDesk(t, b, bin, socket)
	pane, _ := wBareShell(t, run, "keen", dir)
	st, _, err := b.s.ResumePaused(context.Background(), tree.RuntimeClaude, "conv", dir, "keen", false)
	if err != nil {
		t.Fatal(err)
	}
	if st.Name != "keen" || st.Pane != pane {
		t.Errorf("resumed as %+v, want keen in the leftover pane %s", st, pane)
	}
	if got := run("list-sessions", "-F", "#{session_name}"); strings.Contains(got, "keen-2") {
		t.Errorf("sessions %q: a keen-2 was started beside the shell", got)
	}
}

func TestWOnTheSameServerLeavesTheShellAndSaysDashTwo(t *testing.T) {
	bin, socket, run := wTmux(t)
	b := newBranchRig(t, tree.RuntimeClaude)
	dir := pausedKeen(t, b, "srv-now")
	wRealDesk(t, b, bin, socket)
	pane, pid := wBareShell(t, run, "keen", dir)
	st, _, err := b.s.ResumePaused(context.Background(), tree.RuntimeClaude, "conv", dir, "keen", false)
	if err != nil {
		t.Fatal(err)
	}
	if st.Name != "keen-2" || st.Pane == pane {
		t.Errorf("resumed as %+v, want keen-2 in a pane of its own", st)
	}
	if got := run("display-message", "-p", "-t", pane, "#{pane_pid}"); got != pid {
		t.Errorf("the shell %s runs %s now, want its own %s", pane, got, pid)
	}
	if why := b.s.StartNote("keen-2"); !strings.Contains(why, "a tmux session named keen is already there") {
		t.Errorf("StartNote = %q", why)
	}
}

func wStartOptions(t *testing.T, b *branchRig, dir string, resume func(context.Context) error) tmuxdesk.StartOptions {
	t.Helper()
	var got []tmuxdesk.StartOptions
	b.s.SetRestoreStart(func(_ context.Context, o tmuxdesk.StartOptions, _ int) (tmuxdesk.Started, bool, error) {
		got = append(got, o)
		return tmuxdesk.Started{Name: o.Name, Pane: "%5", PID: 55}, false, nil
	})
	if err := resume(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("%d starts, want 1", len(got))
	}
	return got[0]
}

func wPaused(b *branchRig, dir string) func(context.Context) error {
	return func(ctx context.Context) error {
		_, _, err := b.s.ResumePaused(ctx, tree.RuntimeClaude, "conv", dir, "keen", false)
		return err
	}
}

func TestWKeepsOffTheShellWhenTmuxDoesNotSayWhichServerRuns(t *testing.T) {
	b := newBranchRig(t, tree.RuntimeClaude)
	dir := pausedKeen(t, b, "srv-before")
	b.s.agents.restore.serverOK = false
	b.s.syncRoles()
	if o := wStartOptions(t, b, dir, wPaused(b, dir)); !o.NoLeftover {
		t.Error("w took over a shell under its name while tmux did not say which server runs")
	}
}

func TestWKeepsOffTheShellWhenTwoRecordsShareTheName(t *testing.T) {
	b := newBranchRig(t, tree.RuntimeClaude)
	dir := pausedKeen(t, b, "srv-before")
	two, err := b.h.tree.AddAgentNode(tree.RootID, "keen too", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	two.AgentRuntime, two.Paused, two.ResumeID = tree.RuntimeClaude, true, "conv-2"
	two.Process.TmuxSession, two.Process.TmuxPID, two.Process.ProcServer = "keen", 4343, "srv-before"
	b.s.syncRoles()
	b.s.RefreshNameClaims()
	if o := wStartOptions(t, b, dir, wPaused(b, dir)); !o.NoLeftover {
		t.Error("w took over a shell under a name two records share")
	}
}

func TestRestartAndAdoptedResumeStayOutOfWsRule(t *testing.T) {
	b := newBranchRig(t, tree.RuntimeClaude)
	dir := pausedKeen(t, b, "srv-before")
	o := wStartOptions(t, b, dir, func(ctx context.Context) error {
		_, err := b.s.ResumeAgent(ctx, tree.RuntimeClaude, "conv", dir, "keen", false)
		return err
	})
	if !o.NoLeftover {
		t.Error(":restart or an adopted agent's resume (ResumeAgent) took over a shell under its name")
	}
}

func TestWUsesTheServerOnlyOfAPausedRecord(t *testing.T) {
	b := newBranchRig(t, tree.RuntimeClaude)
	dir, n := pausedKeenNode(t, b, "srv-before")
	n.Paused = false
	b.s.syncRoles()
	b.s.RefreshNameClaims()
	if o := wStartOptions(t, b, dir, wPaused(b, dir)); !o.NoLeftover {
		t.Error("a record that is not paused let w take over a shell under its name")
	}
}
