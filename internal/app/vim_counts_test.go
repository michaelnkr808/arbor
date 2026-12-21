package app

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/machines"
	"github.com/michaelnkr808/arbor/internal/settingsview"
	"github.com/michaelnkr808/arbor/internal/ui"
)

func countsList(t *testing.T, settings keys.Settings) *Model {
	t.Helper()
	return countsEnv(t, settings).m
}

func countsEnv(t *testing.T, settings keys.Settings) *homeEnv {
	t.Helper()
	e := newHomeEnv(t, true, settings)
	send(e.m, tea.WindowSizeMsg{Width: 100, Height: 14})
	e.listing(
		working("a0000001", "ag-one", e.a.Path), working("a0000002", "ag-two", e.a.Path),
		working("a0000003", "ag-three", e.a.Path), working("a0000004", "ag-four", e.a.Path),
		working("a0000005", "ag-five", e.a.Path), working("a0000006", "ag-six", e.a.Path),
		working("b0000001", "bg-one", e.b.Path), working("b0000002", "bg-two", e.b.Path),
		working("b0000003", "bg-three", e.b.Path),
	)
	e.poll(t)
	goView(e.m, common.ViewAgents)
	if !e.m.oneShowing() {
		t.Fatal("the list is not the one screen")
	}
	return e
}

func heldOpen(t *testing.T, e *homeEnv) {
	t.Helper()
	open := e.a
	if e.m.project.ID == e.b.ID {
		open = e.b
	}
	holdProject(t, e.projectEnv, open)
	e.m.notice = ""
	pressK(e.m, "d")
	if !strings.Contains(e.m.notice, "did nothing") {
		t.Fatalf("d was not refused: the project is not held (notice %q)", e.m.notice)
	}
}

func headsOf(m *Model) []int {
	var out []int
	for i, l := range oneSelectable(m.oneLines()) {
		if l.row.Kind == ui.OneProject && !l.pinned {
			out = append(out, i)
		}
	}
	return out
}

func TestVimCountsMoveTheList(t *testing.T) {
	m := countsList(t, keys.DefaultSettings())
	size := sizeIs(t, m)
	if size < 8 {
		t.Fatalf("only %d rows", size)
	}
	half := m.halfPage()
	steps := []struct {
		keys []string
		want int
	}{
		{[]string{"g", "g", "3", "j"}, 3},
		{[]string{"2", "k"}, 1},
		{[]string{"k"}, 0},
		{[]string{"j"}, 1},
		{[]string{"9", "9", "j"}, size - 1},
		{[]string{"5", "0", "k"}, 0},
		{[]string{"4", "G"}, 3},
		{[]string{"1", "2", "0", "G"}, size - 1},
		{[]string{"2", "g", "g"}, 1},
		{[]string{"G"}, size - 1},
		{[]string{"g", "g"}, 0},
		{[]string{"ctrl+f"}, min(2*half, size-1)},
		{[]string{"ctrl+b"}, 0},
		{[]string{"9", "ctrl+f"}, size - 1},
		{[]string{"g", "g", "2", "ctrl+d"}, min(2*half, size-1)},
		{[]string{"G", "3", "ctrl+u"}, max(size-1-3*half, 0)},
		{[]string{"g", "g", "3", "down"}, 3},
		{[]string{"2", "up"}, 1},
	}
	for _, s := range steps {
		pressK(m, s.keys...)
		if got := cursorIs(t, m); got != s.want {
			t.Errorf("%v: cursor %d, want %d", s.keys, got, s.want)
		}
	}
}

func TestVimBracesGoToProjectHeadings(t *testing.T) {
	m := countsList(t, keys.DefaultSettings())
	size := sizeIs(t, m)
	heads := headsOf(m)
	if len(heads) < 2 {
		t.Fatalf("headings at %v; the test needs two projects", heads)
	}
	pressK(m, "g", "g")
	if got := cursorIs(t, m); got != heads[0] {
		t.Fatalf("gg: cursor %d, the first heading is %d", got, heads[0])
	}
	pressK(m, "}")
	if got := cursorIs(t, m); got != heads[1] {
		t.Errorf("}: cursor %d, want the next heading %d", got, heads[1])
	}
	pressK(m, "}")
	if got := cursorIs(t, m); got != size-1 {
		t.Errorf("} on the last project: cursor %d, want the last row %d", got, size-1)
	}
	pressK(m, "{")
	if got := cursorIs(t, m); got != heads[len(heads)-1] {
		t.Errorf("{ from the last row: cursor %d, want the last heading %d", got, heads[len(heads)-1])
	}
	pressK(m, "{")
	if got := cursorIs(t, m); got != heads[len(heads)-2] {
		t.Errorf("{: cursor %d, want %d", got, heads[len(heads)-2])
	}
	pressK(m, "{")
	if got := cursorIs(t, m); got != 0 {
		t.Errorf("{ on the first project: cursor %d, want the first row", got)
	}
	pressK(m, "2", "}")
	if got := cursorIs(t, m); got != heads[min(2, len(heads)-1)] && !(len(heads) == 2 && got == size-1) {
		t.Errorf("2}: cursor %d (headings %v)", got, heads)
	}
}

