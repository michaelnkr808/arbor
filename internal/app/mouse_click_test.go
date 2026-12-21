package app

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/common"
)

func clickKeysOf(cmd tea.Cmd) []tea.KeyMsg {
	if cmd == nil {
		return nil
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	select {
	case msg := <-done:
		switch msg := msg.(type) {
		case tea.KeyMsg:
			return []tea.KeyMsg{msg}
		case tea.BatchMsg:
			var out []tea.KeyMsg
			for _, c := range msg {
				out = append(out, clickKeysOf(c)...)
			}
			return out
		}
	case <-time.After(100 * time.Millisecond):
	}
	return nil
}

func leftClick(m *Model, x, y int) []tea.KeyMsg {
	m.lastClickAt = time.Time{}
	_, cmd := m.Update(tea.MouseMsg{X: x, Y: y, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	return clickKeysOf(cmd)
}

func clickAndPress(m *Model, x, y int) []tea.KeyMsg {
	keys := leftClick(m, x, y)
	for _, k := range keys {
		m.Update(k)
	}
	m.View()
	return keys
}

func cellOf(t *testing.T, m *Model, text string) (int, int) {
	t.Helper()
	for y, line := range strings.Split(ansi.Strip(m.View()), "\n") {
		if i := strings.Index(line, text); i >= 0 {
			return ansi.StringWidth(line[:i]), y
		}
	}
	t.Fatalf("%q is not on the screen:\n%s", text, ansi.Strip(m.View()))
	return 0, 0
}

func onList(t *testing.T) *keyScene {
	t.Helper()
	sc := newKeyScene(t)
	send(sc.m, tea.WindowSizeMsg{Width: 120, Height: 40})
	goView(sc.m, common.ViewAgents)
	sc.m.agents.PointAgentsAt("i0000001")
	sc.m.View()
	return sc
}

func TestAClickOnARowMovesTheCursorThereAndASecondClickIsEnter(t *testing.T) {
	sc := onList(t)
	m := sc.m
	x, y := cellOf(t, m, "bg-one")
	if keys := leftClick(m, x, y); len(keys) != 0 {
		t.Fatalf("the first click on a row only moves the cursor, got keys %v", keys)
	}
	if got := cursorName(t, m); got != "bg-one" {
		t.Fatalf("after a click on bg-one the cursor is on %q", got)
	}
	m.View()
	keys := leftClick(m, x, y)
	if len(keys) != 1 || keys[0].Type != tea.KeyEnter {
		t.Fatalf("a click on the row the cursor is on is Enter, got %v", keys)
	}
}

func TestAClickOnAProjectHeadingFoldsAndOpensIt(t *testing.T) {
	sc := onList(t)
	m := sc.m
	x, y := cellOf(t, m, "│ "+sc.a.Name+" ")
	x += 2
	clickAndPress(m, x, y)
	if row, _ := m.agents.CursorRow(); !row.Head || row.ProjectID != sc.a.ID {
		t.Fatalf("the cursor is not on the project's heading: %+v", row)
	}
	if strings.Contains(ansi.Strip(m.View()), "bg-one") {
		t.Fatalf("a click on the heading did not fold the project:\n%s", ansi.Strip(m.View()))
	}
	x, y = cellOf(t, m, "▸ "+sc.a.Name)
	clickAndPress(m, x+2, y)
	if !strings.Contains(ansi.Strip(m.View()), "bg-one") {
		t.Fatalf("a second click on the heading did not open the project again:\n%s", ansi.Strip(m.View()))
	}
}

func TestAClickOnAKeyOnTheBottomLineIsThatKey(t *testing.T) {
	sc := onList(t)
	m := sc.m
	x, y := cellOf(t, m, "? keys")
	if y != m.height-1 {
		t.Fatalf("? keys is on line %d, not the bottom line", y)
	}
	clickAndPress(m, x+3, y)
	if !m.helpOpen {
		t.Fatal("a click on \"? keys\" did not open the key list")
	}
	x, y = cellOf(t, m, "arbor › Keys")
	clickAndPress(m, x, y)
	if m.helpOpen {
		t.Fatal("a click on the page's title line did not go back")
	}
	x, y = cellOf(t, m, "~ home")
	clickAndPress(m, x, y)
	if m.one.overlay != ovHome {
		t.Fatal("a click on \"~ home\" did not open Home")
	}
}

func TestAClickOnAPlaceOnHomeOpensIt(t *testing.T) {
	sc := onList(t)
	m := sc.m
	press(m, "~")
	m.View()
	x, y := cellOf(t, m, "settings")
	clickAndPress(m, x, y)
	if m.one.overlay != ovSettings {
		t.Fatalf("a click on settings on Home opened %v", m.one.overlay)
	}
	x, y = cellOf(t, m, "arbor › Settings")
	clickAndPress(m, x, y)
	if m.one.overlay != ovHome {
		t.Fatalf("a click on Settings' title line went to %v, not back to Home", m.one.overlay)
	}
}

func TestAClickWhileAQuestionIsUpDoesNothingAnywhere(t *testing.T) {
	sc := onList(t)
	m := sc.m
	sc.pointAgents(t, "the project's heading", func(r agentsview.Row) bool { return r.Head && r.ProjectID == sc.a.ID })
	press(m, "w")
	m.View()
	before := look(m)
	if !strings.Contains(before, "y pauses") {
		t.Fatalf("w on the heading did not ask:\n%s", before)
	}
	for y := 0; y < m.height; y++ {
		for x := 0; x < m.width; x++ {
			if keys := leftClick(m, x, y); len(keys) != 0 {
				t.Fatalf("a click at %d,%d during a question stood for %v", x, y, keys)
			}
		}
	}
	if after := look(m); after != before {
		b, a := strings.Split(before, "\n"), strings.Split(after, "\n")
		for i := range min(len(a), len(b)) {
			if a[i] != b[i] {
				t.Errorf("line %d:\n%q\n%q", i, b[i], a[i])
			}
		}
		t.Fatal("clicks during a question changed the screen")
	}
}

func TestNoClickOnTheListStandsForAKeyThatTypesOrAnswers(t *testing.T) {
	sc := onList(t)
	sc.shownBesideArbor()
	m := sc.m
	m.View()
	safe := map[string]bool{"enter": true, "esc": true, "tab": true, " ": true, "?": true, "~": true, "W": true}
	for y := 0; y < m.height; y++ {
		for x := 0; x < m.width; x++ {
			for _, k := range leftClick(m, x, y) {
				if !safe[k.String()] {
					t.Fatalf("a click at %d,%d stood for %q", x, y, k.String())
				}
			}
			sc.m.agents.PointAgentsAt("i0000001")
			m.View()
		}
	}
}

func TestAClickDropsAHalfTypedG(t *testing.T) {
	sc := onList(t)
	m := sc.m
	press(m, "g")
	if m.pendingKeys() != "g" {
		t.Fatalf("g does not wait for a second key here: %q", m.pendingKeys())
	}
	m.View()
	x, y := cellOf(t, m, "needy")
	leftClick(m, x, y)
	if m.pendingKeys() != "" {
		t.Fatalf("the g still waits after a click: %q", m.pendingKeys())
	}
	if cursorName(t, m) != "needy" {
		t.Fatalf("the click went to %q", cursorName(t, m))
	}
}
