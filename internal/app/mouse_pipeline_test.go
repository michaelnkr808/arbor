package app

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/crew"
	"github.com/michaelnkr808/arbor/internal/pipeline"
	"github.com/michaelnkr808/arbor/internal/ui"
)

func pipeClickScene(t *testing.T, w, h int) *keyScene {
	t.Helper()
	sc := diaScene(t, "pipeline")
	send(sc.m, tea.WindowSizeMsg{Width: w, Height: h})
	sc.m.View()
	return sc
}

func pipeBoxCell(t *testing.T, m *Model, id string) (int, int) {
	t.Helper()
	m.View()
	for y := range m.height {
		for x := range m.width {
			if got, ok := m.pipe.hit.page.BoxAt(x-ui.PageBodyX, y-ui.PageBodyY); ok && got == id {
				return x, y
			}
		}
	}
	t.Fatalf("no box %q on the screen:\n%s", id, oneScreenText(m))
	return 0, 0
}

func pipeBoxIDs(t *testing.T, m *Model) []pipeline.TeamNode {
	t.Helper()
	team, _, _, ok := m.pipelineTeam()
	if !ok {
		t.Fatal("no team on the page")
	}
	return team.Nodes
}

func TestAClickOnAPipelineBoxSelectsItAndASecondClickIsEnter(t *testing.T) {
	for _, size := range [][2]int{{140, 40}, {80, 40}} {
		sc := pipeClickScene(t, size[0], size[1])
		m := sc.m
		for _, n := range pipeBoxIDs(t, m) {
			if m.pipe.box == n.ID {
				continue
			}
			x, y := pipeBoxCell(t, m, n.ID)
			if keys := leftClick(m, x, y); len(keys) != 0 || m.pipe.box != n.ID {
				t.Fatalf("%v: a click on %q selected %q and gave %v", size, n.Name, m.pipe.box, keys)
			}
			x, y = pipeBoxCell(t, m, n.ID)
			if keys := leftClick(m, x, y); len(keys) != 1 || keys[0].Type != tea.KeyEnter {
				t.Fatalf("%v: a second click on %q gave %v, want Enter", size, n.Name, keys)
			}
		}
	}
}

func TestAPipelineBoxIsWhereTheScreenShowsItsName(t *testing.T) {
	for _, size := range [][2]int{{140, 40}, {80, 40}} {
		sc := pipeClickScene(t, size[0], size[1])
		m := sc.m
		for _, n := range pipeBoxIDs(t, m) {
			mark := map[string]string{"needy": "◆ needy", "bg-one": "● bg-one"}[n.Name]
			if mark == "" {
				continue
			}
			x, y := cellOf(t, m, mark+" ✻")
			leftClick(m, x, y)
			if m.pipe.box != n.ID {
				t.Fatalf("%v: a click on the name %q selected %q\n%s", size, n.Name, m.pipe.box, oneScreenText(m))
			}
		}
	}
}

func TestAClickOnAPipelineBoxLeavesWhatMovingThereLeaves(t *testing.T) {
	outcome := func(click bool) (diaOutcome, string) {
		sc := pipeClickScene(t, 140, 40)
		m := sc.m
		nodes := pipeBoxIDs(t, m)
		to := -1
		for i, n := range nodes {
			if n.Name == "bg-one" {
				to = i
			}
		}
		before := len(sc.tmuxCalls(t))
		if click {
			x, y := pipeBoxCell(t, m, nodes[to].ID)
			leftClick(m, x, y)
		} else {
			diaKey(m, "g")
			for range to {
				diaKey(m, "j")
			}
		}
		m.View()
		diaKey(m, "r")
		m.View()
		return diaOutcomeOf(t, sc, before), m.pipe.box
	}
	clicked, at := outcome(true)
	keyed, want := outcome(false)
	if at != want || clicked != keyed {
		t.Fatalf("click then r:\n %q %+v\nkeys then r:\n %q %+v", at, clicked, want, keyed)
	}
}

func TestAClickBesideThePipelineBoxesDoesNothing(t *testing.T) {
	sc := pipeClickScene(t, 140, 40)
	m := sc.m
	was := m.pipe.box
	for y := 1; y < m.height-1; y++ {
		for x := range m.width {
			if _, on := m.pipe.hit.page.BoxAt(x-ui.PageBodyX, y-ui.PageBodyY); on {
				continue
			}
			if keys := leftClick(m, x, y); len(keys) != 0 || m.pipe.box != was || m.one.overlay != ovPipeline {
				t.Fatalf("a click at %d,%d gave %v and selected %q", x, y, keys, m.pipe.box)
			}
		}
	}
}

