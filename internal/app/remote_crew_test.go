package app

import (
	"fmt"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/machines"
	"github.com/michaelnkr808/arbor/internal/ui"
)

// A remote lead's workers, folded on this computer (agentsview
// foldRemoteCrews): one workers line under the lead, closed by default; the
// live workers while it is open, the finished ones behind "N finished".

const (
	bossLine     = "remotefold:workers:remote:studio:claude:boss"
	bossFinished = "remotefold:finished:remote:studio:claude:boss"
)

// crewRows is studio's list with a lead, boss, whose workers come as every
// far side sends them: laid out open, finished ones included, no lines.
func crewRows(project string) []machines.Row {
	return []machines.Row{
		{ID: "head:p1", Project: project, Heading: true, Header: true, Name: "This project: " + project, ShortName: project},
		{ID: "claude:boss", Project: project, Runtime: "claude", Pane: "%410", Name: "boss", State: "needs you (asker blocked)", Warn: true},
		{ID: "worker:boss/w1", Project: project, CrewWorker: true, Pane: "%410", Indent: "  ↳ ", Name: "asker", State: "BLOCKED", Warn: true},
		{ID: "worker:boss/w2", Project: project, CrewWorker: true, Pane: "%410", Indent: "  ↳ ", Name: "runner", State: "running"},
		{ID: "worker:boss/w3", Project: project, CrewWorker: true, Pane: "%410", Indent: "  ↳ ", Name: "doner", State: "DONE"},
		{ID: "worker:boss/w4", Project: project, CrewWorker: true, Pane: "%410", Indent: "    ↳ ", Name: "ender", State: "finished"},
		{ID: "claude:solo", Project: project, Runtime: "claude", Pane: "%411", Name: "solo", State: "idle"},
	}
}

// crewScene is the guard scene with studio sending crewRows.
func crewScene(t *testing.T, vim bool) *guardScene {
	t.Helper()
	g := newGuardScene(t, vim)
	withStatuses(g.m, connectedTo("studio", crewRows(g.a.Name)...))
	g.m.Update(windowSize(140, 50))
	g.m.View()
	return g
}

// studioDrawn is what the list draws after studio's heading, one name per
// line (pinned copies left out).
func studioDrawn(m *Model) string {
	var out []string
	in := false
	for _, l := range m.oneLines() {
		if l.pinned {
			continue
		}
		if l.row.Kind == ui.OneProject {
			in = l.row.Name == "studio"
		}
		if in && l.row.Kind != ui.OneProject {
			out = append(out, strings.TrimSpace(l.row.Fold+" "+l.row.Name))
		}
	}
	return strings.Join(out, "|")
}

func TestARemoteLeadsWorkersAreFoldedByDefault(t *testing.T) {
	g := crewScene(t, false)
	m := g.m
	if got, want := studioDrawn(m), g.a.Name+"|boss|▸ 2 workers · 1 needs you|solo"; got != want {
		t.Fatalf("studio is drawn as\n%q\nwant\n%q", got, want)
	}
	// The heading counts the agents as sent (workers are not agents), and
	// boss needs you.
	for _, r := range m.agents.AgentRows() {
		if r.Key == "head:machine:studio" && r.Summary != "2 agents · 1 needs you" {
			t.Errorf("studio's heading says %q", r.Summary)
		}
	}
	reached := false
	for i := 0; i < 8 && !reached; i++ {
		press(m, "W")
		row, _ := m.agents.CursorRow()
		reached = row.Key == "remote:studio:claude:boss"
	}
	if !reached {
		t.Error("W never reached boss")
	}
	// Only finished workers: the line says so.
	rows := crewRows(g.a.Name)
	rows = append(rows[:2], rows[4:]...)
	withStatuses(m, connectedTo("studio", rows...))
	m.Update(windowSize(140, 50))
	if got := studioDrawn(m); !strings.Contains(got, "|▸ 2 workers · all finished|") {
		t.Errorf("only finished workers: %q", got)
	}
}

