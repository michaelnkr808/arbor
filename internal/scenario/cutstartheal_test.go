package scenario

import (
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestAStartCutOffByACrashRunsAgainInTheNextWindow(t *testing.T) {
	d, one := open(t)
	name, old := ready(d, one)
	act(d, one, name, "w", "the pause question", func(s string) bool { return strings.Contains(s, "Pause "+name+"?") })
	confirm(d, one, "Pause "+name+"?")
	waitRow(d, one, name, "paused")
	arbor := 0
	for _, p := range d.Panes() {
		if p.ID == one {
			arbor = p.PID
		}
	}
	before := map[int]bool{}
	for _, p := range d.Panes() {
		before[p.PID] = true
	}
	selectRow(d, one, name)
	d.Keys(one, "w")
	started := 0
	for deadline := time.Now().Add(Timeout); started == 0 && time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		for _, p := range d.Panes() {
			if !before[p.PID] && p.PID > 1 && strings.HasPrefix(p.Session, name) {
				started = p.PID
			}
		}
	}
	if started == 0 {
		t.Fatalf("no new tmux pane for %s\n%s", name, d.Dump())
	}
	_ = syscall.Kill(arbor, syscall.SIGKILL)
	d.Wait(name+" to start again", Timeout, func() bool {
		a, _, ok := agentIn(d, name)
		return ok && a.PID == started && a.PID != old.PID && a.SessionID == old.SessionID
	})

	two := d.StartArbor("again")
	toList(d, two)
	waitRow(d, two, name, "idle")
	d.Wait(name+" to run again in the log", Timeout, func() bool {
		return strings.Contains(d.dayLog(80), "Agent \""+name+"\" runs again: Arbor quit while it was bringing it back")
	})
	time.Sleep(4 * time.Second)
	if s := d.Screen(two); rowsNamed(s, name) != 1 || strings.Contains(rowOf(s, name), "paused") {
		t.Fatalf("want one running row of %s\n%s", name, d.Dump())
	}
	if saved := strings.Count(d.savedRecords(), "title="+name+" "); saved != 1 {
		t.Errorf("%d saved records of %s, want 1\n%s", saved, name, d.Dump())
	}
	act(d, two, name, "w", "the pause question", func(s string) bool { return strings.Contains(s, "Pause "+name+"?") })
	d.Keys(two, "n")
	noCopies(d, name)
}

func rowsNamed(screen, name string) int {
	rows := 0
	for _, l := range strings.Split(screen, "\n") {
		left, _, _ := strings.Cut(l, "││")
		if strings.HasPrefix(strings.TrimSpace(left), "│") && strings.Contains(left, " "+name+" ") {
			rows++
		}
	}
	return rows
}
