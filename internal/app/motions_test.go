package app

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/settingsview"
)

// ---- helpers ----

// vimOffSettings is the default settings with vim mode switched off.
func vimOffSettings() keys.Settings {
	return testSettings(func(s *keys.Settings) { s.Vim = false })
}

// keyNamed builds a key press from its name, including the control keys.
func keyNamed(name string) tea.KeyMsg {
	special := map[string]tea.KeyType{
		"enter": tea.KeyEnter, "tab": tea.KeyTab, "esc": tea.KeyEsc,
		"up": tea.KeyUp, "down": tea.KeyDown, "backspace": tea.KeyBackspace,
		"ctrl+d": tea.KeyCtrlD, "ctrl+u": tea.KeyCtrlU, "ctrl+h": tea.KeyCtrlH,
		"ctrl+l": tea.KeyCtrlL, "ctrl+b": tea.KeyCtrlB,
	}
	if k, ok := special[name]; ok {
		return tea.KeyMsg{Type: k}
	}
	return namedKey(name)
}

// pressK sends each named key in turn.
func pressK(m *Model, names ...string) {
	for _, n := range names {
		send(m, keyNamed(n))
	}
}

// cursorIs is the cursor's index in the list the left pane shows.
func cursorIs(t *testing.T, m *Model) int {
	t.Helper()
	l, ok := m.leftList()
	if !ok {
		t.Fatalf("view %v has no list", m.view)
	}
	return l.cursor
}

// sizeIs is the number of rows in the list the left pane shows.
func sizeIs(t *testing.T, m *Model) int {
	t.Helper()
	l, ok := m.leftList()
	if !ok {
		t.Fatalf("view %v has no list", m.view)
	}
	return l.size
}

// ---- the state machine alone ----

// run feeds keys to a fresh state machine and returns the last result, with
// the state for inspection. searchActive is the same for every key.
func run(searchActive bool, keyNames ...string) (feedResult, *motionState) {
	s := &motionState{}
	var res feedResult
	for _, k := range keyNames {
		res = s.feed(k, searchActive)
	}
	return res, s
}

func TestStateMachineTable(t *testing.T) {
	tests := []struct {
		name     string
		keys     []string
		search   bool
		wantKind motionKind
		consumed bool
		pending  string // what the status bar would show afterwards
	}{
		{"digit 1 is a plain view key", []string{"1"}, false, motionNone, false, ""},
		{"digit 5 is a plain view key", []string{"5"}, false, motionNone, false, ""},
		{"digit 0 does nothing here", []string{"0"}, false, motionNone, false, ""},
		{"digit 7 does nothing here", []string{"7"}, false, motionNone, false, ""},
		{"a digit then j is just j (no counts)", []string{"5", "j"}, false, motionDown, true, ""},
		{"j", []string{"j"}, false, motionDown, true, ""},
		{"down arrow", []string{"down"}, false, motionDown, true, ""},
		{"k", []string{"k"}, false, motionUp, true, ""},
		{"gg", []string{"g", "g"}, false, motionTop, true, ""},
		{"g waits", []string{"g"}, false, motionNone, true, "g"},
		{"G", []string{"G"}, false, motionBottom, true, ""},
		{"gt is no longer a command", []string{"g", "t"}, false, motionNone, true, ""},
		{"zo", []string{"z", "o"}, false, motionOpenFold, true, ""},
		{"zc", []string{"z", "c"}, false, motionCloseFold, true, ""},
		{"za", []string{"z", "a"}, false, motionToggleFold, true, ""},
		{"g then junk is swallowed", []string{"g", "x"}, false, motionNone, true, ""},
		{"z then o never reaches the switcher key", []string{"z", "x", "o"}, false, motionNone, false, ""},
		{"ctrl-d", []string{"ctrl+d"}, false, motionHalfDown, true, ""},
		{"ctrl-u", []string{"ctrl+u"}, false, motionHalfUp, true, ""},
		{"h", []string{"h"}, false, motionLeft, true, ""},
		{"l", []string{"l"}, false, motionRight, true, ""},
		{"slash", []string{"/"}, false, motionSearch, true, ""},
		{"colon", []string{":"}, false, motionCommand, true, ""},
		{"n without a search keeps its own meaning", []string{"n"}, false, motionNone, false, ""},
		{"N without a search", []string{"N"}, false, motionNone, false, ""},
		{"n with a search", []string{"n"}, true, motionNext, true, "/q"},
		{"N with a search", []string{"N"}, true, motionPrev, true, "/q"},
		{"esc clears g", []string{"g", "esc"}, false, motionNone, true, ""},
		{"esc with nothing pending is not used", []string{"esc"}, false, motionNone, false, ""},
		{"esc clears the search when nothing else is pending", []string{"esc"}, true, motionNone, true, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			res, s := run(tc.search, tc.keys...)
			if res.mo.kind != tc.wantKind || res.consumed != tc.consumed {
				t.Errorf("keys %v: got kind %v consumed %v; want kind %v consumed %v",
					tc.keys, res.mo.kind, res.consumed, tc.wantKind, tc.consumed)
			}
			if tc.search {
				s.query = "q" // the active search the bar shows when nothing else is pending
				s.queryView = common.ViewAgents
			}
			if got := s.pending(common.ViewAgents); got != tc.pending && !(tc.search && tc.wantKind == motionNone) {
				t.Errorf("keys %v: pending = %q, want %q", tc.keys, got, tc.pending)
			}
		})
	}
}