// Enter and Space on the line open and close it, za zo zc too, with vim mode
// on and off; nothing is opened, swapped, written or run in tmux.
func TestOpeningAndClosingARemoteWorkersLine(t *testing.T) {
	for _, vim := range []bool{true, false} {
		for _, keys := range [][]string{{"enter"}, {" "}, {"z", "a"}} {
			g := crewScene(t, vim)
			m := g.m
			where := fmt.Sprintf("vim %v, %q", vim, keys)
			tmux, side, wrote, _ := g.pressOn(t, bossLine, keys...)
			open := g.a.Name + "|boss|▾ 2 workers · 1 needs you|asker|runner|▸ 2 finished|solo"
			if got := studioDrawn(m); got != open {
				t.Errorf("%s: open:\n%q\nwant\n%q", where, got, open)
			}
			if len(tmux) > 0 || len(side) > 0 || wrote || len(g.viewers.specs) > 0 || m.notice == refusal {
				t.Errorf("%s: tmux %q, swaps %q, wrote %v, viewers %d, notice %q", where, tmux, side, wrote, len(g.viewers.specs), m.notice)
			}
			if row, _ := m.agents.CursorRow(); row.Key != bossLine {
				t.Errorf("%s: the cursor went to %q", where, row.Key)
			}
			// The finished line, then close both.
			g.pressOn(t, bossFinished, keys...)
			if got := studioDrawn(m); got != g.a.Name+"|boss|▾ 2 workers · 1 needs you|asker|runner|▾ 2 finished|doner|ender|solo" {
				t.Errorf("%s: finished open: %q", where, got)
			}
			tmux, side, wrote, _ = g.pressOn(t, bossLine, keys...)
			if got := studioDrawn(m); got != g.a.Name+"|boss|▸ 2 workers · 1 needs you|solo" {
				t.Errorf("%s: closed again: %q", where, got)
			}
			if len(tmux) > 0 || len(side) > 0 || wrote || len(g.viewers.specs) > 0 {
				t.Errorf("%s: closing did something: %q %q %v", where, tmux, side, wrote)
			}
		}
	}
	// zo opens and zc closes, whatever the state.
	g := crewScene(t, false)
	g.pressOn(t, bossLine, "z", "o")
	g.pressOn(t, bossLine, "z", "o")
	if !strings.Contains(studioDrawn(g.m), "▾ 2 workers") {
		t.Errorf("zo twice: %q", studioDrawn(g.m))
	}
	g.pressOn(t, bossLine, "z", "c")
	if !strings.Contains(studioDrawn(g.m), "▸ 2 workers") {
		t.Errorf("zc: %q", studioDrawn(g.m))
	}
}

// The fold is this computer's: it stays through new reports and while studio
// is not connected, and it is per lead.
func TestARemoteFoldOutlivesAReport(t *testing.T) {
	g := crewScene(t, false)
	m := g.m
	g.pressOn(t, bossLine, "enter")
	withStatuses(m, connectedTo("studio", crewRows(g.a.Name)...)) // the next report
	m.Update(windowSize(140, 50))
	if !strings.Contains(studioDrawn(m), "▾ 2 workers") {
		t.Fatalf("a new report closed the line: %q", studioDrawn(m))
	}
	st := connectedTo("studio", crewRows(g.a.Name)...)
	st.Phase = machines.Stale
	withStatuses(m, st)
	m.Update(windowSize(140, 50))
	if !strings.Contains(studioDrawn(m), "▾ 2 workers") {
		t.Errorf("a stale studio closed the line: %q", studioDrawn(m))
	}
}

// The workers line passes the guard only to fold: every other key of the
// key table is refused there, does nothing and names no pane.
func TestTheGuardOnARemoteWorkersLine(t *testing.T) {
	for _, vim := range []bool{true, false} {
		g := crewScene(t, vim)
		allowed := func(key string) bool { return guardAllowed[key] || vim && guardVimAllowed[key] }
		for _, key := range everyTableKey() {
			if allowed(key) {
				continue
			}
			tmux, side, wrote, quit := g.pressOn(t, bossLine, key)
			where := fmt.Sprintf("vim %v, %q on the workers line", vim, key)
			if len(tmux) > 0 || len(side) > 0 || wrote || quit || g.m.notice != refusal {
				t.Errorf("%s: tmux %q, swaps %q, wrote %v, quit %v, notice %q", where, tmux, side, wrote, quit, g.m.notice)
			}
		}
		// Enter on the line never reaches openRemote, even closed and open again.
		for i := 0; i < 3; i++ {
			g.pressOn(t, bossLine, "enter")
		}
		if len(g.viewers.specs) != 0 {
			t.Errorf("vim %v: Enter on the workers line opened %+v", vim, g.viewers.specs)
		}
	}
}

