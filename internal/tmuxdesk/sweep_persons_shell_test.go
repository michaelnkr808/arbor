package tmuxdesk

import (
	"context"
	"strings"
	"syscall"
	"testing"
	"time"
)

func sweepKnownAgent(name, dir string, pid int) SweepKnown {
	return SweepKnown{Agents: map[string][]KnownAgent{name: {{Dir: dir, PID: pid}}}, Complete: true}
}

func offeredWithWhy(t *testing.T, d *Desk, known SweepKnown, name, why string) {
	t.Helper()
	var it SweepItem
	waitFor(t, ":sweep to offer "+name, 5*time.Second, func() bool {
		items, err := d.SweepList(context.Background(), known, nil, time.Now().Add(time.Hour))
		ok := false
		if err == nil {
			it, ok = itemNamed(items, name)
		}
		return ok
	})
	if it.Auto || !strings.Contains(it.Why, why) {
		t.Errorf("%s = %+v, want offered by :sweep because %q", name, it, why)
	}
}

func endedAgentPane(t *testing.T, d *Desk, run func(...string) string, name, dir string) Started {
	t.Helper()
	run("set-option", "-g", "remain-on-exit", "on")
	st, err := d.StartRecorded(context.Background(), StartOptions{Name: name, Dir: dir, ProjectID: "proj-1"})
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Kill(st.PID, syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the agent's pane to end", 5*time.Second, func() bool {
		return strings.TrimSpace(run("display-message", "-p", "-t", st.Pane, "#{pane_dead}")) == "1"
	})
	return st
}