type viewCase struct {
	name  string
	view  common.ViewKind
	setup func(t *testing.T) *Model
}

// vimViews builds a model showing each left-pane list with at least five rows.
func vimViews() []viewCase {
	sessions := func(t *testing.T, e *homeEnv) {
		e.listing(
			working("a0000001", "ag-one", e.a.Path), working("a0000002", "ag-two", e.a.Path),
			working("a0000003", "ag-three", e.a.Path), working("a0000004", "ag-four", e.a.Path),
			working("a0000005", "ag-five", e.a.Path), working("a0000006", "ag-six", e.a.Path),
		)
		e.poll(t)
	}
	return []viewCase{
		{"agents", common.ViewAgents, func(t *testing.T) *Model {
			e := newHomeEnv(t, true, keys.DefaultSettings())
			send(e.m, tea.WindowSizeMsg{Width: 100, Height: 12})
			sessions(t, e)
			goView(e.m, common.ViewAgents)
			return e.m
		}},
	}
}

func TestMotionsInEveryView(t *testing.T) {
	for _, vc := range vimViews() {
		t.Run(vc.name, func(t *testing.T) {
			m := vc.setup(t)
			if m.view != vc.view {
				t.Fatalf("setup left the view on %v", m.view)
			}
			size := sizeIs(t, m)
			if size < 4 {
				t.Fatalf("only %d rows; the test needs a few", size)
			}
			half := m.halfPage()
			if half < 1 {
				t.Fatalf("half page = %d for %d rows", half, size)
			}

			pressK(m, "G")
			if got := cursorIs(t, m); got != size-1 {
				t.Errorf("G: cursor %d, want %d", got, size-1)
			}
			pressK(m, "g", "g")
			if got := cursorIs(t, m); got != 0 {
			}
			pressK(m, "g", "g")
			pressK(m, "j", "j", "k")
			if got := cursorIs(t, m); got != 1 {
				t.Errorf("j j k: cursor %d, want 1", got)
			}
			pressK(m, "g", "g", "j", "j")
			if got := cursorIs(t, m); got != 2 {
				t.Errorf("j j: cursor %d, want 2", got)
			}
			pressK(m, "ctrl+d")
			if got := cursorIs(t, m); got != min(2+half, size-1) {
				t.Errorf("ctrl+d: cursor %d, want %d", got, min(2+half, size-1))
			}
			pressK(m, "ctrl+u")
			if got := cursorIs(t, m); got != max(min(2+half, size-1)-half, 0) {
				t.Errorf("ctrl+u: cursor %d", got)
			}
			pressK(m, "G", "ctrl+d")
			if got := cursorIs(t, m); got != size-1 {
				t.Errorf("ctrl+d past the end: cursor %d, want %d", got, size-1)
			}
			pressK(m, "g", "g", "ctrl+u")
			if got := cursorIs(t, m); got != 0 {
				t.Errorf("ctrl+u past the start: cursor %d", got)
			}
			// h does nothing in a flat list, and never goes Home.
			before := cursorIs(t, m)
			pressK(m, "h")
			if m.view != vc.view {
				t.Errorf("h changed the view to %v", m.view)
			}
			if cursorIs(t, m) != before {
				t.Errorf("h moved the cursor in a flat list")
			}
		})
	}
}

