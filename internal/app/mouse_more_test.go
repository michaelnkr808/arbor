package app

import (
	"context"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestAClickOnAHeldProjectMovesOnlyWhereJAndKMove(t *testing.T) {
	sc := onList(t)
	m := sc.m
	m.hold.elsewhere = true
	before := cursorName(t, m)
	press(m, "j")
	movedByKey := cursorName(t, m) != before
	sc.m.agents.PointAgentsAt("i0000001")
	m.View()
	x, y := cellOf(t, m, "bg-one")
	leftClick(m, x, y)
	if movedByClick := cursorName(t, m) == "bg-one"; movedByClick != movedByKey {
		t.Fatalf("on a held project j moved: %v, a click moved: %v", movedByKey, movedByClick)
	}
}

func TestAClickOnTheBottomLineOfAPageNeverTakesEnter(t *testing.T) {
	sc := onList(t)
	m := sc.m
	press(m, ",")
	m.View()
	line := m.frameLine(m.height - 1)
	for x := range m.width {
		for _, k := range leftClick(m, x, m.height-1) {
			if k.Type == tea.KeyEnter {
				t.Fatalf("a click at column %d of Settings' bottom line %q is Enter", x, line)
			}
		}
		if m.one.overlay != ovSettings {
			press(m, ",")
		}
		m.View()
	}
}

func TestHintWordAtFindsTheKeyUnderTheColumn(t *testing.T) {
	line := " 2 need you   W next   Esc hides   ↵ open   ? keys  ~ home   : more"
	for _, c := range []struct {
		at   string
		want string
	}{{"W next", "W"}, {"next", "W"}, {"Esc", "Esc"}, {"hides", "Esc"}, {"↵", "↵"}, {"keys", "?"}, {"~", "~"}, {"need", "2"}} {
		i := strings.Index(line, c.at)
		x := len([]rune(line[:i]))
		if got := hintWordAt(line, x); got != c.want {
			t.Errorf("at %q (column %d) got %q, want %q", c.at, x, got, c.want)
		}
	}
	if got := hintWordAt(line, strings.Index(line, "   W")+1); got != "" {
		t.Errorf("between two keys got %q", got)
	}
}

type fakeZoomTmux struct {
	ownWin, paneWin string
	zoomed          bool
	calls           [][]string
}

func (f *fakeZoomTmux) run(_ context.Context, args ...string) (string, error) {
	f.calls = append(f.calls, args)
	if args[0] == "resize-pane" {
		f.zoomed = !f.zoomed
		return "", nil
	}
	return f.ownWin + "\n" + f.paneWin + "\nC-a\nbind-key    -T prefix       z                         resize-pane -Z\nbind-key    -T prefix       h                         select-pane -L\n", nil
}

func zoomScene(t *testing.T, f *fakeZoomTmux) *keyScene {
	t.Helper()
	sc := onList(t)
	old, oldPane := hideListTmux, hideListOwnPane
	hideListTmux, hideListOwnPane = f.run, func() string { return "%1" }
	t.Cleanup(func() { hideListTmux, hideListOwnPane = old, oldPane })
	return sc
}

func TestFWithNothingShownSaysSoAndAsksTmuxNothing(t *testing.T) {
	f := &fakeZoomTmux{ownWin: "@1", paneWin: "@1"}
	sc := zoomScene(t, f)
	press(sc.m, "f")
	if sc.m.notice != hideListNothing {
		t.Fatalf("notice %q", sc.m.notice)
	}
	if len(f.calls) != 0 {
		t.Fatalf("tmux was asked %v", f.calls)
	}
}

func TestFZoomsTheShownAgentAndSaysTheWayBack(t *testing.T) {
	f := &fakeZoomTmux{ownWin: "@1", paneWin: "@1"}
	sc := zoomScene(t, f)
	sc.shownBesideArbor()
	press(sc.m, "f")
	if !f.zoomed {
		t.Fatalf("not zoomed; calls %v, notice %q", f.calls, sc.m.notice)
	}
	last := f.calls[len(f.calls)-1]
	if strings.Join(last[:4], " ") != "resize-pane -Z -t %400" {
		t.Fatalf("zoom call %q", last)
	}
	back := sc.m.agents.FocusBackKey()
	if !strings.Contains(sc.m.notice, back+" brings the list back") || !strings.Contains(sc.m.notice, "Ctrl-a z") {
		t.Fatalf("notice %q does not name the way back (%s, Ctrl-a z)", sc.m.notice, back)
	}
	if !strings.Contains(strings.Join(last, " "), "display-message") {
		t.Fatalf("tmux's message line was not told the way back: %q", last)
	}
	press(sc.m, "f")
	if f.zoomed {
		t.Fatal("f again did not put the zoom back")
	}
}

func TestFNeverZoomsAPaneOutsideArborsWindow(t *testing.T) {
	f := &fakeZoomTmux{ownWin: "@1", paneWin: "@7"}
	sc := zoomScene(t, f)
	sc.shownBesideArbor()
	press(sc.m, "f")
	if f.zoomed || len(f.calls) != 1 {
		t.Fatalf("zoomed %v after calls %v", f.zoomed, f.calls)
	}
	if !strings.Contains(sc.m.notice, "not in Arbor's window") {
		t.Fatalf("notice %q", sc.m.notice)
	}
}
