package agentsview

import (
	"context"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/gitwork"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// sampleDiff has a changed file with two hunks (one removed line starts with
// "--", which is not a file header), a new file and a removed file.
const sampleDiff = `diff --git a/auth/login.go b/auth/login.go
index 1111111..2222222 100644
--- a/auth/login.go
+++ b/auth/login.go
@@ -40,4 +40,5 @@ func Login(name string) error {
 	user := lookup(name)
+	if user == nil {
+		return errNoUser
+	}
-	-- old comment
@@ -60,3 +61,3 @@ func Logout() {
 	a := 1
-	b := 2
+	b := 3
 	c := 4
diff --git a/new.go b/new.go
new file mode 100644
--- /dev/null
+++ b/new.go
@@ -0,0 +1,2 @@
+package agentmade
+// made by the agent
diff --git a/gone.go b/gone.go
deleted file mode 100644
--- a/gone.go
+++ /dev/null
@@ -1 +0,0 @@
-package gone
`

func TestDiffLinesNumberEveryLine(t *testing.T) {
	lines := diffLinesOf(sampleDiff)
	type want struct {
		kind     diffLineKind
		path     string
		old, new int
		text     string
	}
	at := func(text string) diffLine {
		t.Helper()
		for _, l := range lines {
			if l.Kind.content() && l.Text == text {
				return l
			}
		}
		t.Fatalf("no content line %q in %+v", text, lines)
		return diffLine{}
	}
	for _, w := range []want{
		{lineCtx, "auth/login.go", 40, 40, "\tuser := lookup(name)"},
		{lineAdd, "auth/login.go", 0, 41, "\tif user == nil {"},
		{lineAdd, "auth/login.go", 0, 43, "\t}"},
		{lineDel, "auth/login.go", 41, 0, "\t-- old comment"},
		{lineCtx, "auth/login.go", 60, 61, "\ta := 1"},
		{lineDel, "auth/login.go", 61, 0, "\tb := 2"},
		{lineAdd, "auth/login.go", 0, 62, "\tb := 3"},
		{lineAdd, "new.go", 0, 2, "// made by the agent"},
		{lineDel, "gone.go", 1, 0, "package gone"},
	} {
		l := at(w.text)
		if l.Kind != w.kind || l.Path != w.path || l.Old != w.old || l.New != w.new {
			t.Errorf("%q: got %+v, want %+v", w.text, l, w)
		}
	}
	if lines[1].Kind.content() || lines[2].Kind.content() {
		t.Errorf("the file's header lines were read as content: %+v", lines[:4])
	}
	if a, b := at("\tif user == nil {"), at("\tb := 3"); a.Hunk == b.Hunk || a.Hunk == 0 {
		t.Errorf("two hunks share a number: %d %d", a.Hunk, b.Hunk)
	}
	if got := len(lines); got != len(strings.Split(strings.TrimRight(sampleDiff, "\n"), "\n")) {
		t.Errorf("%d lines read, the pane draws a different number", got)
	}
}

func sampleNotes() []*diffNote {
	words := "against the fork point (abc1234)"
	return []*diffNote{
		{ID: 2, Path: "auth/login.go", Mode: diffFork, Words: words, Text: "Use helper() from util.go instead.\nIt already does this.", Lines: []notedLine{
			{Kind: lineCtx, Old: 60, New: 61, Text: "\ta := 1"},
			{Kind: lineDel, Old: 61, Text: "\tb := 2"},
			{Kind: lineAdd, New: 62, Text: "\tb := 3"},
			{Kind: lineCtx, Old: 62, New: 63, Text: "\tc := 4"},
		}},
		{ID: 1, Path: "auth/login.go", Mode: diffFork, Words: words, Text: "check the nil case returns 404, not 500.  ", Changed: true, Lines: []notedLine{
			{Kind: lineAdd, New: 41, Text: "\tif user == nil {"},
		}},
		{ID: 3, Path: "gone.go", Mode: diffFork, Words: words, Text: "Why was this removed?", Lines: []notedLine{
			{Kind: lineDel, Old: 1, Text: "package gone"},
		}},
	}
}

func TestComposeNotesForClaudeIsExact(t *testing.T) {
	got := composeNotes(sampleNotes(), tmuxdesk.ProgramClaude)
	want := "3 notes on your changes, from the diff against the fork point (abc1234):\n" +
		"\n" +
		"1. auth/login.go, line 41\n" +
		"   + \tif user == nil {\n" +
		"   Note: check the nil case returns 404, not 500.\n" +
		"   (The code here changed after this note was written; the lines above are as they were.)\n" +
		"\n" +
		"2. auth/login.go, lines 61-63, and removed line 61 (old numbering)\n" +
		"     \ta := 1\n" +
		"   - \tb := 2\n" +
		"   + \tb := 3\n" +
		"   (1 more line not quoted)\n" +
		"   Note: Use helper() from util.go instead.\n" +
		"   It already does this.\n" +
		"\n" +
		"3. gone.go, removed line 1 (old numbering)\n" +
		"   - package gone\n" +
		"   Note: Why was this removed?"
	if got != want {
		t.Errorf("message:\n%s\n--- want ---\n%s", got, want)
	}
	if why := tmuxdesk.ReplyPrefixProblem(got); why != "" {
		t.Errorf("the message would be refused: %s", why)
	}
}

func TestComposeNotesNamesEachViewWhenTheyDiffer(t *testing.T) {
	notes := sampleNotes()[:2]
	notes[0].Mode, notes[0].Words = diffBase, "against the base branch (main)"
	got := composeNotes(notes, tmuxdesk.ProgramClaude)
	for _, want := range []string{
		"2 notes on your changes, from Arbor's diff view:",
		"1. auth/login.go, line 41 (the diff against the fork point (abc1234))",
		"2. auth/login.go, lines 61-63, and removed line 61 (old numbering) (the diff against the base branch (main))",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
}

func TestComposeNotesForCodexIsOneExactLine(t *testing.T) {
	got := composeNotes(sampleNotes(), tmuxdesk.ProgramCodex)
	want := "3 notes on your changes, from the diff against the fork point (abc1234):" +
		" [1] auth/login.go line 41: \"if user == nil {\" -- check the nil case returns 404, not 500. (changed since written)" +
		" [2] auth/login.go lines 61-63, and removed line 61 (old numbering): \"a := 1\" / \"b := 2\" / \"b := 3\" (+1 more line) -- Use helper() from util.go instead. It already does this." +
		" [3] gone.go removed line 1 (old numbering): \"package gone\" -- Why was this removed?"
	if got != want {
		t.Errorf("message:\n%s\n--- want ---\n%s", got, want)
	}
	if strings.Contains(got, "\n") {
		t.Error("the Codex message has a line break")
	}
}

func TestQuotesAreCutButNotesNever(t *testing.T) {
	long := strings.Repeat("x", 300)
	n := &diffNote{Path: "a.go", Words: "against HEAD", Text: "keep this whole " + long, Lines: []notedLine{{Kind: lineAdd, New: 1, Text: long}}}
	got := composeNotes([]*diffNote{n}, tmuxdesk.ProgramClaude)
	if !strings.Contains(got, "+ "+strings.Repeat("x", noteQuoteRunes-1)+"…\n") {
		t.Errorf("the quote was not cut at %d characters:\n%s", noteQuoteRunes, got)
	}
	if !strings.Contains(got, "Note: keep this whole "+long) {
		t.Errorf("the note was cut:\n%s", got)
	}
}

func TestNotesSizeRefusesAMessageTheSendWouldCut(t *testing.T) {
	for _, program := range []string{tmuxdesk.ProgramClaude, tmuxdesk.ProgramCodex} {
		limit := noteLimit(program)
		n := &diffNote{Path: "a.go", Words: "against HEAD", Lines: []notedLine{{Kind: lineAdd, New: 1, Text: "x"}}}
		head := len([]rune(composeNotes([]*diffNote{n}, program)))
		n.Text = strings.Repeat("a", limit-head) // exactly at the limit
		if size, fits := notesSize(composeNotes([]*diffNote{n}, program), program); !fits || size != limit {
			t.Errorf("%s: a message of exactly %d characters: size %d, fits %v", program, limit, size, fits)
		}
		n.Text += "a"
		if _, fits := notesSize(composeNotes([]*diffNote{n}, program), program); fits {
			t.Errorf("%s: a message one character over the limit fits", program)
		}
	}
	// The cleaning makes a tab four spaces: the size is the cleaned one.
	n := &diffNote{Path: "a.go", Words: "against HEAD", Text: "t", Lines: []notedLine{{Kind: lineAdd, New: 1, Text: "\t\tx"}}}
	raw := composeNotes([]*diffNote{n}, tmuxdesk.ProgramClaude)
	if size, _ := notesSize(raw, tmuxdesk.ProgramClaude); size != len([]rune(raw))+6 {
		t.Errorf("size %d of a message with two tabs, raw %d", size, len([]rune(raw)))
	}
}

func TestHeldMessagesTakeWhatANoteMessageMayBe(t *testing.T) {
	// A working agent gets the notes as a held message, which is sent with
	// the same limit as a reply of the box: the refuse-don't-cut check is the
	// same for both.
	for _, program := range []string{tmuxdesk.ProgramClaude, tmuxdesk.ProgramCodex} {
		if noteLimit(program) != replyLimit(program, true) {
			t.Errorf("%s: notes limit %d, held and reply limit %d", program, noteLimit(program), replyLimit(program, true))
		}
	}
}

// notesDiffGit is the diff pane's git with sampleDiff as the diff.
type notesDiffGit struct {
	*fakeDiffGit
	text string
}

func (g *notesDiffGit) Diff(context.Context, string, string, int) (*gitwork.DiffResult, error) {
	return &gitwork.DiffResult{Text: g.text}, nil
}

func newNotesRig(t *testing.T) (*diffRig, *notesDiffGit) {
	t.Helper()
	r := newDiffRig(t, true)
	g := &notesDiffGit{fakeDiffGit: r.g, text: sampleDiff}
	r.s.SetDiffOps(g)
	r.d(t)
	return r, g
}

// press gives the Agents view a key, running what it returns.
func (r *diffRig) press(t *testing.T, keys ...string) {
	t.Helper()
	for _, k := range keys {
		msg := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
		switch k {
		case "tab":
			msg = tea.KeyMsg{Type: tea.KeyTab}
		case "enter":
			msg = tea.KeyMsg{Type: tea.KeyEnter}
		case "esc":
			msg = tea.KeyMsg{Type: tea.KeyEsc}
		case "ctrl+x":
			msg = tea.KeyMsg{Type: tea.KeyCtrlX}
		case "ctrl+s":
			msg = tea.KeyMsg{Type: tea.KeyCtrlS}
		case "ctrl+j":
			msg = tea.KeyMsg{Type: tea.KeyCtrlJ}
		}
		cmd, _ := r.s.HandleKey(msg)
		if cmd != nil {
			r.s.Update(cmd())
		}
		r.s.diffPane(100, 60) // drawn between keys, as Bubble Tea does
	}
}

func (r *diffRig) pane() string {
	p, _ := r.s.diffPane(100, 60)
	return ansi.Strip(p)
}

func (r *diffRig) notes() []*diffNote {
	if a := r.s.shownNotes(); a != nil {
		return a.Notes
	}
	return nil
}

func TestTabNoteOnALineAndOnARangeThenEditAndDrop(t *testing.T) {
	r, _ := newNotesRig(t)
	if p := r.pane(); !strings.Contains(p, "Tab: notes") {
		t.Fatalf("the diff does not offer Tab:\n%s", p)
	}
	r.press(t, "tab")
	if !r.s.NotesTakeKeys() {
		t.Fatal("Tab did not give the diff the keys")
	}
	if p := r.pane(); !strings.Contains(p, "▸  40") || !strings.Contains(p, "Ctrl+S send") {
		t.Fatalf("no line cursor on the first line, or no keys in the footer:\n%s", p)
	}
	// One line: the first added line.
	r.press(t, "j", "enter")
	if !r.s.NoteBoxOpen() {
		t.Fatal("Enter opened no box")
	}
	if p := r.pane(); !strings.Contains(p, "Note on auth/login.go line 41 (Enter keeps it, Esc cancels):") {
		t.Fatalf("the box does not say what it is about:\n%s", p)
	}
	r.press(t, "nil check", "enter")
	if n := r.notes(); len(n) != 1 || n[0].Text != "nil check" || noteWhere(n[0].Lines) != "line 41" {
		t.Fatalf("notes %+v", n)
	}
	if p := r.pane(); !strings.Contains(p, "• 41") || !strings.Contains(p, "1 note ·") {
		t.Errorf("the noted line has no mark or the footer no count:\n%s", p)
	}
	// A range: the next two added lines and the removed one, in one hunk.
	r.press(t, "j", "v", "j", "j")
	r.press(t, "j") // the next line is the second hunk's: the range stops
	if !strings.Contains(r.s.host.Notice(), "stay in one hunk") {
		t.Errorf("leaving the hunk with a range said %q", r.s.host.Notice())
	}
	r.press(t, "enter", "three lines", "enter")
	n := r.notes()
	if len(n) != 2 || noteWhere(n[1].Lines) != "lines 42-43, and removed line 41 (old numbering)" {
		t.Fatalf("range note: %+v", n)
	}
	// Edit the first: Enter on its line opens it with its text.
	r.press(t, "k", "k", "k", "enter")
	if v := r.s.agents.Notes.Box.Input.Value(); v != "nil check" {
		t.Fatalf("the box opened on %q", v)
	}
	r.press(t, " please", "enter")
	if n := r.notes(); n[0].Text != "nil check please" {
		t.Errorf("edited note %q", n[0].Text)
	}
	// Drop it: Enter on it, then Ctrl+X.
	r.press(t, "enter", "ctrl+x")
	if n := r.notes(); len(n) != 1 || n[0].Text != "three lines" {
		t.Errorf("after the drop: %+v", n)
	}
	// Esc gives the keys back; the notes stay, and the footer says so.
	r.press(t, "esc")
	if r.s.NotesTakeKeys() {
		t.Error("Esc did not give the keys back")
	}
	if p := r.pane(); !strings.Contains(p, "1 note · Tab: notes") {
		t.Errorf("the footer lost the count:\n%s", p)
	}
}

func TestNotesSurviveLeavingTheDiffAndAreMarkedWhenTheCodeChanged(t *testing.T) {
	r, g := newNotesRig(t)
	r.press(t, "tab", "j", "enter", "first", "enter", "esc")
	r.d(t) // the base view
	r.d(t)
	r.d(t) // off
	if _, on := r.s.diffPane(100, 60); on {
		t.Fatal("the diff is still shown")
	}
	g.text = strings.Replace(sampleDiff, "+\tif user == nil {", "+\tif user == nil || bad {", 1)
	r.d(t) // back on the fork point, read again: line 41 is other code now
	n := r.notes()
	if len(n) != 1 || !n[0].Changed || n[0].Lines[0].Text != "\tif user == nil {" {
		t.Fatalf("the note after the code changed: %+v", n)
	}
	if p := r.pane(); !strings.Contains(p, "1 note (1 changed)") {
		t.Errorf("the footer does not say the note changed:\n%s", p)
	}
}

func TestANoteThatWouldMakeTheMessageTooLongIsRefusedNotCut(t *testing.T) {
	r, _ := newNotesRig(t)
	r.press(t, "tab", "j", "enter")
	big := strings.Repeat("a", tmuxdesk.MaxMessageRunes)
	r.s.agents.Notes.Box.Input.SetValue(big)
	r.press(t, "enter")
	if !r.s.NoteBoxOpen() || len(r.notes()) != 0 {
		t.Fatal("a note past the limit was kept, or the box closed")
	}
	if !strings.Contains(r.s.host.Notice(), "longer than 10,000 characters") {
		t.Errorf("notice %q", r.s.host.Notice())
	}
	if v := r.s.agents.Notes.Box.Input.Value(); v != big {
		t.Error("the text in the box was cut")
	}
}

func TestKeysInTheNotesNeverReachTheList(t *testing.T) {
	r, _ := newNotesRig(t)
	before, _ := r.s.CursorRow()
	r.press(t, "tab", "j", "j", "c", "r", "d")
	after, _ := r.s.CursorRow()
	if after.Key != before.Key || r.s.ReplyOpen() || r.s.PickerOpen() {
		t.Errorf("list keys ran while the diff had them: cursor %q -> %q, reply %v", before.Key, after.Key, r.s.ReplyOpen())
	}
}

func TestCtrlSWithNoNotesSaysSo(t *testing.T) {
	r, _ := newNotesRig(t)
	r.press(t, "tab")
	cmd, _ := r.s.HandleKey(tea.KeyMsg{Type: tea.KeyCtrlS})
	if cmd != nil || !strings.Contains(r.s.host.Notice(), "No notes to send") {
		t.Errorf("Ctrl+S with no notes: %q", r.s.host.Notice())
	}
}

// The reviewer's crash: a range picked near the end, the diff read again
// shorter (here by the look before a send), then k and Enter. The range's
// start is gone, so the range is dropped and said; nothing reads past the
// end of the diff.
func TestARangeWhoseLinesAreGoneAfterAReReadIsDropped(t *testing.T) {
	r, _ := newNotesRig(t)
	r.press(t, "tab", "j", "j", "j", "j", "v", "k") // from the hunk's last line up one
	n := &r.s.agents.Notes
	if n.Anchor < 0 || n.Cursor >= n.Anchor {
		t.Fatalf("no range picked: cursor %d anchor %d", n.Cursor, n.Anchor)
	}
	short := strings.Join(strings.Split(sampleDiff, "\n")[:n.Anchor], "\n") // the cursor's line is now the last
	r.s.notesNewText(short, false)
	if n.Anchor >= 0 {
		t.Fatalf("the range stayed: cursor %d anchor %d of %d lines", n.Cursor, n.Anchor, len(r.s.diffLines()))
	}
	if !strings.Contains(r.s.host.Notice(), "the range was dropped") {
		t.Errorf("notice %q", r.s.host.Notice())
	}
	r.press(t, "k", "enter") // no panic
	if !r.s.NoteBoxOpen() {
		t.Errorf("Enter opened no box; notice %q", r.s.host.Notice())
	}
}

// Even a range left past the end (any other way) is never read there.
func TestARangeStartPastTheEndIsNeverRead(t *testing.T) {
	r, _ := newNotesRig(t)
	r.press(t, "tab", "j")
	r.s.agents.Notes.Anchor = len(r.s.diffLines()) + 3
	r.press(t, "k", "enter")
	if r.s.agents.Notes.Anchor >= 0 {
		t.Error("the range past the end stayed")
	}
}

// A re-read finds the line cursor again by file and number, not by index,
// and a range keeps to one hunk.
func TestTheLineCursorFollowsItsLineThroughAReRead(t *testing.T) {
	r, _ := newNotesRig(t)
	r.press(t, "tab", "j", "j") // the second added line of login.go, line 42
	longer := strings.Replace(sampleDiff, "diff --git a/auth/login.go", "diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -1 +1 @@\n-x\n+y\ndiff --git a/auth/login.go", 1)
	r.s.notesNewText(longer, false)
	l := r.s.diffLines()[r.s.agents.Notes.Cursor]
	if l.Path != "auth/login.go" || l.New != 42 {
		t.Errorf("the cursor is on %+v", l)
	}
}

// Past the point where Arbor cuts a long diff nothing is known: a note on
// a line there is not marked changed.
func TestANoteBeyondTheCutOfALongDiffIsNotMarkedChanged(t *testing.T) {
	r, _ := newNotesRig(t)
	r.press(t, "tab", "G", "enter", "why gone", "enter")
	r.press(t, "g", "j", "enter", "nil", "enter")
	cut := sampleDiff[:strings.Index(sampleDiff, "diff --git a/new.go")]
	cut = strings.Replace(cut, "+\tif user == nil {", "+\tif user == nil || x {", 1)
	r.s.notesNewText(cut, true)
	for _, note := range r.notes() {
		want := note.Path == "auth/login.go" // its file is whole in the cut diff and changed
		if note.Changed != want {
			t.Errorf("%s changed %v, want %v", note.Path, note.Changed, want)
		}
	}
}

// The note box follows the agent's record: the agent's row key changing (an
// agent being listed, a restart) does not close it.
func TestTheNoteBoxStaysWhenTheAgentsRowKeyChanges(t *testing.T) {
	r, _ := newNotesRig(t)
	r.press(t, "tab", "j", "enter", "half a no")
	alpha := r.h.project
	place(r.s, map[string]workspace.Project{"A2": alpha}, claudecode.Session{ID: "A2", Name: "A2", Cwd: alpha.Path, Kind: claudecode.KindInteractive, State: claudecode.StateIdle})
	r.node.ClaudeID = "A2"
	for i, row := range r.s.AgentRows() {
		if row.Session != nil && row.Session.SessionID == "A2" {
			r.s.agents.Cursor, r.s.agents.CursorKey = i, row.Key
		}
	}
	r.pane()
	if !r.s.NoteBoxOpen() {
		t.Fatalf("the box closed when the row key changed; notice %q", r.s.host.Notice())
	}
	r.press(t, "te", "enter")
	if n := r.notes(); len(n) != 1 || n[0].Text != "half a note" {
		t.Errorf("notes %+v", n)
	}
}

// When the agent's diff really goes away, the box closes and says so, the
// text is kept, keys typed after it never reach the list until Enter or
// Esc, and Enter on that line later brings the text back.
func TestANoteBoxThatClosesByItselfKeepsItsTextAndEatsTheKeysAfter(t *testing.T) {
	r, _ := newNotesRig(t)
	r.press(t, "tab", "j", "enter", "keep me")
	view := r.h.view
	r.h.view = common.ViewSettings // the diff is no longer shown
	before, _ := r.s.CursorRow()
	if !r.s.NotesTakeKeys() {
		t.Fatal("the keys after the box closed go to the list")
	}
	if r.s.NoteBoxOpen() || !strings.Contains(r.s.host.Notice(), "Your text is kept") {
		t.Fatalf("box open %v, notice %q", r.s.NoteBoxOpen(), r.s.host.Notice())
	}
	for _, k := range []string{" ", "d", "enter", "w"} { // Enter does not end it either
		msg := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
		if k == "enter" {
			msg = tea.KeyMsg{Type: tea.KeyEnter}
		}
		if cmd, used := r.s.HandleKey(msg); !used || cmd != nil {
			t.Fatalf("%q was not ignored", k)
		}
	}
	if !strings.Contains(r.s.host.Notice(), "4 keys ignored") {
		t.Errorf("notice %q", r.s.host.Notice())
	}
	r.s.HandleKey(tea.KeyMsg{Type: tea.KeyEsc})
	if r.s.NotesTakeKeys() {
		t.Error("Esc did not end it")
	}
	if after, _ := r.s.CursorRow(); after.Key != before.Key || r.s.PickerOpen() {
		t.Error("a key reached the list")
	}
	r.h.view = view
	r.press(t, "tab", "j", "enter")
	if v := r.s.agents.Notes.Box.Input.Value(); !r.s.NoteBoxOpen() || v != "keep me " { // a space: what is typed next is a new word
		t.Errorf("box open %v with %q", r.s.NoteBoxOpen(), v)
	}
}

func TestCtrlSInTheNoteBoxSaysWhatToPress(t *testing.T) {
	r, _ := newNotesRig(t)
	r.press(t, "tab", "j", "enter", "x", "ctrl+s")
	if !r.s.NoteBoxOpen() || !strings.Contains(r.s.host.Notice(), "Enter keeps the note first") {
		t.Errorf("box %v, notice %q", r.s.NoteBoxOpen(), r.s.host.Notice())
	}
}

// Ctrl+X asks a y/n question, its own panel state, so y counts only once it
// is drawn; more Ctrl+X (a key held down) only ask again, n or Esc keep the
// notes, and y drops them.
func TestCtrlXAsksAndYDropsAllNotes(t *testing.T) {
	r, _ := newNotesRig(t)
	r.press(t, "tab", "j", "enter", "a", "enter", "j", "enter", "b", "enter")
	r.press(t, "ctrl+x")
	if len(r.notes()) != 2 || !strings.Contains(r.s.host.Notice(), "Drop all 2 notes of this agent? y drops them") ||
		r.s.NotesPanelState() != "notes · drop all?" || !strings.Contains(r.pane(), "Drop all 2 notes") {
		t.Fatalf("after Ctrl+X: %d notes, %q, panel %q", len(r.notes()), r.s.host.Notice(), r.s.NotesPanelState())
	}
	r.press(t, "ctrl+x", "ctrl+x", "ctrl+x") // held down
	if len(r.notes()) != 2 || !r.s.agents.Notes.askDrop {
		t.Fatal("Ctrl+X held down dropped the notes or ended the question")
	}
	r.press(t, "n")
	if len(r.notes()) != 2 || r.s.agents.Notes.askDrop || !r.s.NotesTakeKeys() {
		t.Fatal("n did not keep the notes in the diff")
	}
	r.press(t, "ctrl+x", "esc")
	if len(r.notes()) != 2 || r.s.agents.Notes.askDrop || !r.s.NotesTakeKeys() {
		t.Fatal("Esc did not keep the notes in the diff")
	}
	r.press(t, "ctrl+x", "y")
	if len(r.notes()) != 0 || r.s.host.Notice() != "Dropped 2 notes" {
		t.Errorf("%d notes, %q", len(r.notes()), r.s.host.Notice())
	}
}

// Ctrl+X in the box of a noted line drops that note only, however many
// come together: the rest only ask the question about all of them.
func TestCtrlXBurstInTheNoteBoxDropsOneNote(t *testing.T) {
	r, _ := newNotesRig(t)
	r.press(t, "tab", "j", "enter", "a", "enter", "j", "enter", "b", "enter")
	r.press(t, "enter", "ctrl+x", "ctrl+x", "ctrl+x")
	if n := r.notes(); len(n) != 1 || n[0].Text != "a" {
		t.Fatalf("after a burst in the box: %+v, %q", n, r.s.host.Notice())
	}
	if !r.s.agents.Notes.askDrop {
		t.Error("the rest of the burst did not stop at the question")
	}
	r.press(t, "n")
	// In a new note's box Ctrl+X says what it does.
	r.press(t, "enter", "x", "ctrl+x")
	if !r.s.NoteBoxOpen() || !strings.Contains(r.s.host.Notice(), "Esc drops this new one") {
		t.Errorf("Ctrl+X in a new box: open %v, %q", r.s.NoteBoxOpen(), r.s.host.Notice())
	}
}

// Tab gives the keys to a diff that is still read, at once. Until a note can
// be taken every key but Esc and Tab is ignored, and the bottom line says
// why; a read with no lines keeps it that way. A diff put away while it has
// the keys holds them until Esc, never handing them to the list.
func TestTabWhileTheDiffIsReadHasTheKeysAtOnce(t *testing.T) {
	r := newDiffRig(t, true)
	r.s.SetDiffOps(&notesDiffGit{fakeDiffGit: r.g, text: ""}) // no changes
	read, _ := r.s.HandleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("D")})
	if read == nil {
		t.Fatal("D started no read")
	}
	before, _ := r.s.CursorRow()
	r.press(t, "tab")
	if !r.s.NotesTakeKeys() || r.s.NotesPanelState() != "notes (reading)" || !strings.Contains(r.h.notice, "still being read") {
		t.Fatalf("Tab while read: keys %v, panel %q, notice %q", r.s.NotesTakeKeys(), r.s.NotesPanelState(), r.h.notice)
	}
	if p := r.pane(); !strings.Contains(p, "Esc or Tab: back to the list") || !strings.Contains(p, "The diff has the keys") {
		t.Errorf("the pane does not say how to give the keys back:\n%s", p)
	}
	r.press(t, "j", "enter", "d", "y")
	r.s.Update(read())
	if !r.s.NotesTakeKeys() || r.s.NotesPanelState() != "notes (no note here)" || !strings.Contains(r.h.notice, "no lines a note can be about") {
		t.Fatalf("after a read with no lines: keys %v, panel %q, notice %q", r.s.NotesTakeKeys(), r.s.NotesPanelState(), r.h.notice)
	}
	r.press(t, "j", "enter", "d", "y", "enter")
	if after, _ := r.s.CursorRow(); after.Key != before.Key || r.s.PromptOpen() || !r.s.NotesTakeKeys() {
		t.Fatal("a key ran on the list")
	}
	r.press(t, "tab")
	if r.s.NotesTakeKeys() {
		t.Fatal("Tab did not give the keys back")
	}
	// The next view is read; Tab gives it the keys, and the diff is put
	// away meanwhile (D from elsewhere): the keys are held until Esc.
	r.s.HandleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("D")})
	r.press(t, "tab")
	r.s.agentsDiff()
	r.s.agentsDiff()
	if !r.s.NotesTakeKeys() || !strings.Contains(r.s.NotesHoldNotice(), "no longer shown") || !strings.Contains(r.s.NotesHoldNotice(), "Esc to use the list") {
		t.Fatalf("a diff put away: keys %v, notice %q", r.s.NotesTakeKeys(), r.s.NotesHoldNotice())
	}
	r.press(t, "tab", "enter", "j")
	if !r.s.NotesTakeKeys() || !strings.Contains(r.s.NotesHoldNotice(), "3 keys ignored") {
		t.Fatalf("Tab or Enter ended the hold: %q", r.s.NotesHoldNotice())
	}
	r.press(t, "esc")
	if r.s.NotesTakeKeys() || r.s.NotesHoldNotice() != "" {
		t.Error("Esc did not end the hold")
	}
}

