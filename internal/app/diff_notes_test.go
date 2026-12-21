package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/gitwork"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// Notes on lines of a diff (agentsview/diff_notes.go), through the whole
// program with the fake tmux and a real worktree: Tab gives the diff the
// keys, Enter writes a note on the line or the range, Ctrl+S sends all of
// them as one message, the way a reply goes.

const notesWorkingScreen = treeIdleScreen + "✻ Working (3s · esc to interrupt)\n"

// notesScreens makes the agent's pane show these screens, one per capture
// from now on (the last one repeats).
func (e *diffEnv) notesScreens(t *testing.T, screens ...string) {
	t.Helper()
	dir := t.TempDir()
	for i, s := range screens {
		if err := os.WriteFile(filepath.Join(dir, "_400."+strconv.Itoa(i+1)), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("FAKE_TMUX_CAPDIR", dir)
}

// typeKeys types text one key at a time, drawing the screen first, as a
// person does after looking at it.
func (e *diffEnv) typeKeys(text string) {
	e.m.View()
	for _, r := range text {
		e.key(string(r))
	}
	e.m.View()
}

// pressDrawn draws the screen, then presses the key, and runs what follows
// from it (a read, then the send) the way Bubble Tea would.
func (e *diffEnv) pressDrawn(keys ...string) {
	for _, k := range keys {
		e.m.View()
		_, cmd := e.m.Update(keyMsg(k))
		cmds := []tea.Cmd{cmd}
		for i := 0; len(cmds) > 0 && i < 8; i++ {
			var next []tea.Cmd
			for _, c := range cmds {
				next = append(next, feed(e.m, c)...)
			}
			cmds = next
		}
	}
	e.m.View()
}

// pasted is the text of every paste into the agent's pane, line breaks back.
func (e *diffEnv) pasted(t *testing.T) []string {
	t.Helper()
	var out []string
	for _, c := range e.tmuxCallsNamed(t, "set-buffer") {
		for i, a := range c {
			if a == "--" && i+1 < len(c) {
				out = append(out, strings.ReplaceAll(c[i+1], "\x1e", "\n"))
			}
		}
	}
	return out
}

// notesOnTwoPlaces opens the fork-point diff of the agent, writes a note on
// the added line of tracked.txt and one on new.go's line and the range
// around tracked.txt's change, and returns the message they make.
func notesOnTwoPlaces(t *testing.T, e *diffEnv) string {
	t.Helper()
	e.pick(t, "arbor-live-one")
	e.D()
	e.pressDrawn("tab")
	if !strings.Contains(e.view(), "Ctrl+S send") {
		t.Fatalf("Tab did not give the diff the keys:\n%s", e.view())
	}
	// The diff: new.go first (one added line), then tracked.txt's hunk:
	// " one", "-two", "+TWO changed", " three". The cursor starts on the
	// first line a note can be on: new.go's.
	e.pressDrawn("enter")
	e.typeKeys("say why this file is new")
	e.pressDrawn("enter")
	// A range in tracked.txt: from " one" to "+TWO changed".
	e.pressDrawn("j", "v", "j", "j", "enter")
	e.typeKeys("keep it lowercase")
	e.m.View()
	e.key("ctrl+j")
	e.typeKeys("like the rest")
	e.pressDrawn("enter")
	if v := e.view(); !strings.Contains(v, "2 notes ·") {
		t.Fatalf("the footer does not count two notes:\n%s", v)
	}
	fork := e.node.ForkPoint[:7]
	return "2 notes on your changes, from the diff against the fork point (" + fork + "):\n" +
		"\n" +
		"1. new.go, line 1\n" +
		"   + package agentmade\n" +
		"   Note: say why this file is new\n" +
		"\n" +
		"2. tracked.txt, lines 1-2, and removed line 2 (old numbering)\n" +
		"     one\n" +
		"   - two\n" +
		"   + TWO changed\n" +
		"   Note: keep it lowercase\n" +
		"   like the rest"
}

func TestNotesOnALineAndARangeEditedThenSentAsOneExactMessage(t *testing.T) {
	e := newDiffEnv(t)
	want := notesOnTwoPlaces(t, e)
	// Change the first note: n/N go to it, Enter opens it with its text.
	e.pressDrawn("N", "enter")
	e.typeKeys(" (a new file needs a line in the README)")
	e.pressDrawn("enter")
	want = strings.Replace(want, "say why this file is new", "say why this file is new (a new file needs a line in the README)", 1)
	e.notesScreens(t, treeIdleScreen, treeIdleScreen, "\n────────────────────────────────\n❯ [Pasted text #1 +11 lines]\n────────────────────────────────\n  ? for shortcuts\n")
	e.pressDrawn("ctrl+s")
	got := e.pasted(t)
	if len(got) != 1 || got[0] != want {
		t.Fatalf("pasted %q\n--- want ---\n%s", got, want)
	}
	if !strings.HasPrefix(e.m.notice, "Sent 2 notes to arbor-live-one") {
		t.Errorf("notice %q", e.m.notice)
	}
	if v := e.view(); strings.Contains(v, "2 notes ·") || strings.Contains(v, "• 1") {
		t.Errorf("the sent notes are still shown:\n%s", v)
	}
}

func TestNotesForAWorkingAgentAreHeldWithTheExactText(t *testing.T) {
	e := newDiffEnv(t)
	want := notesOnTwoPlaces(t, e)
	e.notesScreens(t, notesWorkingScreen)
	e.pressDrawn("ctrl+s")
	if got := e.pasted(t); len(got) != 0 {
		t.Fatalf("typed into a working agent: %q", got)
	}
	if !strings.HasPrefix(e.m.notice, "Held 2 notes for arbor-live-one") {
		t.Errorf("notice %q", e.m.notice)
	}
	all, problem := e.ws.LoadHeld()
	if problem != "" {
		t.Fatal(problem)
	}
	var held []workspace.HeldMessage
	for _, h := range all {
		held = append(held, h)
	}
	if len(held) != 1 || held[0].Text != want || held[0].Agent != "arbor-live-one" || held[0].Pane != "%400" {
		t.Fatalf("held %+v\n--- want text ---\n%s", held, want)
	}
	// A second Ctrl+S with notes written meanwhile is refused: the held
	// message is not added to.
	e.pressDrawn("g", "enter")
	e.typeKeys("one more")
	e.pressDrawn("enter", "ctrl+s")
	if !strings.Contains(e.m.notice, "already has a held message; r on arbor-live-one to see it") {
		t.Errorf("notice %q", e.m.notice)
	}
}

func TestNotesKeysNeedTheDiffDrawnFirst(t *testing.T) {
	e := newDiffEnv(t)
	oneOnAt(e.m, 120, 40)
	e.pick(t, "arbor-live-one")
	e.D()
	e.m.View()
	e.key("tab")
	if !e.m.agents.NotesTakeKeys() {
		t.Fatalf("Tab in the drawn diff did not give it the keys; notice %q", e.m.notice)
	}
	// The panel changed (it has the keys now) and is not drawn yet: a key
	// typed this instant is not taken.
	e.key("enter")
	if e.m.agents.NoteBoxOpen() {
		t.Fatal("Enter opened a note box before the notes were drawn")
	}
	e.m.View()
	e.key("enter")
	if !e.m.agents.NoteBoxOpen() {
		t.Fatalf("Enter on the drawn notes opened no box; notice %q", e.m.notice)
	}
}

// notesView is how many notes the diff's footer counts ("" for none).
func (e *diffEnv) notesCounted() string {
	v := e.view()
	for _, w := range []string{"1 note ·", "2 notes ·", "3 notes ·"} {
		if strings.Contains(v, w) {
			return w
		}
	}
	return ""
}

// r typed while the diff has the keys is the diff's, not the list's: it
// never starts the "r did nothing" state, and the Enter after it opens the
// note box.
func TestRInTheNotesIsNotTheListsR(t *testing.T) {
	e := newDiffEnv(t)
	oneOnAt(e.m, 120, 40)
	e.pick(t, "arbor-live-one")
	e.D()
	e.pressDrawn("tab")
	e.m.letterHold = true // as the real program has it
	if !e.m.agents.NotesTakeKeys() {
		t.Fatalf("Tab did not give the diff the keys: %q", e.m.notice)
	}
	e.m.View()
	e.m.Update(keyMsg("r")) // what it starts is not run: the state's silence must not end it here
	if !e.m.agents.NotesTakeKeys() {
		t.Fatalf("r took the keys from the diff: %q", e.m.notice)
	}
	if e.m.replyHeld.on || strings.Contains(e.m.notice, "r did nothing") {
		t.Fatalf("r in the notes started the list's r state: %q", e.m.notice)
	}
	e.m.View()
	e.m.Update(keyMsg("enter"))
	if !e.m.agents.NoteBoxOpen() {
		t.Errorf("Enter after r opened no note box; notice %q", e.m.notice)
	}
}

// Every refusal keeps the notes and says so.
func TestNotesRefusalsKeepTheNotes(t *testing.T) {
	e := newDiffEnv(t)
	notesOnTwoPlaces(t, e)
	kept := func(what string) {
		t.Helper()
		if !strings.Contains(e.m.notice, "Your notes are kept") || e.notesCounted() != "2 notes ·" || len(e.pasted(t)) != 0 {
			t.Fatalf("%s: notice %q, %q, pasted %q", what, e.m.notice, e.notesCounted(), e.pasted(t))
		}
	}
	e.notesScreens(t, treePermScreen) // asking a question
	e.pressDrawn("ctrl+s")
	kept("a question on screen")

	e.m.agents.Inner().Answer.Busy = true // a reply being typed
	e.pressDrawn("ctrl+s")
	if !strings.Contains(e.m.notice, "still being typed") {
		t.Errorf("notice %q", e.m.notice)
	}
	kept("a reply under way")
	e.m.agents.Inner().Answer.Busy = false

	// A second Ctrl+S while the first one's look is under way.
	e.m.View()
	e.m.Update(keyMsg("ctrl+s")) // its look is not run yet
	e.pressDrawn("ctrl+s")
	if !strings.Contains(e.m.notice, "Still sending the notes") {
		t.Errorf("second Ctrl+S: %q", e.m.notice)
	}
}

// A reply under way when the look before the send comes back: the notes
// never go over it, and its text is never handed back as theirs.
func TestNotesLookThatFindsAReplyUnderWayRefuses(t *testing.T) {
	e := newDiffEnv(t)
	notesOnTwoPlaces(t, e)
	e.notesScreens(t, treeIdleScreen)
	e.m.View()
	_, look := e.m.Update(keyMsg("ctrl+s"))
	// A real reply is started and is being sent while the notes' look runs.
	e.pressDrawn("esc", "r")
	if !e.m.agents.ReplyOpen() {
		t.Fatalf("r opened no reply box: %q", e.m.notice)
	}
	e.typeKeys("a real reply")
	_, reply := e.m.Update(keyMsg("enter"))
	if a := e.m.agents.Inner().Answer; !a.Busy || a.Sending == nil {
		t.Fatalf("the reply is not being sent: busy %v", a.Busy)
	}
	for _, msg := range messages(look) {
		e.m.Update(msg)
	}
	if !strings.Contains(e.m.notice, "A reply to arbor-live-one is still being sent") || !strings.Contains(e.m.notice, "Your notes are kept") {
		t.Errorf("notice %q", e.m.notice)
	}
	if a := e.m.agents.Inner().Answer; e.m.agents.ReplyOpen() || a.Kept != nil || a.Sending == nil || a.Sending.Text != "a real reply" {
		t.Fatalf("the reply's text was handed back or lost: box %v, kept %v", e.m.agents.ReplyOpen(), a.Kept != nil)
	}
	for _, msg := range messages(reply) {
		e.m.Update(msg)
	}
	if got := e.pasted(t); len(got) != 1 || got[0] != "a real reply" {
		t.Errorf("pasted %q, want only the reply", got)
	}
	if e.notesCounted() != "2 notes ·" {
		t.Errorf("the notes went: %q", e.notesCounted())
	}
}

// A paste that was not seen to go may be in the agent's box: the notes stay,
// the next Ctrl+S asks, and the one after sends.
func TestNotesMaybeInTheBoxAskBeforeGoingAgain(t *testing.T) {
	e := newDiffEnv(t)
	want := notesOnTwoPlaces(t, e)
	e.notesScreens(t, treeIdleScreen) // the paste never shows
	e.pressDrawn("ctrl+s")
	if !strings.Contains(e.m.notice, "Ctrl+S asks before sending them again") || e.notesCounted() != "2 notes ·" {
		t.Fatalf("notice %q, %q", e.m.notice, e.notesCounted())
	}
	pastes := len(e.pasted(t))
	e.pressDrawn("ctrl+s")
	if !strings.Contains(e.m.notice, "may already be in arbor-live-one's input box") || len(e.pasted(t)) != pastes {
		t.Fatalf("second Ctrl+S did not ask: %q", e.m.notice)
	}
	e.notesScreens(t, treeIdleScreen, treeIdleScreen, "\n────────────────────────────────\n❯ [Pasted text #1 +11 lines]\n────────────────────────────────\n  ? for shortcuts\n")
	e.pressDrawn("ctrl+s")
	got := e.pasted(t)
	if len(got) != pastes+1 || got[len(got)-1] != want || !strings.HasPrefix(e.m.notice, "Sent 2 notes") {
		t.Errorf("third Ctrl+S: %q, notice %q", got, e.m.notice)
	}
}

// failHide is a live view whose put back fails.
type failHide struct{ *fakeShown }

func (f failHide) Hide(context.Context) error { return errors.New("tmux said no") }

// An agent shown beside Arbor is put back first and then gets the notes;
// when it can't be put back nothing is sent.
func TestNotesToAnAgentBesideArborPutItBackFirst(t *testing.T) {
	e := newDiffEnv(t)
	want := notesOnTwoPlaces(t, e)
	fail := failHide{&fakeShown{origins: map[string]string{"%400": "desk:1.0"}}}
	e.m.agents.UseLiveSidebar(fail)
	e.notesScreens(t, treeIdleScreen)
	e.pressDrawn("ctrl+s")
	if !strings.Contains(e.m.notice, "could not be put back") || !strings.Contains(e.m.notice, "Your notes are kept") || len(e.pasted(t)) != 0 {
		t.Fatalf("notice %q, pasted %q", e.m.notice, e.pasted(t))
	}
	shown := &fakeShown{origins: map[string]string{"%400": "desk:1.0"}}
	e.m.agents.UseLiveSidebar(shown)
	e.notesScreens(t, treeIdleScreen, treeIdleScreen, "\n────────────────────────────────\n❯ [Pasted text #1 +11 lines]\n────────────────────────────────\n  ? for shortcuts\n")
	e.pressDrawn("ctrl+s")
	if shown.hides != 1 {
		t.Errorf("put back %d times", shown.hides)
	}
	if got := e.pasted(t); len(got) != 1 || got[0] != want {
		t.Errorf("pasted %q", got)
	}
}

// Another window held a message for the agent meanwhile: the notes are not
// held, no box opens with their text, nothing is kept for r, and they stay.
func TestNotesHoldThatClashesOpensNoBox(t *testing.T) {
	e := newDiffEnv(t)
	notesOnTwoPlaces(t, e)
	row, _ := e.m.agents.CursorRow()
	other := workspace.HeldMessage{ID: workspace.NewHeldID(), State: workspace.HeldWaiting, Project: row.ProjectID, Agent: "arbor-live-one", Shown: "arbor-live-one", Program: "claude", Pane: "%400", PID: 500, Text: "from the other window", At: time.Now().UTC()}
	if _, err := e.ws.ChangeHeld(func(all map[string]workspace.HeldMessage) {
		all[workspace.HeldKey(row.ProjectID, "arbor-live-one")] = other
	}); err != nil {
		t.Fatal(err)
	}
	e.notesScreens(t, notesWorkingScreen)
	e.pressDrawn("ctrl+s")
	if !strings.Contains(e.m.notice, "already has a held message") || !strings.Contains(e.m.notice, "Your notes are kept") {
		t.Errorf("notice %q", e.m.notice)
	}
	if e.m.agents.ReplyOpen() || e.m.agents.Inner().Answer.Kept != nil {
		t.Error("the notes' text went into a reply box or was kept for r")
	}
	all, _ := e.ws.LoadHeld()
	if len(all) != 1 || all[workspace.HeldKey(row.ProjectID, "arbor-live-one")].Text != "from the other window" {
		t.Errorf("held %+v", all)
	}
	if e.notesCounted() != "2 notes ·" {
		t.Errorf("the notes went: %q", e.notesCounted())
	}
}

// listUntouched fails when a key ran on the list: the cursor moved, a box
// opened or something was sent.
func listUntouched(t *testing.T, e *diffEnv, before string) {
	t.Helper()
	after, _ := e.m.agents.CursorRow()
	if after.Key != before || e.m.agents.ReplyOpen() || e.m.agents.NoteBoxOpen() || len(e.sent(t)) != 0 {
		t.Fatalf("keys ran: cursor %q -> %q, reply open %v, sent %q, notice %q", before, after.Key, e.m.agents.ReplyOpen(), e.sent(t), e.m.notice)
	}
}

// listActs counts what the list could have done to agents: every tmux call
// but those that only read (a poll's lists, a screen's capture).
func (e *diffEnv) listActs(t *testing.T) int {
	t.Helper()
	n := 0
	for _, c := range e.tmuxCalls(t) {
		switch name := c[0]; {
		case strings.HasPrefix(name, "list-"), strings.HasPrefix(name, "show-"),
			name == "capture-pane", name == "display-message", name == "has-session":
		default:
			n++
		}
	}
	return n
}

// notesClock turns on the real program's key rules and a clock for them,
// with the one-screen panel, on the agent with the worktree.
func notesClock(t *testing.T, e *diffEnv) *time.Time {
	t.Helper()
	oneOnAt(e.m, 120, 40)
	e.pick(t, "arbor-live-one")
	now := time.Now()
	e.m.keyClock = func() time.Time { return now }
	e.m.letterHold = true
	e.m.View()
	return &now
}

// typeAtPace types keys a second apart, drawing before each, as a person
// does; a letter held a moment to see what comes behind it is let go.
func typeAtPace(e *diffEnv, now *time.Time, keys ...string) {
	for _, k := range keys {
		*now = now.Add(time.Second)
		e.m.View()
		e.m.Update(keyMsg(k))
		if e.m.burstGroup.on {
			e.m.Update(burstFlushMsg{seq: e.m.burstGroup.seq})
		}
	}
	e.m.View()
}

// pressD presses D and returns the diff's read, not run.
func pressD(e *diffEnv) tea.Cmd {
	_, read := e.m.Update(keyMsg("D"))
	if e.m.burstGroup.on { // a lone letter waits for the rest of its read
		_, read = e.m.Update(burstFlushMsg{seq: e.m.burstGroup.seq})
	}
	return read
}

// land runs a diff's read; change, when set, changes its answer first.
func land(e *diffEnv, read tea.Cmd, change func(*agentsview.DiffMsg)) {
	for _, msg := range messages(read) {
		if d, ok := msg.(agentsview.DiffMsg); ok && change != nil {
			change(&d)
			msg = d
		}
		e.m.Update(msg)
	}
}

func noChanges(d *agentsview.DiffMsg) { d.Files, d.Result = nil, &gitwork.DiffResult{} }
func readFails(d *agentsview.DiffMsg) { d.Err = errors.New("git broke") }

// The ways to give the diff the keys. Each leaves the read, when it has not
// landed yet, to the caller.
var notesEntries = []struct {
	name string
	give func(e *diffEnv, now *time.Time) (read tea.Cmd)
}{
	{"Tab on the drawn diff", func(e *diffEnv, now *time.Time) tea.Cmd {
		land(e, pressD(e), nil)
		typeAtPace(e, now, "tab")
		return nil
	}},
	{"Tab while it is read", func(e *diffEnv, now *time.Time) tea.Cmd {
		read := pressD(e)
		e.m.View()
		e.m.Update(keyMsg("tab"))
		return read
	}},
	{"D and Tab in one read", func(e *diffEnv, now *time.Time) tea.Cmd {
		_, held := e.m.Update(keyMsg("D")) // held a moment as a lone letter
		_, read := e.m.Update(keyMsg("tab"))
		return tea.Batch(held, read)
	}},
	{"Tab on a diff with no changes", func(e *diffEnv, now *time.Time) tea.Cmd {
		land(e, pressD(e), noChanges)
		typeAtPace(e, now, "tab")
		return nil
	}},
	{"Tab on a diff that could not be read", func(e *diffEnv, now *time.Time) tea.Cmd {
		land(e, pressD(e), readFails)
		typeAtPace(e, now, "tab")
		return nil
	}},
}

// notesScene is a list with an agent Arbor started in tmux, with a diff (the
// child of newFoldScene): d asks to delete it, y deletes it, Enter shows it
// beside Arbor. The real program's key rules are on, with a clock.
func notesScene(t *testing.T) (*diffEnv, *time.Time) {
	t.Helper()
	s := newFoldScene(t, false, false, true)
	s.inTmux(t, "arbor-live-home")
	t.Setenv("FAKE_TMUX_PANEINFO", "child-tmux\tclaude\t400\tclaude")
	e := &diffEnv{previewEnv: &previewEnv{deskEnv: s.deskEnv}, node: s.child, wt: s.cwt}
	now := time.Now()
	e.m.keyClock = func() time.Time { return now }
	e.m.letterHold = true
	e.m.View()
	return e, &now
}

// The ways the diff can lose the keys without the person pressing Esc or Tab.
// After each the cursor is on the agent where d, y and Enter would act.
var notesLosses = []struct {
	name string
	lose func(t *testing.T, e *diffEnv)
}{
	{"a click on another row, then on the agent again", func(t *testing.T, e *diffEnv) {
		e.m.agents.SetCursorKey("claude:pppp1111")
		e.m.Update(burstFlushMsg{seq: -1}) // any message: the diff is gone
		e.m.agents.SetCursorKey("claude:cccc2222")
	}},
	{"the diff was put away", func(t *testing.T, e *diffEnv) {
		e.m.agents.Inner().Diff.Mode = 0
	}},
}

// heldKeysDoNothing types keys one at a time, drawn first, as a person does,
// while the keys are held, and fails at the first one that acts: d asking to
// delete the agent, y deleting it, Enter showing it beside Arbor, Tab ending
// the hold, j moving the cursor, anything started or run in tmux.
func heldKeysDoNothing(t *testing.T, e *diffEnv, now *time.Time, keys ...string) {
	t.Helper()
	before, _ := e.m.agents.CursorRow()
	rows, calls := len(e.m.agents.AgentRows()), len(e.tmuxCalls(t))
	for _, k := range keys {
		*now = now.Add(time.Second)
		e.m.View()
		_, cmd := e.m.Update(keyMsg(k))
		after, _ := e.m.agents.CursorRow()
		switch {
		case cmd != nil:
			t.Fatalf("%q started something: %q", k, e.m.notice)
		case e.m.tv.StopPending(), e.m.tv.ConfirmOpen():
			t.Fatalf("%q asked about an agent: %q", k, e.m.notice)
		case len(e.tmuxCalls(t)) != calls:
			t.Fatalf("%q ran tmux: %q", k, e.tmuxCalls(t)[calls:])
		case e.m.agents.IsShown():
			t.Fatalf("%q showed an agent beside Arbor", k)
		case after.Key != before.Key || len(e.m.agents.AgentRows()) != rows:
			t.Fatalf("%q moved the list: %q -> %q", k, before.Key, after.Key)
		case e.m.agents.ReplyOpen(), e.m.agents.PromptOpen(), e.m.agents.NoteBoxOpen():
			t.Fatalf("%q opened a box: %q", k, e.m.notice)
		case !e.m.agents.NotesTakeKeys():
			t.Fatalf("%q ended the hold: %q", k, e.m.notice)
		}
	}
}

// Every way to give the diff the keys, then every way for it to lose them:
// d, y, Enter, Tab and j each typed on its own never act on the list, with
// the cursor on an agent where each of them would act; the bottom line says
// what happened and to press Esc, also after other messages, without hiding
// what they say; and only Esc gives the list the keys back.
func TestNotesKeysNeverReachTheListUntilEsc(t *testing.T) {
	for _, in := range notesEntries {
		for _, out := range notesLosses {
			for _, readFirst := range []bool{true, false} {
				name := in.name + ", " + out.name
				if !readFirst {
					name += ", before the read lands"
				}
				t.Run(name, func(t *testing.T) {
					e, now := notesScene(t)
					read := in.give(e, now)
					if !e.m.agents.NotesTakeKeys() {
						t.Fatalf("Tab did not give the diff the keys: %q", e.m.notice)
					}
					if !readFirst && read == nil {
						t.Skip("this way has no read left")
					}
					if readFirst {
						typeAtPace(e, now, "x") // typed while it is read: ignored
						land(e, read, nil)
						read = nil
					}
					out.lose(t, e)
					if row, _ := e.m.agents.CursorRow(); row.Key != "claude:cccc2222" {
						t.Fatalf("the cursor is on %q", row.Key)
					}
					*now = now.Add(10 * time.Second)
					heldKeysDoNothing(t, e, now, "d", "y", "enter", "tab", "j")
					if read != nil {
						land(e, read, nil) // the read lands after the diff lost the keys
					}
					e.m.Update(burstFlushMsg{seq: -1}) // any message
					if !strings.Contains(e.m.notice, "Esc to use the list") || strings.Contains(e.m.notice, "Notes are on") {
						t.Fatalf("notice %q", e.m.notice)
					}
					e.m.notice = "Agent parent finished" // something else said, by a message
					e.m.Update(burstFlushMsg{seq: -1})
					e.m.Update(burstFlushMsg{seq: -1})
					if !strings.Contains(e.m.notice, "Agent parent finished") || !strings.Contains(e.m.notice, "Esc to use the list") {
						t.Fatalf("the hold's line covers or loses what was said: %q", e.m.notice)
					}
					heldKeysDoNothing(t, e, now, "d", "y", "enter")
					typeAtPace(e, now, "esc")
					if e.m.agents.NotesTakeKeys() {
						t.Fatalf("Esc did not end the hold: %q", e.m.notice)
					}
					typeAtPace(e, now, "d")
					if !e.m.tv.StopPending() {
						t.Errorf("after Esc, d is the list's again, but it did not ask: %q", e.m.notice)
					}
				})
			}
		}
	}
}

// While a diff that has the keys takes no note (still read, no changes, not
// read), every key but Esc and Tab is ignored, at any pace and after any
// pause; the tester's "tdy" and "the body" with their Enters do nothing.
func TestNotesKeysWithNoNoteToTakeAreIgnored(t *testing.T) {
	for _, in := range notesEntries[1:] {
		t.Run(in.name, func(t *testing.T) {
			e := newDiffEnv(t)
			now := notesClock(t, e)
			in.give(e, now)
			before, _ := e.m.agents.CursorRow()
			rows, acts := len(e.m.agents.AgentRows()), e.listActs(t)
			*now = now.Add(30 * time.Second) // a pause of any length
			typeAtPace(e, now, strings.Split("j|enter|t|d|y|enter|t|h|e| |b|o|d|y|enter", "|")...)
			listUntouched(t, e, before.Key)
			if len(e.m.agents.AgentRows()) != rows || e.listActs(t) != acts || e.m.agents.PromptOpen() || !e.m.agents.NotesTakeKeys() {
				t.Fatalf("the note ran on the list: rows %d -> %d, tmux acts %d -> %d, keys %v", rows, len(e.m.agents.AgentRows()), acts, e.listActs(t), e.m.agents.NotesTakeKeys())
			}
			if !strings.Contains(e.m.notice, "Esc or Tab gives the keys back to the list") {
				t.Errorf("notice %q", e.m.notice)
			}
			typeAtPace(e, now, "esc", "j")
			if after, _ := e.m.agents.CursorRow(); e.m.agents.NotesTakeKeys() || after.Key == before.Key {
				t.Errorf("Esc did not give the list the keys: %q", e.m.notice)
			}
		})
	}
}

// The reviewer's second sequence: D and Tab together, a long wait while the
// diff loads, then Enter and a note. The diff had the keys all along: Enter
// opens the note box once it shows, the note goes into it, and the bottom
// line says the notes are on only once they are.
func TestDAndTabTogetherThenALongWaitThenANote(t *testing.T) {
	e := newDiffEnv(t)
	now := notesClock(t, e)
	read := notesEntries[2].give(e, now)
	if e.m.agents.NotesPanelState() != "notes (reading)" || strings.Contains(e.m.notice, "Notes are on") {
		t.Fatalf("panel %q, notice %q", e.m.agents.NotesPanelState(), e.m.notice)
	}
	before, _ := e.m.agents.CursorRow()
	*now = now.Add(10 * time.Second)
	typeAtPace(e, now, "enter")
	land(e, read, nil)
	if !strings.Contains(e.m.notice, "notes are on") {
		t.Errorf("notice when the diff shows %q", e.m.notice)
	}
	typeAtPace(e, now, "enter")
	if !e.m.agents.NoteBoxOpen() {
		t.Fatalf("Enter on the notes opened no box: %q", e.m.notice)
	}
	e.typeKeys("the body")
	if after, _ := e.m.agents.CursorRow(); after.Key != before.Key || len(e.sent(t)) != 0 {
		t.Fatalf("keys ran on the list: cursor %q -> %q", before.Key, after.Key)
	}
	if v := e.m.agents.Inner().Notes.Box.Input.Value(); v != "the body" {
		t.Errorf("box text %q", v)
	}
}

// The diff goes away by itself while a note is typed in its box: the box
// closes and keeps the text, the rest of the typing is ignored (Enter too)
// until Esc, and Enter on that line later brings the text back.
func TestTheDiffClosingByItselfWhileANoteIsTyped(t *testing.T) {
	e := newDiffEnv(t)
	now := notesClock(t, e)
	notesEntries[0].give(e, now)
	typeAtPace(e, now, "enter")
	e.typeKeys("half a")
	for i, r := range e.m.agents.AgentRows() { // a click on another agent
		if r.TmuxName == "arbor-live-two" {
			in := e.m.agents.Inner()
			in.Cursor, in.CursorKey = i, r.Key
		}
	}
	before, _ := e.m.agents.CursorRow()
	rows, acts := len(e.m.agents.AgentRows()), e.listActs(t)
	typeAtPace(e, now, " ", "n", "o", "t", "e", "enter", "d", "y")
	listUntouched(t, e, before.Key)
	if len(e.m.agents.AgentRows()) != rows || e.listActs(t) != acts || !strings.Contains(e.m.notice, "Your text is kept") || !strings.Contains(e.m.notice, "8 keys ignored; Esc to use the list") {
		t.Fatalf("rows %d -> %d, acts %d -> %d, notice %q", rows, len(e.m.agents.AgentRows()), acts, e.listActs(t), e.m.notice)
	}
	typeAtPace(e, now, "esc")
	e.pick(t, "arbor-live-one")
	typeAtPace(e, now, "tab", "enter")
	if v := e.m.agents.Inner().Notes.Box.Input.Value(); !e.m.agents.NoteBoxOpen() || v != "half a " {
		t.Errorf("box open %v with %q", e.m.agents.NoteBoxOpen(), v)
	}
}

// D typed in a note while the diff has the keys switches the diff's view and
// keeps the keys: the rest of the note never runs on the list.
func TestCapitalDInTheNotesKeepsTheKeys(t *testing.T) {
	e := newDiffEnv(t)
	e.pick(t, "arbor-live-one")
	e.D()
	e.pressDrawn("tab")
	if !e.m.agents.NotesTakeKeys() {
		t.Fatalf("Tab: %q", e.m.notice)
	}
	before, _ := e.m.agents.CursorRow()
	if !strings.Contains(e.view(), "against the fork point") {
		t.Fatalf("not the fork point's view:\n%s", e.view())
	}
	for _, k := range []string{"D", "o", " ", "i", "t"} {
		e.pressDrawn(k)
		if !e.m.agents.NotesTakeKeys() {
			t.Fatalf("%q gave the keys back: %q", k, e.m.notice)
		}
	}
	listUntouched(t, e, before.Key)
	if v := e.view(); !strings.Contains(v, "against the base branch") || !strings.Contains(v, "Ctrl+S send") {
		t.Fatalf("D did not switch to the base branch's view with the notes on:\n%s", v)
	}
	e.pressDrawn("D")
	e.pressDrawn("D")
	if v := e.view(); !strings.Contains(v, "against the fork point") || !e.m.agents.NotesTakeKeys() {
		t.Fatalf("D again did not come back to the fork point's view:\n%s", v)
	}
	e.pressDrawn("enter")
	if !e.m.agents.NoteBoxOpen() {
		t.Errorf("Enter after D opened no note box: %q", e.m.notice)
	}
}

// A message held for the agent by another window while the notes' look runs
// is seen when the look finds the agent ready too: the notes are not sent
// beside it.
func TestNotesLookThatFindsAHeldMessageRefusesWhenReady(t *testing.T) {
	e := newDiffEnv(t)
	notesOnTwoPlaces(t, e)
	e.notesScreens(t, treeIdleScreen)
	e.m.View()
	_, look := e.m.Update(keyMsg("ctrl+s"))
	row, _ := e.m.agents.CursorRow()
	other := workspace.HeldMessage{ID: workspace.NewHeldID(), State: workspace.HeldWaiting, Project: row.ProjectID, Agent: "arbor-live-one", Shown: "arbor-live-one", Program: "claude", Pane: "%400", PID: 500, Text: "from the other window", At: time.Now().UTC()}
	if _, err := e.ws.ChangeHeld(func(all map[string]workspace.HeldMessage) {
		all[workspace.HeldKey(row.ProjectID, "arbor-live-one")] = other
	}); err != nil {
		t.Fatal(err)
	}
	h := &e.m.agents.Inner().Answer.Held // as this window's next read of the file finds it
	if h.All == nil {
		h.All = map[string]workspace.HeldMessage{}
	}
	h.All[workspace.HeldKey(row.ProjectID, "arbor-live-one")] = other
	for _, msg := range messages(look) {
		e.m.Update(msg)
	}
	if !strings.Contains(e.m.notice, "already has a held message") || !strings.Contains(e.m.notice, "Your notes are kept") {
		t.Errorf("notice %q", e.m.notice)
	}
	if len(e.pasted(t)) != 0 {
		t.Errorf("pasted %q", e.pasted(t))
	}
}

// heldScene is notesScene with the diff's keys lost by a click on another
// row, where no diff is shown: the keys are held until Esc.
func heldScene(t *testing.T) (*diffEnv, *time.Time) {
	t.Helper()
	e, now := notesScene(t)
	notesEntries[0].give(e, now)
	e.m.agents.SetCursorKey("claude:pppp1111")
	e.m.Update(burstFlushMsg{seq: -1}) // any message: the diff is gone
	e.m.View()
	if e.m.agents.DiffShown() {
		t.Fatal("a diff is still shown")
	}
	if !e.m.agents.NotesTakeKeys() || e.m.agents.NotesHoldNotice() == "" {
		t.Fatalf("no hold: %q", e.m.notice)
	}
	return e, now
}

// Esc in the hold only ends the hold: a :close waiting for its agent is not
// cancelled by it.
func TestEscInTheHoldDoesNotCancelAClose(t *testing.T) {
	e, now := heldScene(t)
	e.m.closing = closeState{phase: closeWaiting, key: "claude:pppp1111", name: "parent", projectID: e.a.ID}
	typeAtPace(e, now, "esc")
	if e.m.agents.NotesTakeKeys() || e.m.closing.phase != closeWaiting {
		t.Fatalf("after Esc: keys held %v, close phase %v, notice %q", e.m.agents.NotesTakeKeys(), e.m.closing.phase, e.m.notice)
	}
	if !strings.HasPrefix(e.m.notice, "The list has the keys") {
		t.Errorf("notice %q", e.m.notice)
	}
}

// While the keys are held, an offer to answer the other agents is not free
// to take keys (it is dropped, as when a panel opens), and the hold takes
// every key before an offer or a :close question could.
func TestTheHoldDropsOffersAndTakesKeysFirst(t *testing.T) {
	e, _ := heldScene(t)
	if e.m.answerAllFree() {
		t.Error("an offer to answer them all would stay up under the hold")
	}
	if !e.m.notesHoldFirst() {
		t.Fatal("the hold does not take keys before the offers and questions")
	}
	e.m.closing = closeState{phase: closeConfirm, key: "claude:cccc2222", name: "child-tmux", projectID: e.a.ID}
	e.m.View()
	e.m.Update(keyMsg("y"))
	if e.m.closing.phase != closeConfirm || !e.m.agents.NotesTakeKeys() {
		t.Errorf("y in the hold answered a question: phase %v, notice %q", e.m.closing.phase, e.m.notice)
	}
}

// Tab gives the keys to the diff only when the diff is what the panel shows:
// with answer mode over it, Tab is not the notes', and "Notes are on" is
// never said.
func TestTabUnderAnotherPanelIsNotTheNotes(t *testing.T) {
	e, now := notesScene(t)
	land(e, pressD(e), nil)
	e.m.agents.Inner().Answer.Mode.On = true
	if row, ok := e.m.agents.CursorRow(); ok {
		e.m.agents.Inner().Answer.Mode.Key = row.Key
	}
	typeAtPace(e, now, "tab")
	if e.m.agents.NotesTakeKeys() || strings.Contains(e.m.notice, "Notes are on") {
		t.Fatalf("Tab under answer mode gave the diff the keys: %q", e.m.notice)
	}
	e.m.agents.Inner().Answer.Mode.On = false
	typeAtPace(e, now, "tab")
	if !e.m.agents.NotesTakeKeys() || !strings.Contains(e.m.notice, "Notes are on") {
		t.Errorf("Tab on the diff itself: %q", e.m.notice)
	}
}
