package tmuxdesk

import (
	"strings"
	"testing"
	"unsafe"
)

func inside(whole, part string) bool {
	if part == "" {
		return false
	}
	at, from := uintptr(unsafe.Pointer(unsafe.StringData(part))), uintptr(unsafe.Pointer(unsafe.StringData(whole)))
	return at >= from && at < from+uintptr(len(whole))
}

func TestAPaneDoesNotHoldTheWholeListOfPanes(t *testing.T) {
	for program, runs := range paneRunners() {
		out := "ag01\t%3\t" + program + "\t/w/repo\t1700000000 1700000100\t" + program + strings.Repeat(" word", 200)
		panes := parsePanesWithID(out, func(_, current, start string) bool { return runs(current, start) })
		if len(panes) != 1 || panes[0].Session != "ag01" || panes[0].PaneID != "%3" || panes[0].Path != "/w/repo" {
			t.Fatalf("%s: panes %+v", program, panes)
		}
		for _, s := range []string{panes[0].Session, panes[0].PaneID, panes[0].Path} {
			if inside(out, s) {
				t.Errorf("%s: %q keeps tmux's whole answer in memory", program, s)
			}
		}
	}
}

func TestAScreenNoteDoesNotHoldTheWholeScreen(t *testing.T) {
	screen := "working model high asks notidle said" + strings.Repeat(" ", 100)
	f := strings.Fields(screen)
	n := ScreenNote{State: f[0], Model: f[1], Level: f[2], Asks: f[3], NotIdle: f[4], Said: f[5]}.apart()
	for i, s := range []string{n.State, n.Model, n.Level, n.Asks, n.NotIdle, n.Said} {
		if s != f[i] || inside(screen, s) {
			t.Errorf("%q: want %q, apart from the screen", s, f[i])
		}
	}
}
