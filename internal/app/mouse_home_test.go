package app

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func TestAClickOnEveryPlaceOnHomeOpensItAtEverySize(t *testing.T) {
	for _, size := range [][2]int{{200, 49}, {200, 50}, {120, 34}, {100, 29}, {80, 24}, {60, 30}, {40, 20}, {24, 14}} {
		sc := onList(t)
		m := sc.m
		send(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		press(m, "~")
		if m.one.overlay != ovHome {
			t.Fatalf("%v: ~ did not open Home", size)
		}
		screen := strings.Split(ansi.Strip(m.View()), "\n")
		clicked := 0
		for i, p := range m.homeView().Places {
			name := strings.ToLower(p.Name)
			for y, line := range screen {
				col := strings.Index(line, " "+name+" ")
				if col < 0 || !strings.HasSuffix(strings.TrimRight(line[:col+1], " "), ">") && strings.TrimSpace(line[:col+1]) != "" {
					continue
				}
				x := ansi.StringWidth(line[:col+1])
				keys := leftClick(m, x, y)
				if len(keys) != 1 || keys[0].Type != tea.KeyEnter || m.home.cursor != i {
					t.Fatalf("%v: a click on %q (line %d) gave keys %v with the cursor on %d:\n%s", size, name, y, keys, m.home.cursor, strings.Join(screen, "\n"))
				}
				clicked++
			}
		}
		if clicked == 0 {
			t.Fatalf("%v: no place was on screen:\n%s", size, strings.Join(screen, "\n"))
		}
	}
}

func TestAClickOnHomesKeysIsThatKeyAtEverySize(t *testing.T) {
	for _, size := range [][2]int{{200, 49}, {120, 34}, {100, 29}, {80, 24}, {60, 30}, {40, 20}} {
		sc := onList(t)
		m := sc.m
		send(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		press(m, "~")
		m.notice = ""
		screen := strings.Split(ansi.Strip(m.View()), "\n")
		found := false
		for y, line := range screen {
			col := strings.Index(line, "Tab")
			if col < 0 || !strings.Contains(line, "Esc") {
				continue
			}
			found = true
			keys := leftClick(m, ansi.StringWidth(line[:col]), y)
			if len(keys) != 1 || keys[0].Type != tea.KeyTab {
				t.Fatalf("%v: a click on Tab on Home's keys gave %v", size, keys)
			}
			col = strings.Index(line, "Esc")
			keys = leftClick(m, ansi.StringWidth(line[:col]), y)
			if len(keys) != 1 || keys[0].Type != tea.KeyEsc {
				t.Fatalf("%v: a click on Esc on Home's keys gave %v", size, keys)
			}
			col = strings.Index(line, "?")
			keys = leftClick(m, ansi.StringWidth(line[:col]), y)
			if len(keys) != 1 || keys[0].String() != "?" {
				t.Fatalf("%v: a click on ? on Home's keys gave %v", size, keys)
			}
			for _, off := range []int{-2, -1, 1, 2} {
				if y+off >= 0 && y+off < len(screen) && !strings.Contains(screen[y+off], "Esc") {
					if keys := leftClick(m, ansi.StringWidth(line[:col]), y+off); len(keys) != 0 {
						t.Fatalf("%v: a click %d lines off Home's keys gave %v", size, off, keys)
					}
				}
			}
		}
		if !found {
			t.Fatalf("%v: Home's keys are not on screen:\n%s", size, strings.Join(screen, "\n"))
		}
	}
}

func TestAQuickClickOnRowsThatMovedSinceTheLastClickDoesNothing(t *testing.T) {
	sc := onList(t)
	m := sc.m
	now := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)
	old := clickClock
	clickClock = func() time.Time { return now }
	t.Cleanup(func() { clickClock = old })
	click := func(x, y int) []tea.KeyMsg {
		_, cmd := m.Update(tea.MouseMsg{X: x, Y: y, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
		return clickKeysOf(cmd)
	}
	x, y := cellOf(t, m, "│ "+sc.a.Name+" ")
	for _, k := range click(x+2, y) {
		m.Update(k)
	}
	if strings.Contains(ansi.Strip(m.View()), "bg-one") {
		t.Fatal("the first click on the heading did not fold it")
	}
	now = now.Add(clickSettle / 3)
	if keys := click(x+2, y); len(keys) != 0 {
		t.Fatalf("a click right after the rows moved gave keys %v", keys)
	}
	now = now.Add(clickSettle + time.Millisecond)
	x, y = cellOf(t, m, "▸ "+sc.a.Name)
	if keys := click(x+2, y); len(keys) != 1 || keys[0].Type != tea.KeySpace {
		t.Fatalf("a click once the rows had settled gave %v, want Space", keys)
	}
}

func TestAQuickSecondClickOnRowsThatStayedIsEnter(t *testing.T) {
	sc := onList(t)
	m := sc.m
	x, y := cellOf(t, m, "bg-one")
	m.lastClickAt = time.Time{}
	_, cmd := m.Update(tea.MouseMsg{X: x, Y: y, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	feed(m, cmd)
	m.View()
	_, cmd = m.Update(tea.MouseMsg{X: x, Y: y, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	if keys := clickKeysOf(cmd); len(keys) != 1 || keys[0].Type != tea.KeyEnter {
		t.Fatalf("a quick second click on the row just selected gave %v, want Enter", keys)
	}
}

func TestASecondClickWithinTheDoubleClickWindowAfterOpeningIsPartOfTheFirst(t *testing.T) {
	for _, gap := range []time.Duration{120 * time.Millisecond, 250 * time.Millisecond, 450 * time.Millisecond} {
		sc := onList(t)
		m := sc.m
		now := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)
		old := clickClock
		clickClock = func() time.Time { return now }
		click := func(x, y int) []tea.KeyMsg {
			_, cmd := m.Update(tea.MouseMsg{X: x, Y: y, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
			return clickKeysOf(cmd)
		}
		x, y := cellOf(t, m, "bg-one")
		click(x, y)
		m.View()
		now = now.Add(time.Second)
		if keys := click(x, y); len(keys) != 1 || keys[0].Type != tea.KeyEnter {
			clickClock = old
			t.Fatalf("a click on the selected row gave %v, want Enter", keys)
		}
		hx, hy := cellOf(t, m, "│ "+sc.a.Name+" ")
		now = now.Add(gap)
		keys := click(hx+2, hy)
		if row, _ := m.agents.CursorRow(); len(keys) != 0 || row.Head {
			clickClock = old
			t.Fatalf("%v after the click that opened bg-one, a click on the heading gave %v and moved the cursor to %+v", gap, keys, row)
		}
		now = now.Add(clickSettle + time.Millisecond)
		if keys := click(hx+2, hy); len(keys) != 1 || keys[0].Type != tea.KeySpace {
			clickClock = old
			t.Fatalf("a click on the heading once the double-click window had passed gave %v, want Space", keys)
		}
		clickClock = old
	}
}