// writeOneNote gives the diff the keys and keeps a note on the first line.
func (r *diffRig) writeOneNote(t *testing.T) {
	t.Helper()
	r.press(t, "tab", "enter")
	r.s.UpdateNoteInput(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("a note")})
	r.press(t, "enter")
	if len(r.notes()) != 1 {
		t.Fatalf("no note kept: %q", r.h.notice)
	}
}

// Agent A has a note; its record is deleted and agent B is given A's node
// id. B's diff shows no notes and Ctrl+S has nothing to send, and the poll
// drops A's notes.
func TestNotesStayWithTheirAgentWhenAnIDIsReused(t *testing.T) {
	r, _ := newNotesRig(t)
	r.writeOneNote(t)
	r.press(t, "esc")
	id := r.node.ID
	if err := r.h.tree.RemoveNode(id); err != nil {
		t.Fatal(err)
	}
	b, err := r.h.tree.AddAgentNode(tree.RootID, "agent two", tree.NodeAgent, "")
	if err != nil || b.ID != id {
		t.Fatalf("the new record got id %q, not %q (%v)", b.ID, id, err)
	}
	b.ClaudeID = "A1" // the same row too: the worst case
	b.BranchKind, b.WorktreePath, b.WorktreeBranch, b.BaseBranch, b.ForkPoint = tree.BranchAgent, "/home/worktrees/p1/w2", "arbor/w2", "main", "def5678abc"
	if r.s.DiffShown() {
		t.Fatal("A's diff stayed on screen for B")
	}
	r.d(t)
	if p := r.pane(); strings.Contains(p, "note") && strings.Contains(p, "1 note") {
		t.Fatalf("B's diff shows A's notes:\n%s", p)
	}
	if len(r.notes()) != 0 {
		t.Fatalf("B has A's notes: %+v", r.notes())
	}
	r.press(t, "tab", "ctrl+s")
	if r.h.notice != "No notes to send yet: Enter on a line writes one" {
		t.Errorf("Ctrl+S on B: %q", r.h.notice)
	}
	r.s.notesTidy()
	if len(r.s.agents.Notes.All) != 0 {
		t.Errorf("the poll kept A's notes: %d owners", len(r.s.agents.Notes.All))
	}
}