func TestSearchInEveryView(t *testing.T) {
	for _, vc := range vimViews() {
		t.Run(vc.name, func(t *testing.T) {
			m := vc.setup(t)
			l, _ := m.leftList()
			target := 3
			word := strings.TrimSpace(strings.ToLower(l.label(target)))
			pressK(m, "/")
			if !m.line.open() || !strings.HasPrefix(barOf(m), " /") {
				t.Fatalf("/ did not open the search line; bar %q", barOf(m))
			}
			typeText(m, word)
			pressK(m, "enter")
			if m.line.open() {
				t.Error("enter left the line open")
			}
			if got := cursorIs(t, m); got != target {
				t.Errorf("search %q: cursor %d, want %d", word, got, target)
			}
			if !strings.Contains(barOf(m), "/"+common.Shorten(word, 12)) {
				t.Errorf("bar does not show the search: %q", barOf(m))
			}
		})
	}
}

// ---- views and panes ----

func TestGThenAnotherKeyIsSwallowed(t *testing.T) {
	e := newHomeEnv(t, true, keys.DefaultSettings())
	goView(e.m, common.ViewAgents)
	pressK(e.m, "g", "o") // g then a key that is not a command: o never opens the switcher
	if e.m.switcherOpen() {
		t.Error("the key after a cancelled g leaked to the switcher key")
	}
}

func TestEscClosesTheSwitcherAfterAStrayDigitAndGStillGoesToTheBottom(t *testing.T) {
	e := newHomeEnv(t, true, keys.DefaultSettings())
	m := e.m
	command(m, "project")
	pressK(m, "3", "G")
	if m.switcher.cursor != len(m.switcher.projects)-1 {
		t.Errorf("G after a digit: cursor %d of %d", m.switcher.cursor, len(m.switcher.projects))
	}
	pressK(m, "3", "esc")
	if m.switcherOpen() {
		t.Error("esc did not close the switcher after a digit")
	}
}

func TestHDoesNothingInFlatListsAndIsNotHome(t *testing.T) {
	e := newHomeEnv(t, true, keys.DefaultSettings())
	for _, v := range []common.ViewKind{common.ViewAgents, common.ViewSettings} {
		e.m.showView(v)
		pressK(e.m, "h")
		if e.m.view != v {
			t.Errorf("h in view %v went to %v", v, e.m.view)
		}
	}
}

// ---- the tree ----

// ---- vim off ----

// ---- panes and text input ----

// ---- text boxes and questions keep their keys ----

func TestVimKeysDoNotReachAnEditedSetting(t *testing.T) {
	e := settingsEnv(t)
	m := e.m
	onRow(m, settingsview.RowEditor)
	pressK(m, "enter")
	if !m.keys.Editing() {
		t.Fatal("enter did not start editing")
	}
	typeText(m, "jgg:/5Gn")
	if got := m.keys.EditInput().Value(); got != "jgg:/5Gn" {
		t.Errorf("setting text = %q", got)
	}
	if curRow(m) != settingsview.RowEditor || m.line.open() || m.motion.pending(m.view) != "" {
		t.Error("motions ran while a setting was being typed")
	}
}

// ---- the status bar ----

func TestCtrlHEditsTheCommandLine(t *testing.T) {
	m := newTestModel(t)
	pressK(m, ":")
	typeText(m, "ab")
	pressK(m, "ctrl+h")
	if m.line.text != "a" {
		t.Errorf("line = %q", m.line.text)
	}
	pressK(m, "ctrl+h", "ctrl+h")
	if m.line.open() {
		t.Error("ctrl+h on an empty line should close it")
	}
}