// A far side that already folded its own workers (a line in what it sent) is
// drawn as it came; the bar names the keys of the line.
func TestARemoteCrewThatCameFoldedIsLeftAsSent(t *testing.T) {
	g := newGuardScene(t, false)
	rows := []machines.Row{
		{ID: "claude:boss", Project: "web", Runtime: "claude", Pane: "%410", Name: "boss", State: "working"},
		{ID: "workers:claude:boss", Project: "web", CrewWorker: true, Pane: "%410", Indent: "  ↳ ", Name: "▸ 3 workers"},
	}
	withStatuses(g.m, connectedTo("studio", rows...))
	g.m.Update(windowSize(140, 40))
	if got := studioDrawn(g.m); got != "boss|▸ 3 workers · none need you" {
		t.Errorf("drawn as %q", got)
	}
	g2 := crewScene(t, false)
	g2.m.agents.SetCursorKey(bossLine)
	g2.m.Update(windowSize(200, 40))
	bar := barLine(t, g2.m)
	for _, want := range []string{"↵ open or close", "space fold"} {
		if !strings.Contains(bar, want) {
			t.Errorf("the bar on the workers line %q does not say %q", bar, want)
		}
	}
}

// za zo zc on a remote lead or one of its workers fold that lead's workers
// line, as they do for a local lead (and, like there, a closing key on a lead
// whose workers are closed already folds the machine). On the machine's
// heading and on a remote agent with no workers they fold the machine.
func TestZFoldsARemoteLeadsWorkers(t *testing.T) {
	for _, vim := range []bool{true, false} {
		where := fmt.Sprintf("vim %v", vim)
		g := crewScene(t, vim)
		m := g.m
		tmux, side, wrote, _ := g.pressOn(t, "remote:studio:claude:boss", "z", "o")
		if got := studioDrawn(m); !strings.Contains(got, "|▾ 2 workers · 1 needs you|asker|runner|") {
			t.Fatalf("%s: zo on boss: %q", where, got)
		}
		if len(tmux) > 0 || len(side) > 0 || wrote || len(g.viewers.specs) > 0 {
			t.Errorf("%s: zo did something: %q %q %v", where, tmux, side, wrote)
		}
		g.pressOn(t, "remote:studio:worker:boss/w2", "z", "c")
		if got := studioDrawn(m); !strings.Contains(got, "|boss|▸ 2 workers · 1 needs you|solo") {
			t.Errorf("%s: zc on a worker: %q", where, got)
		}
		if row, _ := m.agents.CursorRow(); row.Key != bossLine {
			t.Errorf("%s: after zc on a worker the cursor is on %q, want its line", where, row.Key)
		}
		g.pressOn(t, "remote:studio:claude:boss", "z", "o")    // open
		g.pressOn(t, "remote:studio:worker:boss/w1", "z", "a") // za from a worker closes
		if got := studioDrawn(m); !strings.Contains(got, "|▸ 2 workers") {
			t.Errorf("%s: za twice: %q", where, got)
		}
		// A remote agent with no workers: the machine folds, as before.
		g.pressOn(t, "remote:studio:claude:solo", "z", "a")
		if got := studioDrawn(m); got != "" {
			t.Errorf("%s: za on solo did not fold studio: %q", where, got)
		}
		g.pressOn(t, "head:machine:studio", "z", "a")
		if got := studioDrawn(m); got == "" {
			t.Errorf("%s: za on the heading did not open studio", where)
		}
		// za on boss with its workers closed: the machine folds (as a local lead's project does).
		g.pressOn(t, "remote:studio:claude:boss", "z", "a")
		if got := studioDrawn(m); got != "" {
			t.Errorf("%s: za on boss with closed workers: %q", where, got)
		}
	}
}