// A record that moved to another project (the same agent, a new project and
// id) takes its notes along at the poll.
func TestNotesFollowARecordThatMovedProject(t *testing.T) {
	r, _ := newNotesRig(t)
	r.writeOneNote(t)
	n := &r.s.agents.Notes
	live := r.s.agents.Diff.Owner
	_, agent := ownerParts(live)
	old := "another-project\x00" + "9.9" + "\x00" + agent // where it was before the move
	n.All[old] = n.All[live]
	delete(n.All, live)
	n.FocusOwner, r.s.agents.Diff.Owner = old, old
	r.s.notesTidy()
	if a := n.All[live]; a == nil || len(a.Notes) != 1 || n.All[old] != nil {
		t.Fatalf("the notes did not follow the record: %v", n.All)
	}
	if n.FocusOwner != live || r.s.agents.Diff.Owner != live || !r.s.NotesTakeKeys() {
		t.Errorf("the diff and its keys did not follow the record")
	}
}

// A note box whose agent's record is deleted while it is open closes and
// says the note went with the record: it promises no Enter to bring it back.
func TestNoteBoxOfADeletedAgentPromisesNothing(t *testing.T) {
	r, _ := newNotesRig(t)
	r.press(t, "tab", "enter")
	r.s.UpdateNoteInput(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("half a note")})
	if err := r.h.tree.RemoveNode(r.node.ID); err != nil {
		t.Fatal(err)
	}
	r.s.agents.Sessions = nil // its row goes with it
	if r.s.NoteBoxOpen() {
		t.Fatal("the box stayed open for a deleted agent")
	}
	if !strings.Contains(r.h.notice, "the agent's record is gone") || strings.Contains(r.h.notice, "brings it back") || r.s.agents.Notes.Draft != nil {
		t.Errorf("notice %q, draft %v", r.h.notice, r.s.agents.Notes.Draft != nil)
	}
}