func listLineOf(m *Model) int {
	sel := oneSelectable(m.oneLines())
	name := sel[cursorIsQuiet(m)].row.Name
	lines := strings.Split(oneScreenText(m), "\n")
	for i, l := range lines[1:] {
		if strings.Contains(l, name+" ") || strings.HasSuffix(strings.TrimRight(l, " │"), name) {
			return i
		}
	}
	return -1
}

func cursorIsQuiet(m *Model) int {
	l, _ := m.leftList()
	return l.cursor
}

func TestVimZScrollsTheListAndKeepsTheCursor(t *testing.T) {
	m := countsList(t, keys.DefaultSettings())
	pressK(m, "G")
	bottom := listLineOf(m)
	if bottom <= 2 {
		t.Fatalf("the last row is drawn on line %d: the window does not scroll", bottom)
	}
	pressK(m, "6", "k")
	at := cursorIs(t, m)
	pressK(m, "z", "t")
	if got := cursorIs(t, m); got != at {
		t.Fatalf("zt moved the cursor from %d to %d", at, got)
	}
	if got := listLineOf(m); got != 0 {
		t.Errorf("zt: the cursor row is on list line %d, want 0", got)
	}
	pressK(m, "j")
	if got := listLineOf(m); got != 1 {
		t.Errorf("j after zt: the cursor row is on list line %d, want 1 (the list keeps its place)", got)
	}
	pressK(m, "G", "z", "t")
	at = cursorIs(t, m)
	if got := listLineOf(m); got != 0 {
		t.Errorf("zt on the last row: list line %d, want 0", got)
	}
	pressK(m, "z", "b")
	if got := listLineOf(m); got != bottom {
		t.Errorf("zb: the cursor row is on list line %d, want the bottom %d", got, bottom)
	}
	pressK(m, "z", "z")
	if got := listLineOf(m); got <= 1 || got >= bottom-1 {
		t.Errorf("zz: the cursor row is on list line %d, want the middle of 0..%d", got, bottom)
	}
	if got := cursorIs(t, m); got != at {
		t.Errorf("zt, zb and zz moved the cursor from %d to %d", at, got)
	}
}

func TestVimCountShowsAndEscForgetsIt(t *testing.T) {
	m := countsList(t, keys.DefaultSettings())
	pressK(m, "g", "g", "1", "2")
	if !strings.Contains(barOf(m), "12") {
		t.Errorf("the bottom line does not show the count: %q", barOf(m))
	}
	pressK(m, "esc")
	if m.pendingKeys() != "" || strings.Contains(barOf(m), "12") {
		t.Errorf("Esc kept the count: pending %q, bar %q", m.pendingKeys(), barOf(m))
	}
	if m.one.overlay == ovHome {
		t.Error("the Esc that forgot the count opened Home")
	}
	pressK(m, "j")
	if got := cursorIs(t, m); got != 1 {
		t.Errorf("j after the forgotten count: cursor %d, want 1", got)
	}
	pressK(m, "3", "s")
	if m.pendingKeys() != "" {
		t.Errorf("a key that is no move kept the count: %q", m.pendingKeys())
	}
	pressK(m, "j")
	if got := cursorIs(t, m); got != 2 {
		t.Errorf("j after 3 s: cursor %d, want 2", got)
	}
}

func TestVimCountInABurstMovesAndADigitBeforeAnActionIsRefused(t *testing.T) {
	m := countsList(t, keys.DefaultSettings())
	m.letterHold = true
	pressK(m, "g", "g")
	upd(m, burst("3j"))
	if got := cursorIs(t, m); got != 3 {
		t.Errorf("a burst 3j: cursor %d, want 3 (notice %q)", got, m.notice)
	}
	m.notice = ""
	upd(m, burst("9d"))
	if got := cursorIs(t, m); got != 3 {
		t.Errorf("a burst 9d moved the cursor to %d", got)
	}
	if m.notice != burstRefusedNote(2) {
		t.Errorf("a burst 9d was not refused: notice %q", m.notice)
	}
	if m.pendingKeys() != "" {
		t.Errorf("a refused read left a count: %q", m.pendingKeys())
	}
}