func TestPipelineClicksAreRefusedWhileSomethingIsAskedOrTyped(t *testing.T) {
	for name, hold := range map[string]func(t *testing.T, m *Model){
		"the : line": func(t *testing.T, m *Model) {
			diaKey(m, ":")
		},
		"a question": func(t *testing.T, m *Model) {
			diaChoose(t, m, "bg-one")
			for _, key := range []string{"D", "a", "P", "b", "w", "m", "c", "u"} {
				if diaKey(m, key); !m.mouseCalm() {
					return
				}
			}
			t.Fatal("no key asked a question")
		},
	} {
		sc := pipeClickScene(t, 140, 40)
		m := sc.m
		x, y := pipeBoxCell(t, m, pipeline.YouID)
		var cells [][2]int
		for _, n := range pipeBoxIDs(t, m) {
			cx, cy := pipeBoxCell(t, m, n.ID)
			cells = append(cells, [2]int{cx, cy})
		}
		cells = append(cells, [2]int{x, y}, [2]int{2, 0})
		hold(t, m)
		m.View()
		was, pick, overlay := m.pipe.box, m.pipe.pick, m.one.overlay
		for _, c := range cells {
			if keys := leftClick(m, c[0], c[1]); len(keys) != 0 || m.pipe.box != was || m.pipe.pick != pick || m.one.overlay != overlay {
				t.Fatalf("%s: a click at %v gave %v and selected %q", name, c, keys, m.pipe.box)
			}
		}
	}
}

func pipePickUp(t *testing.T, m *Model) {
	t.Helper()
	for _, n := range pipeBoxIDs(t, m) {
		m.pipe.box = n.ID
		diaKey(m, "s")
		if m.pipe.pick != "" {
			m.View()
			return
		}
	}
	t.Fatal("no box could be picked up")
}

func TestWithAPipelineBoxPickedUpOnlyEscAndTheTitleAnswerAClick(t *testing.T) {
	sc := pipeClickScene(t, 220, 40)
	m := sc.m
	before := m.View()
	var newKeys [][2]int
	for _, part := range []string{"d done list", "[ ] other", "] other"} {
		x, y := cellOf(t, m, part)
		newKeys = append(newKeys, [2]int{x, y})
	}
	pipePickUp(t, m)
	was, pick := m.pipe.box, m.pipe.pick
	unchanged := func(what string, keys []tea.KeyMsg) {
		t.Helper()
		if len(keys) != 0 || m.pipe.box != was || m.pipe.pick != pick || m.pipe.doneOpen || m.one.overlay != ovPipeline {
			t.Fatalf("%s gave %v: box %q, picked %q", what, keys, m.pipe.box, m.pipe.pick)
		}
	}
	for _, n := range pipeBoxIDs(t, m) {
		x, y := pipeBoxCell(t, m, n.ID)
		unchanged("a click on the box "+n.Name, leftClick(m, x, y))
	}
	after := m.frame
	for _, c := range newKeys {
		m.frame = before
		unchanged("a click on a key still drawn from before the pick", leftClick(m, c[0], c[1]))
	}
	m.frame = after
	for _, part := range []string{"Esc put it back", "arbor › "} {
		if m.pipe.pick == "" {
			pipePickUp(t, m)
		}
		x, y := cellOf(t, m, part)
		keys := clickAndPress(m, x, y)
		if len(keys) != 1 || keys[0].Type != tea.KeyEsc || m.pipe.pick != "" || m.one.overlay != ovPipeline {
			t.Fatalf("a click on %q gave %v: picked %q\n%s", part, keys, m.pipe.pick, oneScreenText(m))
		}
	}
}