func (g *notesDiffGit) DiffRepo(context.Context, string, int) (*gitwork.DiffResult, error) {
	return &gitwork.DiffResult{Text: g.text}, nil
}

// An agent Arbor did not start keeps its notes, and an open note box its
// text, through a /clear (or /resume, or a restart): its program's id and
// its row key change, its folder and record do not.
func TestNotesOfAnOutsideAgentSurviveAClear(t *testing.T) {
	r := newDiffRig(t, false)
	r.node.Outside, r.node.ClaudeCwd = true, "/elsewhere/proj"
	r.s.SetDiffOps(&notesDiffGit{fakeDiffGit: r.g, text: sampleDiff})
	r.d(t)
	r.writeOneNote(t)
	r.press(t, "enter")
	r.s.UpdateNoteInput(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(" more")})
	// /clear: a new conversation, a new row key; the cursor follows the row.
	r.node.ClaudeID = "A2"
	a := &r.s.agents
	a.Sessions[0].ID = "A2"
	a.Groups["A2"] = a.Groups["A1"]
	delete(a.Groups, "A1")
	for i, row := range r.s.AgentRows() {
		if row.Session != nil {
			a.Cursor, a.CursorKey = i, row.Key
		}
	}
	r.s.notesTidy()
	if !r.s.NoteBoxOpen() || a.Notes.Box.Input.Value() != "a note more" {
		t.Fatalf("the note box did not stay: open %v, %q, notice %q", r.s.NoteBoxOpen(), a.Notes.Box.Input.Value(), r.h.notice)
	}
	r.press(t, "enter")
	if n := r.notes(); len(n) != 1 || n[0].Text != "a note more" {
		t.Errorf("notes after /clear: %+v", n)
	}
}