func TestBurstStepTakesACountOnlyBeforeAMove(t *testing.T) {
	cases := map[string]bool{"9j": true, "12G": true, "3k": true, "5}": true, "2gg": true, "9": true,
		"9d": false, "12y": false, "3w": false, "0j": false, "9 ": false}
	for keys, safe := range cases {
		var msgs []tea.KeyMsg
		for _, r := range keys {
			msgs = append(msgs, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		}
		if got := burstSafe(msgs); got != safe {
			t.Errorf("%q: safe %v, want %v", keys, got, safe)
		}
	}
	if !burstSafe([]tea.KeyMsg{{Type: tea.KeyRunes, Runes: []rune{'4'}}, {Type: tea.KeyCtrlF}}) {
		t.Error("4 Ctrl-f in one read was refused")
	}
}

func TestDigitsDoNothingNewWithVimOff(t *testing.T) {
	m := countsList(t, vimOffSettings())
	pressK(m, "j", "j", "k")
	start := cursorIs(t, m)
	pressK(m, "3", "j")
	if got := cursorIs(t, m); got != start+1 {
		t.Errorf("3j with vim off: cursor %d, want %d (j alone)", got, start+1)
	}
	pressK(m, "4", "2")
	if m.pendingKeys() != "" || strings.Contains(barOf(m), "42") {
		t.Errorf("digits with vim off show a count: pending %q bar %q", m.pendingKeys(), barOf(m))
	}
	pressK(m, "G")
	if got := cursorIs(t, m); got != start+1 {
		t.Errorf("G with vim off moved the cursor to %d", got)
	}
}

func TestADigitOnAnEndedRowIsACountWithVimOnAndTheEndedNoteWithVimOff(t *testing.T) {
	for _, vim := range []bool{true, false} {
		r, _ := endedSolo(t, false)
		m := r.m
		set := keys.DefaultSettings()
		set.Vim = vim
		m.keys = newKeySetup(&settingsview.State{Settings: set})
		row, _ := m.agents.CursorRow()
		ended := m.agents.EndedWhy(row, "3")
		if ended == "" || !agentsview.IsEndedRow(row) {
			t.Fatalf("the cursor row is not ended: %+v", row)
		}
		m.notice = ""
		press(m, "3")
		if vim {
			if m.pendingKeys() != "3" || m.notice == ended {
				t.Errorf("vim on: 3 on an ended row: pending %q notice %q", m.pendingKeys(), m.notice)
			}
		} else if m.notice != ended {
			t.Errorf("vim off: 3 on an ended row says %q, want %q", m.notice, ended)
		}
	}
}

func TestVimMovesWorkWhileTheProjectIsHeldElsewhere(t *testing.T) {
	e := countsEnv(t, keys.DefaultSettings())
	m := e.m
	size := sizeIs(t, m)
	heldOpen(t, e)
	steps := []struct {
		keys []string
		want int
	}{
		{[]string{"g", "g", "3", "j"}, 3},
		{[]string{"ctrl+f"}, min(3+2*m.halfPage(), size-1)},
		{[]string{"ctrl+b"}, max(min(3+2*m.halfPage(), size-1)-2*m.halfPage(), 0)},
		{[]string{"g", "g", "}"}, headsOf(m)[1]},
		{[]string{"{"}, headsOf(m)[0]},
		{[]string{"5", "G"}, 4},
		{[]string{"z", "t"}, 4},
		{[]string{"z", "b"}, 4},
		{[]string{"z", "z"}, 4},
	}
	for _, s := range steps {
		m.notice = ""
		pressK(m, s.keys...)
		if strings.Contains(m.notice, "did nothing") {
			t.Errorf("%v while held elsewhere: refused: %q", s.keys, m.notice)
		}
		if got := cursorIs(t, m); got != s.want {
			t.Errorf("%v while held elsewhere: cursor %d, want %d", s.keys, got, s.want)
		}
	}
}

func TestVimMovesAreNotRefusedOnAnotherMachinesRow(t *testing.T) {
	for _, seq := range [][]string{{"{"}, {"}"}, {"ctrl+f"}, {"ctrl+b"}, {"3", "j"}, {"z", "t"}, {"z", "b"}, {"z", "z"}} {
		for _, target := range remoteTargets {
			g := newGuardScene(t, true)
			g.m.notice = ""
			tmux, side, wrote, quit := g.pressOn(t, target, seq...)
			if g.m.notice == refusal {
				t.Errorf("%v on %s: refused", seq, target)
			}
			if len(tmux) > 0 || len(side) > 0 || wrote || quit {
				t.Errorf("%v on %s: tmux %q, pane swap %q, home written %v, quit %v", seq, target, tmux, side, wrote, quit)
			}
		}
	}
}

func TestOnlyAChordsOwnSecondKeyPassesWhileHeldElsewhere(t *testing.T) {
	e := countsEnv(t, keys.DefaultSettings())
	m := e.m
	heldOpen(t, e)
	pressK(m, "g", "g", "j")
	for _, seq := range [][]string{{"g", "d"}, {"z", "d"}, {"g", "w"}, {"z", "w"}} {
		m.motion.clear()
		m.notice = ""
		pressK(m, seq...)
		if !strings.Contains(m.notice, "did nothing") {
			t.Errorf("%v while held elsewhere: not refused (notice %q)", seq, m.notice)
		}
		if m.questionOpen() {
			t.Errorf("%v while held elsewhere opened a question", seq)
		}
	}
	m.motion.clear()
	m.notice = ""
	pressK(m, "g", "g")
	if strings.Contains(m.notice, "did nothing") || cursorIs(t, m) != 0 {
		t.Errorf("gg while held elsewhere: cursor %d, notice %q", cursorIs(t, m), m.notice)
	}
}

func TestOnlyAChordsOwnSecondKeyPassesOnAnotherMachinesRow(t *testing.T) {
	for _, seq := range [][]string{{"g", "d"}, {"z", "d"}, {"g", "w"}, {"z", "x"}} {
		g := newGuardScene(t, true)
		tmux, side, wrote, quit := g.pressOn(t, alphaRow, seq...)
		if g.m.notice != refusal {
			t.Errorf("%v on a remote row: notice %q, want the refusal", seq, g.m.notice)
		}
		if len(tmux) > 0 || len(side) > 0 || wrote || quit {
			t.Errorf("%v on a remote row: tmux %q, pane swap %q, home written %v, quit %v", seq, tmux, side, wrote, quit)
		}
	}
}

func TestAKeyAfterGOrZOnARemoteRowIsRefusedAndEndsTheChord(t *testing.T) {
	for _, seq := range [][]string{{"z", "r"}, {"g", "A"}, {"g", "r"}, {"z", "A"}} {
		g := newGuardScene(t, true)
		stub := stubAct(t, func(machines.ActRequest) (machines.ActResult, error) {
			return machines.ActResult{Version: machines.ActVersion, Said: "alpha is not asking a numbered question"}, nil
		})
		tmux, side, wrote, quit := g.pressOn(t, alphaRow, seq...)
		if g.m.notice != refusal {
			t.Errorf("%v on a remote row: notice %q, want the refusal", seq, g.m.notice)
		}
		if g.m.remote.mode != remoteNone || g.m.motion.prefix != "" {
			t.Errorf("%v on a remote row: remote mode %v, g or z still waiting %q", seq, g.m.remote.mode, g.m.motion.prefix)
		}
		if sent := stub.sent(); len(sent) > 0 || len(tmux) > 0 || len(side) > 0 || wrote || quit {
			t.Errorf("%v on a remote row: sent %+v, tmux %q, pane swap %q, home written %v, quit %v", seq, sent, tmux, side, wrote, quit)
		}
	}
}

func TestACountIsForgottenByAKeyThatIsNoMove(t *testing.T) {
	g := newGuardScene(t, true)
	stubAct(t, func(machines.ActRequest) (machines.ActResult, error) {
		return machines.ActResult{Version: machines.ActVersion}, nil
	})
	g.pressOn(t, alphaRow, "5", "r")
	if g.m.motion.count != "" {
		t.Errorf("r on a remote row kept the count %q", g.m.motion.count)
	}
	m := countsList(t, keys.DefaultSettings())
	pressK(m, "g", "g", "5", "s", "s", "j")
	if got := cursorIs(t, m); got != 1 {
		t.Errorf("5 s s j: cursor %d, want 1", got)
	}
	pressK(m, "g", "g", "1", "2", "3", "4", "5", "esc")
	if m.one.overlay == ovHome || m.motion.count != "" {
		t.Errorf("Esc after a count past four digits: overlay %v, count %q", m.one.overlay, m.motion.count)
	}
	pressK(m, "g", "g", "5", "W")
	if m.motion.count != "" {
		t.Errorf("W kept the count %q", m.motion.count)
	}
}
