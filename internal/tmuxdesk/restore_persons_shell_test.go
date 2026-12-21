package tmuxdesk

import (
	"context"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func personsShell(t *testing.T, run func(...string) string, target, dir string) (pane, pid string) {
	t.Helper()
	out := strings.TrimSpace(run("split-window", "-d", "-t", target, "-c", dir, "-P", "-F", "#{pane_id} #{pane_pid}"))
	pane, pid, _ = strings.Cut(out, " ")
	for i := 0; i < 50; i++ {
		cmd := strings.TrimSpace(run("display-message", "-p", "-t", pane, "#{pane_current_command}"))
		if cmd == "sh" || cmd == "bash" {
			waitShellSettled(t, run, pane)
			return pane, pid
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("the person's shell in %s never started", target)
	return "", ""
}

func endByItself(t *testing.T, run func(...string) string, st Started) {
	t.Helper()
	if err := syscall.Kill(st.PID, syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 100; i++ {
		if !strings.Contains(" "+strings.Join(strings.Fields(run("list-panes", "-a", "-F", "#{pane_id}")), " ")+" ", " "+st.Pane+" ") {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("the agent's pane %s did not end", st.Pane)
}

func noHomeLeftover(t *testing.T) {
	home := leftoverHome
	leftoverHome = func() string { return "" }
	t.Cleanup(func() { leftoverHome = home })
}

func plainShells(run func(...string) string) {
	run("set-option", "-g", "default-shell", "/bin/sh")
	run("set-environment", "-g", "ENV", "")
}

func shellUntouched(t *testing.T, run func(...string) string, pane, pid string) bool {
	t.Helper()
	return strings.TrimSpace(run("display-message", "-p", "-t", pane, "#{pane_pid} #{pane_start_command}")) == pid
}

func TestRNeverTakesThePersonsLoneShellAfterTheAgentEndedByItself(t *testing.T) {
	noHomeLeftover(t)
	d, run := privateDesk(t)
	plainShells(run)
	ctx := context.Background()
	dir := t.TempDir()
	st, err := d.StartRecorded(ctx, StartOptions{Name: "exp", Dir: dir, ProjectID: "proj-1"})
	if err != nil {
		t.Fatal(err)
	}
	shell, shellPID := personsShell(t, run, "=exp:", dir)
	endByItself(t, run, st)
	again, reused, err := d.RestoreRecorded(ctx, StartOptions{Name: "exp", Dir: dir, ProjectID: "proj-1", Resume: "conv-1"}, st.PID)
	if err != nil {
		t.Fatal(err)
	}
	if reused || again.Name != "exp-2" || again.Pane == shell {
		t.Errorf("came back as %+v (reused %v), want exp-2 in a pane of its own", again, reused)
	}
	if !shellUntouched(t, run, shell, shellPID) {
		t.Errorf("the person's shell %s no longer runs its own process %s with no program", shell, shellPID)
	}
}

func TestStartsThatNeverTookThePersonsShellStillDoNot(t *testing.T) {
	noHomeLeftover(t)
	cases := map[string]struct {
		opts   StartOptions
		beside bool
	}{
		"R beside another pane of the person's":           {StartOptions{Name: "exp", ProjectID: "proj-1", Resume: "conv-1"}, true},
		"w on a paused agent or :restart, the lone shell": {StartOptions{Name: "exp", ProjectID: "proj-1", Resume: "conv-1", NoLeftover: true}, false},
		"w on a paused agent or :restart, beside a pane":  {StartOptions{Name: "exp", ProjectID: "proj-1", Resume: "conv-1", NoLeftover: true}, true},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			d, run := privateDesk(t)
			plainShells(run)
			ctx := context.Background()
			dir := t.TempDir()
			st, err := d.StartRecorded(ctx, StartOptions{Name: "exp", Dir: dir, ProjectID: "proj-1"})
			if err != nil {
				t.Fatal(err)
			}
			shell, shellPID := personsShell(t, run, "=exp:", dir)
			if c.beside {
				run("new-window", "-d", "-t", "=exp:", "sleep", "600")
			}
			endByItself(t, run, st)
			o := c.opts
			o.Dir = dir
			again, reused, err := d.RestoreRecorded(ctx, o, st.PID)
			if err != nil {
				t.Fatal(err)
			}
			if reused || again.Name != "exp-2" || again.Pane == shell {
				t.Errorf("came back as %+v (reused %v), want exp-2 in a pane of its own", again, reused)
			}
			if !shellUntouched(t, run, shell, shellPID) {
				t.Errorf("the person's shell %s no longer runs its own process %s with no program", shell, shellPID)
			}
		})
	}
}

func TestARestoredSessionWithoutArborsOptionsIsStillReused(t *testing.T) {
	noHomeLeftover(t)
	d, run := privateDesk(t)
	plainShells(run)
	ctx := context.Background()
	dir := t.TempDir()
	pane := bareShellSession(t, run, "exp", dir)
	again, reused, err := d.RestoreRecorded(ctx, StartOptions{Name: "exp", Dir: dir, ProjectID: "proj-1", Resume: "conv-1"}, 4242)
	if err != nil || !reused || again.Name != "exp" || again.Pane != pane {
		t.Fatalf("restore = %+v reused %v err %v, want the agent back in %s", again, reused, err, pane)
	}
	if got := projectMark(run, "exp"); got != "proj-1" {
		t.Errorf("project mark = %q, want proj-1", got)
	}
}

type laterStart struct {
	name   string
	reused bool
	kept   bool
}

func laterStartOf(t *testing.T, tag string, withShell bool, flow string) laterStart {
	t.Helper()
	d, run := privateDesk(t)
	plainShells(run)
	ctx := context.Background()
	dir := t.TempDir()
	ran := bareShellSession(t, run, "exp", dir)
	st, reused, err := d.RestoreRecorded(ctx, StartOptions{Name: "exp", Dir: dir, Resume: "conv-1", ProjectID: tag}, 0)
	if err != nil || !reused || st.Pane != ran {
		t.Fatalf("the restart into the shell it ran from: %+v reused %v err %v", st, reused, err)
	}
	shell, shellPID := "", ""
	if withShell {
		shell, shellPID = personsShell(t, run, "=exp:", dir)
	}
	o := StartOptions{Name: "exp", Dir: dir, Resume: "conv-1", ProjectID: "proj-1"}
	old := st.PID
	switch flow {
	case "R":
		endByItself(t, run, st)
	default:
		if out, err := d.StopStarted(ctx, "exp", st.Pane, st.PID); err != nil || out != Stopped {
			t.Fatalf("stop = %v %v", out, err)
		}
		if flow == ":restart" {
			o.NoLeftover = true
		} else {
			old = 0
		}
	}
	again, reused, err := d.RestoreRecorded(ctx, o, old)
	if err != nil {
		t.Fatal(err)
	}
	return laterStart{name: again.Name, reused: reused, kept: !withShell || shellUntouched(t, run, shell, shellPID)}
}

func TestLaterStartsOfAnAgentRestartedIntoTheShellItRanFrom(t *testing.T) {
	noHomeLeftover(t)
	for _, flow := range []string{":restart", ":close", "R"} {
		for _, withShell := range []bool{false, true} {
			t.Run(flow+" person's shell "+strconv.FormatBool(withShell), func(t *testing.T) {
				before := laterStartOf(t, "", withShell, flow)
				after := laterStartOf(t, "proj-1", withShell, flow)
				want := laterStart{name: "exp", kept: true}
				if withShell {
					want.name = "exp-2"
				}
				if after != want {
					t.Errorf("with the project tag: %+v, want %+v", after, want)
				}
				if flow == "R" && withShell {
					t.Logf("without the project tag: %+v", before)
					return
				}
				if before != after {
					t.Errorf("without the project tag %+v, with it %+v: the tag changed a start", before, after)
				}
			})
		}
	}
}

func TestCheckLeftoverRefusesASessionArborStartedAnAgentIn(t *testing.T) {
	f := cleanShell(t.TempDir())
	f.AgentSession = true
	if lp, why := CheckLeftover(f); why == "" {
		t.Errorf("took %+v in a session Arbor started an agent in", lp)
	}
}

func TestAgentSessionOptions(t *testing.T) {
	for out, want := range map[string]bool{
		"":                                 false,
		"status off\n":                     false,
		"@arbor-desk 1\n":                  false,
		"@arbor-status-prev on\n":          false,
		"@arbor-project proj-1\n":          true,
		"status off\n@arbor-flags \"x\"\n": true,
		"@arbor-left %4\n":                 true,
		"@arbor-projects x\n":              false,
	} {
		if got := agentSession(out); got != want {
			t.Errorf("agentSession(%q) = %v, want %v", out, got, want)
		}
	}
}