// outsidePair is two agents Arbor did not start, in one folder, in panes
// paneA and paneB: A (the rig's, under the cursor) and B.
func outsidePair(t *testing.T, paneA, paneB string) (*diffRig, *tree.Node) {
	t.Helper()
	r := newDiffRig(t, false)
	r.node.Outside, r.node.ClaudeCwd, r.node.Process.TmuxPane = true, "/elsewhere/proj", paneA
	a := &r.s.agents
	b := claudecode.Session{ID: "B1", Name: "B1", Cwd: a.Sessions[0].Cwd, Kind: claudecode.KindInteractive, State: claudecode.StateIdle}
	a.Sessions = append(a.Sessions, b)
	a.Groups["B1"] = a.Groups["A1"]
	nb, err := r.h.tree.AddAgentNode(tree.RootID, "agent two", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	nb.ClaudeID, nb.Outside, nb.ClaudeCwd, nb.Process.TmuxPane = "B1", true, "/elsewhere/proj", paneB
	r.s.SetDiffOps(&notesDiffGit{fakeDiffGit: r.g, text: sampleDiff})
	r.s.SetCursorKey("claude:A1")
	return r, nb
}

// The reviewer's sequence: two agents Arbor did not start work in one
// folder; a note is written in A's diff, its box open, and A ends. Its notes
// and its box never become B's: the keys are held, the box says the note
// went with A's record, B has no notes, and Ctrl+S on B sends nothing of A's.
func TestNotesOfAnOutsideAgentNeverMoveToAnotherInItsFolder(t *testing.T) {
	for _, panes := range [][2]string{{"%1", "%2"}, {"", ""}} {
		t.Run(panes[0]+"/"+panes[1], func(t *testing.T) { notesNeverMove(t, panes[0], panes[1]) })
	}
}

func notesNeverMove(t *testing.T, paneA, paneB string) {
	r, nb := outsidePair(t, paneA, paneB)
	r.d(t)
	r.writeOneNote(t)
	r.press(t, "enter")
	r.s.UpdateNoteInput(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(" more")})
	// A ends: its record and its row go; the cursor lands on B.
	if err := r.h.tree.RemoveNode(r.node.ID); err != nil {
		t.Fatal(err)
	}
	a := &r.s.agents
	a.Sessions = a.Sessions[1:]
	delete(a.Groups, "A1")
	r.s.SetCursorKey("claude:B1")
	r.s.notesTidy() // the poll
	if r.s.NoteBoxOpen() || !r.s.NotesTakeKeys() || !strings.Contains(r.s.NotesHoldNotice(), "record is gone") {
		t.Fatalf("box open %v, keys %v, hold %q", r.s.NoteBoxOpen(), r.s.NotesTakeKeys(), r.s.NotesHoldNotice())
	}
	if len(a.Notes.All) != 0 {
		t.Fatalf("A's notes were kept for another record: %v", a.Notes.All)
	}
	r.press(t, "esc")
	for i := 0; i < 3 && !r.s.DiffShown(); i++ { // D until B's diff shows
		r.d(t)
	}
	if owner := r.s.agents.Diff.Owner; !strings.Contains(owner, nb.ID) || r.s.notesOf(owner, false) != nil {
		t.Fatalf("B's diff: owner %q, notes %v", owner, r.s.notesOf(owner, false))
	}
	r.press(t, "tab", "ctrl+s")
	if !strings.Contains(r.h.notice, "No notes to send") {
		t.Errorf("Ctrl+S on B: %q", r.h.notice)
	}
}

// Two agents Arbor did not start, in one folder and told apart by nothing
// Arbor knows (no pane): their notes are never sent; Ctrl+S says why and
// keeps them.
func TestNotesOfTwoOutsideAgentsArborCantTellApartAreNotSent(t *testing.T) {
	r, _ := outsidePair(t, "", "")
	r.d(t)
	r.writeOneNote(t)
	r.press(t, "ctrl+s")
	if !strings.Contains(r.h.notice, "two agents work in /elsewhere/proj") || !strings.Contains(r.h.notice, "notes are kept") || len(r.notes()) != 1 {
		t.Errorf("notice %q, %d notes", r.h.notice, len(r.notes()))
	}
}