func TestSweepAutoLeavesThePersonsShellInAnEndedAgentsSession(t *testing.T) {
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
	known := sweepKnownAgent("exp", dir, st.PID)
	closed, _, err := d.SweepAuto(ctx, known, nil, time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(closed) != 0 || !hasSessionNamed(run, "exp") || !shellUntouched(t, run, shell, shellPID) {
		t.Fatalf("the automatic sweep closed %v; the person's shell %s must stay", closed, shell)
	}
	offeredWithWhy(t, d, known, "exp", "never closed by itself")
}

func TestSweepAutoLeavesAShellUnderAnAgentsNameAfterAServerRestart(t *testing.T) {
	noHomeLeftover(t)
	ctx := context.Background()
	dir := t.TempDir()
	before, runBefore := privateDesk(t)
	plainShells(runBefore)
	st, err := before.StartRecorded(ctx, StartOptions{Name: "exp", Dir: dir, ProjectID: "proj-1"})
	if err != nil {
		t.Fatal(err)
	}
	runBefore("kill-session", "-t", "=exp")
	d, run := privateDesk(t)
	plainShells(run)
	shell := bareShellSession(t, run, "exp", dir)
	shellPID := strings.TrimSpace(run("display-message", "-p", "-t", shell, "#{pane_pid}"))
	known := sweepKnownAgent("exp", dir, st.PID)
	closed, _, err := d.SweepAuto(ctx, known, nil, time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(closed) != 0 || !hasSessionNamed(run, "exp") || !shellUntouched(t, run, shell, shellPID) {
		t.Fatalf("the automatic sweep closed %v; the shell %s with no marks must stay", closed, shell)
	}
	offeredWithWhy(t, d, known, "exp", "never closed by itself")
}

func TestSweepAutoLeavesADeadPaneWithoutArborsStartNote(t *testing.T) {
	noHomeLeftover(t)
	d, run := privateDesk(t)
	plainShells(run)
	ctx := context.Background()
	dir := t.TempDir()
	st := endedAgentPane(t, d, run, "agent", dir)
	run("new-session", "-d", "-s", "exp", "-c", dir, "sh", "-c", "exit 0")
	waitFor(t, "the person's pane to end", 5*time.Second, func() bool {
		return strings.TrimSpace(run("list-panes", "-t", "=exp", "-F", "#{pane_dead}")) == "1"
	})
	known := sweepKnownAgent("exp", dir, st.PID)
	closed, _, err := d.SweepAuto(ctx, known, nil, time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(closed) != 0 || !hasSessionNamed(run, "exp") {
		t.Fatalf("the automatic sweep closed %v; a dead pane Arbor did not start must stay", closed)
	}
	offeredWithWhy(t, d, known, "exp", "no start note")
}

func TestSweepAutoStillClosesTheEndedPaneOfAnAgentArborStarted(t *testing.T) {
	noHomeLeftover(t)
	d, run := privateDesk(t)
	plainShells(run)
	dir := t.TempDir()
	st := endedAgentPane(t, d, run, "exp", dir)
	closed, _, err := d.SweepAuto(context.Background(), sweepKnownAgent("exp", dir, st.PID), nil, time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(closed) != 1 || closed[0] != "exp" || hasSessionNamed(run, "exp") {
		t.Errorf("closed %v, want the ended agent's session exp closed", closed)
	}
}

func TestSweepAutoLeavesAnEndedPaneOfAnotherAgentsStart(t *testing.T) {
	noHomeLeftover(t)
	d, run := privateDesk(t)
	plainShells(run)
	dir := t.TempDir()
	st := endedAgentPane(t, d, run, "exp", dir)
	closed, _, err := d.SweepAuto(context.Background(), sweepKnownAgent("exp", dir, st.PID+1), nil, time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(closed) != 0 || !hasSessionNamed(run, "exp") {
		t.Errorf("closed %v; a pane whose note names another process must stay", closed)
	}
}

func TestSweepCloseChecksTheStartNoteAgainAtTheKill(t *testing.T) {
	noHomeLeftover(t)
	d, run := privateDesk(t)
	plainShells(run)
	ctx := context.Background()
	dir := t.TempDir()
	st := endedAgentPane(t, d, run, "exp", dir)
	items, err := d.sweepList(ctx, sweepKnownAgent("exp", dir, st.PID), nil, time.Now().Add(time.Hour), 0)
	if err != nil {
		t.Fatal(err)
	}
	it, ok := itemNamed(items, "exp")
	if !ok || !it.Auto {
		t.Fatalf("exp = %+v %v, want closed by itself", it, ok)
	}
	run("set-option", "-p", "-u", "-t", st.Pane, pidOption)
	if closed, err := d.SweepClose(ctx, it); err != nil || closed || !hasSessionNamed(run, "exp") {
		t.Fatalf("close after the note went = %v %v, want left alone", closed, err)
	}
}

func TestSweepAutoLeavesAnAgentArborStartedThatStillRuns(t *testing.T) {
	noHomeLeftover(t)
	d, run := privateDesk(t)
	plainShells(run)
	ctx := context.Background()
	dir := t.TempDir()
	st, err := d.StartRecorded(ctx, StartOptions{Name: "exp", Dir: dir, ProjectID: "proj-1"})
	if err != nil {
		t.Fatal(err)
	}
	closed, items, err := d.SweepAuto(ctx, sweepKnownAgent("exp", dir, st.PID), nil, time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if _, listed := itemNamed(items, "exp"); len(closed) != 0 || listed || !hasSessionNamed(run, "exp") {
		t.Errorf("closed %v, listed %v: a running agent's session was touched", closed, listed)
	}
}

func TestPlanSweepClosesOnlyProvenDeadPanes(t *testing.T) {
	dir := t.TempDir()
	shell := sweepFacts(sweepLine("$1", "agent-a", dir, "%3", "500"))
	shell.Proven = map[string]int{"$1": 500}
	if it := onlyItem(t, PlanSweep(shell, knownAt(dir, "agent-a"))); it.Auto {
		t.Errorf("an idle shell closed by itself: %+v", it)
	}
	line := strings.Replace(sweepLine("$1", "agent-a", dir, "%3", "500"), "\t0\t%3", "\t1\t%3", 1)
	dead := sweepFacts(line)
	if it := onlyItem(t, PlanSweep(dead, knownAt(dir, "agent-a"))); it.Auto || it.proven != 0 {
		t.Errorf("unproven dead panes closed by itself: %+v", it)
	}
	dead.Proven = map[string]int{"$1": 500}
	if it := onlyItem(t, PlanSweep(dead, knownAt(dir, "agent-a"))); !it.Auto || it.proven != 500 {
		t.Errorf("proven dead panes: %+v", it)
	}
}

func TestSweepAutoWaitsTheQuietTimeBeforeClosingAProvenEndedPane(t *testing.T) {
	noHomeLeftover(t)
	d, run := privateDesk(t)
	plainShells(run)
	ctx := context.Background()
	dir := t.TempDir()
	st := endedAgentPane(t, d, run, "exp", dir)
	known := sweepKnownAgent("exp", dir, st.PID)
	closed, items, err := d.SweepAuto(ctx, known, nil, time.Now().Add(SweepQuiet-time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	it, listed := itemNamed(items, "exp")
	if len(closed) != 0 || !hasSessionNamed(run, "exp") || !listed || it.Auto || !strings.Contains(it.Why, "quiet for under") {
		t.Fatalf("closed %v, exp = %+v %v: a proven ended pane quiet for under %v was not only offered", closed, it, listed, SweepQuiet)
	}
	closed, _, err = d.SweepAuto(ctx, known, nil, time.Now().Add(SweepQuiet+time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if len(closed) != 1 || closed[0] != "exp" || hasSessionNamed(run, "exp") {
		t.Errorf("closed %v, want exp closed once quiet for %v", closed, SweepQuiet)
	}
}