func TestASecondPipelineClickRightAfterTheBoxesMovedOrOpenedDoesNothing(t *testing.T) {
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	old := clickClock
	clickClock = func() time.Time { return now }
	defer func() { clickClock = old }()
	sc := pipeClickScene(t, 140, 40)
	m := sc.m
	click := func(x, y int) []tea.KeyMsg {
		_, cmd := m.Update(tea.MouseMsg{X: x, Y: y, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
		m.View()
		return clickKeysOf(cmd)
	}
	x, y := pipeBoxCell(t, m, m.pipe.box)
	if keys := click(x, y); len(keys) != 1 {
		t.Fatalf("the first click on the selected box gave %v", keys)
	}
	now = now.Add(clickSettle / 2)
	if keys := click(x, y); len(keys) != 0 {
		t.Fatalf("a double click after the one that opened gave %v", keys)
	}
	now = now.Add(2 * clickSettle)
	if keys := click(x, y); len(keys) != 1 {
		t.Fatalf("a later click gave %v, want Enter", keys)
	}
	now = now.Add(2 * clickSettle)
	ox, oy := pipeBoxCell(t, m, pipeline.YouID)
	click(ox, oy)
	send(m, tea.WindowSizeMsg{Width: 80, Height: 40})
	m.View()
	now = now.Add(clickSettle / 2)
	was := m.pipe.box
	for _, n := range pipeBoxIDs(t, m) {
		if n.ID == was {
			continue
		}
		nx, ny := pipeBoxCell(t, m, n.ID)
		if keys := click(nx, ny); len(keys) != 0 || m.pipe.box != was {
			t.Fatalf("after the boxes moved a click gave %v and selected %q", keys, m.pipe.box)
		}
		break
	}
}

func TestThePipelineBottomLineKeysThatOnlyMoveOrShowAreClickable(t *testing.T) {
	sc := pipeClickScene(t, 220, 40)
	m := sc.m
	x, y := cellOf(t, m, "d done list")
	if keys := clickAndPress(m, x, y); len(keys) != 1 || keys[0].String() != "d" || !m.pipe.doneOpen {
		t.Fatalf("d done list gave %v (open %v)", keys, m.pipe.doneOpen)
	}
	x, y = cellOf(t, m, "d Esc back")
	if keys := clickAndPress(m, x, y); len(keys) != 1 || m.pipe.doneOpen {
		t.Fatalf("d Esc back gave %v (open %v)", keys, m.pipe.doneOpen)
	}
	for part, want := range map[string]string{"[ ] other": "[", "] other": "]", "Tab follow": "tab"} {
		x, y = cellOf(t, m, part)
		if keys := leftClick(m, x, y); len(keys) != 1 || keys[0].String() != want {
			t.Errorf("a click on %q gave %v, want %s", part, keys, want)
		}
	}
	x, y = cellOf(t, m, "other project")
	if keys := leftClick(m, x, y); len(keys) != 0 {
		t.Errorf("the words of [ ] gave %v", keys)
	}
	for _, part := range []string{"e save picture", "↵ open", "j k next box"} {
		x, y = cellOf(t, m, part)
		if keys := leftClick(m, x, y); len(keys) != 0 {
			t.Errorf("a click on %q gave %v", part, keys)
		}
	}
}

func TestTheTitleGoesBackFromTheWholeTextAndTheTextDoesNothing(t *testing.T) {
	sc := pipeClickScene(t, 140, 40)
	m := sc.m
	diaChoose(t, m, "needy")
	diaKey(m, " ")
	if m.pipe.whole.id == "" {
		t.Fatalf("Space did not open the text: %q", m.notice)
	}
	m.View()
	for y := 1; y < m.height-1; y++ {
		if keys := leftClick(m, 10, y); len(keys) != 0 || m.pipe.whole.id == "" {
			t.Fatalf("a click on line %d of the text gave %v", y, keys)
		}
	}
	m.View()
	if keys := clickAndPress(m, 3, 0); len(keys) != 1 || keys[0].Type != tea.KeyEsc || m.pipe.whole.id != "" || m.one.overlay != ovPipeline {
		t.Fatalf("a click on the title gave %v:\n%s", keys, oneScreenText(m))
	}
}

func pipeDoneScene(t *testing.T) *keyScene {
	t.Helper()
	sc := pipeClickScene(t, 140, 12)
	m := sc.m
	lead := m.agents.Inner().Crews["ag000001"]
	kept := append([]crew.Worker(nil), lead.Workers...)
	for i := range 20 {
		w := kept[2]
		w.ID = "done" + strconv.Itoa(i)
		w.Description = fmt.Sprintf("chore-%02d", i)
		w.Report.At = m.oneNow().Add(-time.Duration(i+1) * time.Second)
		lead.Workers = append(lead.Workers, w)
	}
	m.agents.Inner().Crews["ag000001"] = lead
	diaKey(m, "d")
	m.View()
	return sc
}

func pipeDoneRead(m *Model) []string {
	lines := strings.Split(ansi.Strip(m.View()), "\n")
	return lines[ui.PageBodyY+1 : ui.PageBodyY+len(m.pipe.hit.done)]
}

func pipeDoneRowOf(t *testing.T, m *Model, text string) int {
	t.Helper()
	for i, l := range pipeDoneRead(m) {
		if strings.Contains(l, text) {
			return i
		}
	}
	return -1
}

func TestAClickOnARowOfTheDoneListLeavesItTheFirstRowThatCanBeRead(t *testing.T) {
	sc := pipeDoneScene(t)
	m := sc.m
	done := m.pipelineShownStatus().Done
	rows := len(m.pipe.hit.done) - 1
	if rows < 4 || len(done) <= 2*rows {
		t.Fatalf("%d done in %d rows: the list does not scroll enough\n%s", len(done), rows, oneScreenText(m))
	}
	for _, at := range []int{0, len(done) / 2, len(done) - 1} {
		text := done[at].Text
		diaKey(m, "g")
		for pipeDoneRowOf(t, m, text) < 0 {
			was := m.pipe.doneTop
			if diaKey(m, "j"); m.pipe.doneTop == was {
				t.Fatalf("row %d %q never came into view\n%s", at, text, oneScreenText(m))
			}
		}
		leftClick(m, 10, ui.PageBodyY+1+pipeDoneRowOf(t, m, text))
		got := pipeDoneRowOf(t, m, text)
		first := 0
		if strings.Contains(pipeDoneRead(m)[0], "↑ ") {
			first = 1
		}
		last := at > len(done)-rows
		if got < 0 || got != first && !last {
			t.Fatalf("after a click row %d %q is on line %d, want %d\n%s", at, text, got, first, oneScreenText(m))
		}
		top := m.pipe.doneTop
		if leftClick(m, 10, ui.PageBodyY+1+got); m.pipe.doneTop != top {
			t.Fatalf("a second click on %q moved the list from %d to %d", text, top, m.pipe.doneTop)
		}
		if first == 1 {
			if leftClick(m, 10, ui.PageBodyY+1); m.pipe.doneTop != top {
				t.Fatalf("a click on the line above %q moved the list from %d to %d", text, top, m.pipe.doneTop)
			}
		}
	}
	diaKey(m, "g")
	m.View()
	third := done[2].Text
	leftClick(m, 10, ui.PageBodyY+3)
	if m.pipe.doneTop != 1 || !m.pipe.doneOpen || pipeDoneRowOf(t, m, third) != 1 {
		t.Fatalf("a click on the third row left the list at %d\n%s", m.pipe.doneTop, oneScreenText(m))
	}
	diaKey(m, "g")
	m.View()
	if leftClick(m, 10, ui.PageBodyY); m.pipe.doneTop != 0 {
		t.Fatalf("a click on the count line moved to %d", m.pipe.doneTop)
	}
}

func TestAClickOnABoxThatJustVanishedChangesNothing(t *testing.T) {
	sc := pipeClickScene(t, 140, 40)
	m := sc.m
	gone := ""
	for _, n := range pipeBoxIDs(t, m) {
		if n.Name == "second" {
			gone = n.ID
		}
	}
	x, y := pipeBoxCell(t, m, gone)
	m.pipe.left = "ghost"
	lead := m.agents.Inner().Crews["ag000001"]
	kept := lead.Workers[:0:0]
	for _, w := range lead.Workers {
		if w.Description != "second" {
			kept = append(kept, w)
		}
	}
	lead.Workers = kept
	m.agents.Inner().Crews["ag000001"] = lead
	if team, _, _, _ := m.pipelineTeam(); gone == "" || team.Index(gone) >= 0 {
		t.Fatalf("the box %q did not vanish", gone)
	}
	was, notice := m.pipe.box, m.notice
	if keys := leftClick(m, x, y); len(keys) != 0 || m.pipe.box != was || m.pipe.left != "ghost" || m.notice != notice {
		t.Fatalf("a click on a vanished box gave %v: box %q, left %q, notice %q", keys, m.pipe.box, m.pipe.left, m.notice)
	}
	diaKey(m, "enter")
	if !strings.Contains(m.notice, "ghost left; pick an agent") {
		t.Fatalf("Enter after it was not refused: %q", m.notice)
	}
}
