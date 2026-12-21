package app

import (
	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/common"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// These tests use the fake tmux only. FAKE_TMUX_CAPTURE is the file its
// capture-pane call prints.

// previewEnv is a desk with two tmux agents and one plain terminal.
type previewEnv struct {
	*deskEnv
	capture string // the file the fake prints for capture-pane
}

func newPreviewEnv(t *testing.T) *previewEnv {
	t.Helper()
	e := &previewEnv{deskEnv: newDeskEnv(t)}
	e.capture = filepath.Join(t.TempDir(), "capture.txt")
	t.Setenv("FAKE_TMUX_CAPTURE", e.capture)
	e.setScreen("hello from the pane\n")
	e.hostInTmux("arbor-live-one", 400, 500)
	e.hostInTmux("arbor-live-two", 600, 700)
	e.listing(
		interactive("i0000001", "x", e.a.Path, 500, "working", "busy"),
		interactive("i0000002", "y", e.a.Path, 700, "working", "busy"),
		interactive("i0000003", "plain-terminal", e.a.Path, 900, "working", "busy"),
		working("bg000001", "arbor-bg", e.a.Path), // not in tmux: a terminal row, never captured
	)
	// One poll on the one screen: the rows exist, the cursor is on the
	// project's heading, and no capture has run.
	e.m.agents.PointAgentsAt("head:" + e.a.ID)
	e.pollAndSettle(t)
	return e
}

// setScreen is what the fake's pane shows from now on.
func (e *previewEnv) setScreen(text string) {
	if err := os.WriteFile(e.capture, []byte(text), 0o644); err != nil {
		panic(err)
	}
}

// pollAndSettle runs one poll and delivers the answers of everything it
// started (the detail read, the capture), like Bubbletea would.
func (e *previewEnv) pollAndSettle(t *testing.T) {
	t.Helper()
	next := e.poll(t)
	for _, msg := range messages(next) {
		if _, ok := msg.(agentsview.ClaudeTickMsg); ok {
			continue // the next poll is not part of this one
		}
		e.m.Update(msg)
	}
}

// key presses a key and delivers the answers of the commands it started (the
// immediate capture after the selection changed), like Bubbletea would.
func (e *previewEnv) key(name string) {
	_, cmd := e.m.Update(keyMsg(name))
	feed(e.m, cmd)
}

// pick opens the Agents view and moves the cursor onto the named row, one key
// at a time.
func (e *previewEnv) pick(t *testing.T, name string) {
	t.Helper()
	goView(e.m, common.ViewAgents)
	e.m.agents.Inner().OtherOpen = true // Other starts folded; these tests look inside it
	e.m.agents.PointAgentsAt("head:" + e.a.ID)
	for i := 0; i < 30; i++ {
		if row, ok := e.m.agents.CursorRow(); ok && row.Name == name {
			return
		}
		e.key("j")
	}
	t.Fatalf("could not select %q; rows: %v", name, rowNames(e.m))
}

func (e *previewEnv) captures(t *testing.T) [][]string { return e.tmuxCallsNamed(t, "capture-pane") }

func TestPreviewReadsTheSelectedTmuxAgentsScreenButDoesNotDrawIt(t *testing.T) {
	e := newPreviewEnv(t)
	e.pick(t, "arbor-live-one") // the capture runs right away, without waiting for a poll

	caps := e.captures(t)
	if len(caps) != 1 {
		t.Fatalf("capture-pane ran %d times, want 1: %q", len(caps), caps)
	}
	// The agent's own pane is read by id (not the session's active pane), once,
	// for both the screen and the prompt options (answer.go).
	want := []string{"capture-pane", "-p", "-t", "%400", "-S", "-60"}
	if strings.Join(caps[0], " ") != strings.Join(want, " ") {
		t.Errorf("capture args = %q, want %q", caps[0], want)
	}
	view := ansi.Strip(e.m.View())
	// The pane is still read, but its text is not drawn (v shows the real one).
	if strings.Contains(view, "Screen") || strings.Contains(view, "hello from the pane") {
		t.Errorf("the view draws the screen:\n%s", view)
	}
	if e.m.agents.Inner().Preview.Text == "" {
		t.Error("the capture was not kept for prompt and quiet detection")
	}
}

// A new selection is read at once; after that only the poll reads again.
func TestPreviewRefreshesOnTheSelectionAndThenOnlyOnThePoll(t *testing.T) {
	e := newPreviewEnv(t)
	e.pick(t, "arbor-live-one")
	if n := len(e.captures(t)); n != 1 {
		t.Fatalf("after selecting: %d captures, want 1", n)
	}
	// The same selection shown again, a resize and drawing never capture.
	goView(e.m, common.ViewAgents)
	send(e.m, tea.WindowSizeMsg{Width: 100, Height: 30})
	e.m.View()
	if n := len(e.captures(t)); n != 1 {
		t.Errorf("a key or a redraw captured: %d captures, want 1", n)
	}
	e.setScreen("a newer screen\n")
	e.pollAndSettle(t)
	if n := len(e.captures(t)); n != 2 {
		t.Errorf("after the second poll: %d captures, want 2", n)
	}
	if got := e.m.agents.Inner().Preview.Text; !strings.Contains(got, "a newer screen") {
		t.Errorf("the second poll did not refresh the kept screen: %q", got)
	}
}

func TestPreviewOnlyForTheSelectedMappedRow(t *testing.T) {
	e := newPreviewEnv(t)
	// An unmapped row (a background session, then a plain terminal) is never
	// captured, and neither does the poll capture another agent in its place.
	e.pick(t, "arbor-live-two")
	before := len(e.captures(t))
	e.key("j")
	if row, _ := e.m.agents.CursorRow(); row.Name != "arbor-bg" {
		t.Fatalf("j from arbor-live-two landed on %q, want arbor-bg; rows: %v", row.Name, rowNames(e.m))
	}
	e.pollAndSettle(t)
	if n := len(e.captures(t)); n != before {
		t.Errorf("an unmapped row was captured: %q", e.captures(t)[before:])
	}
	e.pick(t, "plain-terminal") // passes over the two tmux agents on the way down
	before = len(e.captures(t))
	e.pollAndSettle(t)
	if n := len(e.captures(t)); n != before {
		t.Errorf("the poll captured while a plain terminal was selected: %q", e.captures(t))
	}
	// A tmux agent that is not selected is not captured: the poll reads only
	// the selected one.
	e.pick(t, "arbor-live-two")
	before = len(e.captures(t))
	e.pollAndSettle(t)
	caps := e.captures(t)
	if len(caps) != before+1 {
		t.Fatalf("the poll made %d captures, want 1", len(caps)-before)
	}
	if got := caps[len(caps)-1][3]; got != "%600" { // the pane arbor-live-two's agent runs in
		t.Errorf("captured %q, which is not the selected agent", got)
	}
}

// With a permission prompt listed for the selected agent, a digit alone types
// nothing: answering needs the A key first.
func TestADigitWithOptionsListedTypesNothing(t *testing.T) {
	e := newPreviewEnv(t)
	e.setScreen(" Do you want to proceed?\n ❯ 1. Yes\n   2. No\n Esc to cancel · Tab to amend\n")
	e.pick(t, "arbor-live-one")
	if p := e.m.agents.Inner().Preview.Prompt; !p.Answerable() {
		t.Fatalf("the prompt was not read: %+v", p)
	}
	press(e.m, "1")
	if e.m.view != common.ViewAgents {
		t.Errorf("view = %v, want the one screen", e.m.view)
	}
	for _, c := range e.tmuxCallsNamed(t, "send-keys") {
		t.Errorf("a key was typed: %q", c)
	}
}

func TestPreviewIsDroppedWhenTheSelectionChanges(t *testing.T) {
	e := newPreviewEnv(t)
	e.pick(t, "arbor-live-one")
	if e.m.agents.Inner().Preview.Text == "" {
		t.Fatal("no preview to drop")
	}
	press(e.m, "j") // moves to the next row; the new read has not come back yet
	if p := e.m.agents.Inner().Preview; p.Name != "" || p.Text != "" {
		t.Errorf("the preview stayed after the cursor moved: %+v", p)
	}
	if view := ansi.Strip(e.m.View()); strings.Contains(view, "hello from the pane") {
		t.Errorf("the old screen is still drawn:\n%s", view)
	}
}

func TestALateCaptureForAnotherAgentIsDiscarded(t *testing.T) {
	e := newPreviewEnv(t)
	e.pick(t, "arbor-live-one")
	e.m.agents.Inner().Preview.Busy = true
	e.m.Update(agentsview.PreviewMsg{Name: "arbor-live-two", Text: "wrong agent"})
	if e.m.agents.Inner().Preview.Text != "" || e.m.agents.Inner().Preview.Busy {
		t.Errorf("a late answer was kept: %+v", e.m.agents.Inner().Preview)
	}
}

func TestPreviewNeverLetsAnEscapeSequenceThrough(t *testing.T) {
	e := newPreviewEnv(t)
	e.setScreen("before \x1b]52;c;ZXZpbA==\x07 after \x1b[2J\x1b]0;owned\x07 ‮RTL\ttab\r\n")
	e.pick(t, "arbor-live-one")
	e.pollAndSettle(t)
	if strings.Contains(e.m.agents.Inner().Preview.Text, "\x1b") || strings.Contains(e.m.agents.Inner().Preview.Text, "\x07") {
		t.Errorf("the stored text has a control character: %q", e.m.agents.Inner().Preview.Text)
	}
	if !strings.Contains(e.m.agents.Inner().Preview.Text, "before") {
		t.Fatalf("the screen was not kept: %q", e.m.agents.Inner().Preview.Text)
	}
	view := e.m.View()
	for _, bad := range []string{"\x1b]52", "\x1b]0;", "\x07", "\x1b[2J", "‮"} {
		if strings.Contains(view, bad) {
			t.Errorf("View() contains %q", bad)
		}
	}
}

func TestPreviewFallsBackWhenTmuxIsMissingOrFails(t *testing.T) {
	e := newPreviewEnv(t)
	e.pick(t, "arbor-live-one")
	e.pollAndSettle(t)
	if e.m.agents.Inner().Preview.Text == "" {
		t.Fatal("no preview")
	}
	e.m.Update(agentsview.PreviewMsg{Name: "arbor-live-one", Err: os.ErrNotExist})
	view := ansi.Strip(e.m.View())
	if strings.Contains(view, "Screen") || !strings.Contains(view, "arbor-live-one") {
		t.Errorf("after a failed capture the details should fall back:\n%s", view)
	}
	// The screen comes back with the next poll...
	e.pollAndSettle(t)
	if e.m.agents.Inner().Preview.Text == "" {
		t.Fatal("the preview did not come back")
	}
	// ...and when the tmux program vanishes while it is showing, it goes away
	// instead of staying as a stale screen.
	e.desk.TmuxBin = "/no/such/tmux"
	e.pollAndSettle(t)
	if e.m.agents.Inner().Preview.Text != "" {
		t.Error("the stored screen survived a missing tmux")
	}
	if view := ansi.Strip(e.m.View()); strings.Contains(view, "Screen") {
		t.Errorf("a Screen section without tmux:\n%s", view)
	}
}

// The text of a pane is on screen only: no file in the project, the home
// folder or the user's folder ever holds it.
func TestPreviewIsNeverWrittenToDisk(t *testing.T) {
	e := newPreviewEnv(t)
	const marker = "PANE-SECRET-4f1c9"
	e.setScreen("line " + marker + "\n")
	e.pick(t, "arbor-live-one")
	e.pollAndSettle(t)
	e.pollAndSettle(t)
	e.key("j")
	for _, root := range []string{e.ws.Home(), e.userHome, e.a.Path, e.b.Path} {
		filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
			if err != nil || info.IsDir() {
				return nil
			}
			data, _ := os.ReadFile(path)
			if strings.Contains(string(data), marker) {
				t.Errorf("the pane text was written to %s", path)
			}
			return nil
		})
	}
}

func TestPreviewDrawsNoScreenAndFitsAt80x24And120x40(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {120, 40}} {
		e := newPreviewEnv(t)
		send(e.m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		var screen []string
		for i := 0; i < 70; i++ {
			screen = append(screen, "row "+strings.Repeat("x", i*3)+" end")
		}
		screen = append(screen, "LAST-LINE-OF-SCREEN")
		e.setScreen(strings.Join(screen, "\n") + "\n\n\n")
		e.pick(t, "arbor-live-one")
		e.pollAndSettle(t)
		view := e.m.View()
		checkScreen(t, view, size[0], size[1])
		text := ansi.Strip(view)
		if strings.Contains(text, "LAST-LINE-OF-SCREEN") || strings.Contains(text, "Screen") {
			t.Errorf("%dx%d: the screen is drawn:\n%s", size[0], size[1], text)
		}
		if !strings.Contains(e.m.agents.Inner().Preview.Text, "LAST-LINE-OF-SCREEN") {
			t.Errorf("%dx%d: the capture was not kept", size[0], size[1])
		}
	}
}
