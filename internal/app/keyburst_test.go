package app

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/llm"
	"github.com/michaelnkr808/arbor/internal/settingsview"
	"github.com/michaelnkr808/arbor/internal/testkit"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// These recreate a user's bug: keys that reach Arbor in one burst (a
// paste, a laggy ssh link, tmux send-keys with several keys) came as ONE key
// message with several runes, which no handler knew, so "j j Enter" on Home
// opened the first place instead of the third (keyburst.go).

// upd is Update for a key, then the end of its read (burstFlushMsg) when
// the key started one: a burst runs only once its read is over.
func upd(m *Model, k tea.KeyMsg) (tea.Model, tea.Cmd) {
	_, cmd := m.Update(k)
	if m.burstGroup.on {
		_, flushed := m.Update(burstFlushMsg{seq: m.burstGroup.seq})
		cmd = tea.Batch(cmd, flushed)
	}
	return m, cmd
}

// burst is several typed keys in one message, as Bubble Tea reads them.
func burst(keys string) tea.KeyMsg {
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(keys)}
}

// teaKeyNames maps the name Bubble Tea gives each key that is not a
// character (tea.Key.String: "left", "ctrl+f", "pgdown") to its type, so the
// tests' key helpers send what Bubble Tea sends for it, not the runes of its
// name (which are a burst of several keys).
var teaKeyNames = func() map[string]tea.KeyType {
	out := map[string]tea.KeyType{}
	for t := tea.KeyType(-200); t < 200; t++ {
		if t == tea.KeyRunes {
			continue
		}
		if name := (tea.Key{Type: t}).String(); len([]rune(name)) > 1 {
			if _, ok := out[name]; !ok {
				out[name] = t
			}
		}
	}
	return out
}()

// namedKey is the key message Bubble Tea sends for a key name ("j", "left",
// "ctrl+f", "alt+x"); a name that is no key is typed as one burst.
func namedKey(name string) tea.KeyMsg {
	if t, ok := teaKeyNames[name]; ok {
		return tea.KeyMsg{Type: t}
	}
	if rest, ok := strings.CutPrefix(name, "alt+"); ok && rest != "" {
		k := namedKey(rest)
		k.Alt = true
		return k
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(name)}
}

// where is what a scene shows, in words, to compare a burst with keys pressed
// one by one.
func where(m *Model) string {
	return strings.Join([]string{"overlay=" + m.one.overlay.name(), "page=" + m.pageName(),
		"cursor=" + m.cursorID, "row=" + rowName(m), "line=" + m.line.text}, " ")
}

// rowName is the name of the list's row under the cursor ("" for none).
func rowName(m *Model) string {
	row, _ := m.agents.CursorRow()
	return row.Name
}

func TestKeyBurstOnHomeIsTheKeysOneByOne(t *testing.T) {
	one := oneScene(t, 120, 30).m
	one.View()
	pressDrawn(one, "~", "j", "j")
	homeAt := one.home.cursor
	pressDrawn(one, "enter")

	m := oneScene(t, 120, 30).m
	m.View()
	pressDrawn(m, "~")
	upd(m, burst("jj"))
	m.View()
	if m.home.cursor != homeAt || homeAt != 2 {
		t.Fatalf("the burst jj left Home's cursor on %d, one by one it is on %d (want 2)", m.home.cursor, homeAt)
	}
	pressDrawn(m, "enter")
	if got, want := where(m), where(one); got != want {
		t.Errorf("j j Enter in one burst opened %s; one by one it opens %s", got, want)
	}
}

func TestKeyBurstOnTheListIsTheKeysOneByOne(t *testing.T) {
	one := oneScene(t, 120, 30).m
	one.View()
	start := rowName(one)
	pressDrawn(one, "j", "j")
	if rowName(one) == start {
		t.Fatal("the scene's list has too few rows for j j to move")
	}
	m := oneScene(t, 120, 30).m
	m.View()
	upd(m, burst("jj"))
	m.View()
	if got, want := where(m), where(one); got != want {
		t.Errorf("jj in one burst on the list: %s; one by one: %s", got, want)
	}
}

// A burst that opens the palette types the rest into it as text, and Enter
// runs the word.
func TestKeyBurstOpensThePaletteAndTypesTheRest(t *testing.T) {
	m := oneScene(t, 120, 30).m
	m.View()
	upd(m, burst(":guide"))
	m.View()
	if !m.line.open() || m.line.text != "guide" {
		t.Fatalf("the burst :guide: palette open %v with %q, want it open with \"guide\"", m.line.open(), m.line.text)
	}
	pressDrawn(m, "enter")
	if m.pageName() != "Guide" {
		t.Errorf(":guide Enter in one burst opened %q, want the Guide", m.pageName())
	}
}

// A bracketed paste is text: on Home, where nothing takes text, it moves
// nothing.
func TestKeyBurstBracketedPasteIsNotKeys(t *testing.T) {
	m := oneScene(t, 120, 30).m
	m.View()
	pressDrawn(m, "~")
	upd(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("jj"), Paste: true})
	m.View()
	if m.home.cursor != 0 {
		t.Errorf("a pasted jj moved Home's cursor to %d", m.home.cursor)
	}
}

// The open reply box takes a burst as text, as it takes typed keys. (r
// itself opens the box only after a look at the agent's screen, so keys
// right behind r act on the list, as they do typed one by one that fast.)
func TestKeyBurstIntoTheReplyBoxIsText(t *testing.T) {
	e := newPreviewEnv(t)
	e.answerable(t)
	e.setScreen(treeIdleScreen)
	oneOnAt(e.m, 100, 30)
	e.pick(t, "arbor-live-one")
	e.key("r")
	if !e.m.agents.ReplyOpen() {
		t.Fatalf("r did not open the reply box; notice %q", e.m.notice)
	}
	e.m.View()
	_, cmd := upd(e.m, burst("zz9"))
	feed(e.m, cmd)
	if got := strings.Join(e.m.agents.ReplyLines(), "\n"); !strings.Contains(got, "zz9") {
		t.Errorf("the rest of the burst is not in the reply box: %q (notice %q, takes text %v)", got, e.m.notice, e.m.takesText())
	}
}

// A user's bug: a burst with the word "esc" in it ("esc test", "hello esc
// there") closed the reply box, as the word came as one key message whose
// name is "esc". The box takes it as text, also when it was typed while r
// looked at the screen.
func TestKeyBurstWordNamedLikeAKeyIsTextInTheReplyBox(t *testing.T) {
	e := newPreviewEnv(t)
	e.answerable(t)
	e.setScreen(treeIdleScreen)
	oneOnAt(e.m, 100, 30)
	e.pick(t, "arbor-live-one")
	e.key("r")
	if !e.m.agents.ReplyOpen() {
		t.Fatalf("r did not open the reply box; notice %q", e.m.notice)
	}
	e.m.View()
	space := tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}}
	for _, k := range []tea.KeyMsg{burst("hello"), space, burst("esc"), space, burst("there"), space, burst("enter")} {
		_, cmd := upd(e.m, k)
		feed(e.m, cmd)
	}
	if got := replyText(e.m); !e.m.agents.ReplyOpen() || !strings.Contains(got, "hello esc there enter") {
		t.Errorf("the reply box (open %v) holds %q, want hello esc there enter (notice %q)", e.m.agents.ReplyOpen(), got, e.m.notice)
	}

	s := newFoldScene(t, false, false, true)
	replyReady(t)
	s.m.View()
	_, cmd := upd(s.m, burst("resc"))
	feed(s.m, cmd)
	if got := replyText(s.m); !s.m.agents.ReplyOpen() || !strings.Contains(got, "> esc") {
		t.Errorf("r then esc in one read: the reply box (open %v) holds %q, want esc (notice %q)", s.m.agents.ReplyOpen(), got, s.m.notice)
	}
}

// A plain paste of ":", Backspace and a letter closed the line on the
// Backspace, and the letter ran on the list (c opened the start picker). A
// Backspace with a key right behind it is part of the pasted text: it does
// not close the empty line, and the rest goes on the line. Alone, it closes
// the line as before.
func TestLineBackspaceInsideAPasteKeepsTheLineOpen(t *testing.T) {
	m := oneScene(t, 120, 30).m
	m.letterHold = true
	m.View()
	var cmds []tea.Cmd
	for _, k := range []tea.KeyMsg{keyMsg(":"), {Type: tea.KeyBackspace}, keyMsg("c")} {
		_, c := m.Update(k)
		cmds = append(cmds, c)
	}
	for _, c := range cmds {
		feed(m, c)
	}
	if m.agents.PickerOpen() || !m.line.open() || m.line.text != "c" {
		t.Errorf(": Backspace c in one paste: picker %v, line open %v with %q; want the line open with c", m.agents.PickerOpen(), m.line.open(), m.line.text)
	}

	m = oneScene(t, 120, 30).m
	m.letterHold = true
	m.View()
	upd(m, keyMsg(":"))
	_, c := m.Update(tea.KeyMsg{Type: tea.KeyBackspace})
	feed(m, c)
	if m.line.open() {
		t.Errorf("Backspace alone on the empty line left it open")
	}
}

// A burst with a carriage return inside the text ran the line on it, with
// the rest of the text cut off and refused on the list. An Enter with a key
// right behind it is part of the pasted text: the line runs nothing, takes
// the rest, and says so. An Enter at the end of the read runs the line.
func TestLineEnterInsideAPasteRunsNothing(t *testing.T) {
	m := oneScene(t, 120, 30).m
	m.letterHold = true
	m.View()
	var cmds []tea.Cmd
	for _, k := range []tea.KeyMsg{keyMsg(":"), burst("abc"), {Type: tea.KeyEnter}, burst("def")} {
		_, c := m.Update(k)
		cmds = append(cmds, c)
	}
	for _, c := range cmds {
		feed(m, c)
	}
	if strings.Contains(m.notice, "Unknown command") || !m.line.open() || m.line.text != "abcdef" {
		t.Errorf(":abc Enter def in one read: line open %v with %q, notice %q; want the line open with abcdef", m.line.open(), m.line.text, m.notice)
	}
	if !strings.Contains(m.notice, "line break") {
		t.Errorf("the line break was not said: notice %q", m.notice)
	}

	m = oneScene(t, 120, 30).m
	m.letterHold = true
	m.View()
	upd(m, keyMsg(":"))
	upd(m, burst("guide"))
	_, c := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	feed(m, c)
	if m.pageName() != "Guide" {
		t.Errorf(":guide then Enter at the end of the read opened %q, want the Guide", m.pageName())
	}
}

// A plain paste with a tab character in it completed the folder halfway
// through the paste. A Tab with a key right behind it is part of the pasted
// text and completes nothing; at the end of the read it completes.
func TestLineTabInsideAPasteCompletesNothing(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "alpha"), 0o755); err != nil {
		t.Fatal(err)
	}
	m := oneScene(t, 120, 30).m
	m.letterHold = true
	m.View()
	var cmds []tea.Cmd
	for _, k := range []tea.KeyMsg{keyMsg(":"), burst("project add " + dir + "/al"), {Type: tea.KeyTab}, burst("xyz")} {
		_, c := m.Update(k)
		cmds = append(cmds, c)
	}
	for _, c := range cmds {
		feed(m, c)
	}
	if want := "project add " + dir + "/alxyz"; m.line.text != want {
		t.Errorf("a tab inside the paste: the line holds %q, want %q", m.line.text, want)
	}

	m = oneScene(t, 120, 30).m
	m.letterHold = true
	m.View()
	upd(m, keyMsg(":"))
	upd(m, burst("project add "+dir+"/al"))
	_, c := m.Update(tea.KeyMsg{Type: tea.KeyTab})
	feed(m, c)
	if !strings.Contains(m.line.text, "alpha") {
		t.Errorf("Tab at the end of the read did not complete: the line holds %q", m.line.text)
	}
}

// runReads gives Arbor each read in turn: its key messages, then the end of
// its read (burstFlushMsg) when it started one. The ticks come last, as
// every read arrived within the hold's moment of the one before.
func runReads(m *Model, reads [][]tea.KeyMsg) {
	var cmds []tea.Cmd
	for _, read := range reads {
		for _, k := range read {
			_, c := m.Update(k)
			m.View()
			cmds = append(cmds, c)
		}
		if m.burstGroup.on {
			_, c := m.Update(burstFlushMsg{seq: m.burstGroup.seq})
			cmds = append(cmds, c)
		}
	}
	for _, c := range cmds {
		for _, next := range feed(m, c) {
			feed(m, next)
		}
	}
}

// The review's case: a paste that opens the ":" (or "/") line itself, empties
// it with Backspaces and goes on with a letter and Enter, in one read or split
// across two reads at any point. The line never closes on a Backspace with
// keys behind it, so no letter runs on the list: no picker, no name question,
// no other question, the cursor where it was.
func TestAPasteThatOpensTheLineNeverRunsItsLettersOnTheList(t *testing.T) {
	bs := tea.KeyMsg{Type: tea.KeyBackspace}
	enter := tea.KeyMsg{Type: tea.KeyEnter}
	for _, open := range []string{":", "/"} {
		for _, letter := range []string{"c", "d"} {
			keys := []tea.KeyMsg{keyMsg(open), burst("ab"), bs, bs, bs, keyMsg(letter), enter}
			splits := map[string][][]tea.KeyMsg{
				"one read": {{burst(open + "ab"), bs, bs, bs, keyMsg(letter), enter}},
			}
			for p := 1; p < len(keys); p++ {
				splits["split at "+strconv.Itoa(p)] = [][]tea.KeyMsg{keys[:p], keys[p:]}
			}
			for name, reads := range splits {
				t.Run(open+letter+"/"+name, func(t *testing.T) {
					m := oneScene(t, 120, 30).m
					m.letterHold = true
					m.View()
					cursor := m.cursorID
					runReads(m, reads)
					if m.agents.PickerOpen() || m.agents.PromptOpen() || m.tv.ConfirmOpen() || m.cursorID != cursor {
						t.Errorf("a key of the paste ran on the list: picker %v, prompt %v, question %v, cursor %s (was %s), line %v %q, notice %q",
							m.agents.PickerOpen(), m.agents.PromptOpen(), m.tv.ConfirmOpen(), m.cursorID, cursor, m.line.open(), m.line.text, m.notice)
					}
				})
			}
		}
	}
}

// A read that opens the line itself: a tab inside it completes nothing and a
// line break inside it runs nothing (the rest goes on the line, and the
// bottom line says so), as for a line that was already open.
func TestAPasteThatOpensTheLineTakesTabAndLineBreakAsText(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "alpha"), 0o755); err != nil {
		t.Fatal(err)
	}
	space := tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}}
	m := oneScene(t, 120, 30).m
	m.letterHold = true
	m.View()
	runReads(m, [][]tea.KeyMsg{{burst(":project"), space, burst("add"), space, burst(dir + "/al"), {Type: tea.KeyTab}, burst("xyz")}})
	if want := "project add " + dir + "/alxyz"; !m.line.open() || m.line.text != want {
		t.Errorf("a tab inside a read that opened the line: line %v %q, want %q", m.line.open(), m.line.text, want)
	}

	m = oneScene(t, 120, 30).m
	m.letterHold = true
	m.View()
	runReads(m, [][]tea.KeyMsg{{burst(":guide"), {Type: tea.KeyEnter}, burst("jj")}})
	if m.pageName() == "Guide" || !m.line.open() || m.line.text != "guidejj" || !strings.Contains(m.notice, "line break") {
		t.Errorf("a line break inside a read that opened the line: page %q, line %v %q, notice %q", m.pageName(), m.line.open(), m.line.text, m.notice)
	}

	m = oneScene(t, 120, 30).m
	m.letterHold = true
	m.View()
	runReads(m, [][]tea.KeyMsg{{burst(":guide"), {Type: tea.KeyEnter}}})
	if m.pageName() != "Guide" {
		t.Errorf(":guide and Enter as the read's last key opened %q, want the Guide", m.pageName())
	}
}

func TestAPasteThatOpensTheLineNeverRunsIt(t *testing.T) {
	bs := tea.KeyMsg{Type: tea.KeyBackspace}
	for _, open := range []string{":", "/"} {
		s := newCloseEnv(t)
		s.m.letterHold = true
		s.m.View()
		runReads(s.m, [][]tea.KeyMsg{{burst(open + "ab"), bs, bs, bs, keyMsg("c"), {Type: tea.KeyEnter}}})
		if s.m.closeAsking() || !s.m.line.open() || s.m.line.text != "c" || !strings.Contains(s.m.notice, "line break") {
			t.Errorf("%s plain: question %v, line %v %q, notice %q; want the line open with c", open, s.m.closeAsking(), s.m.line.open(), s.m.line.text, s.m.notice)
		}

		s = newCloseEnv(t)
		s.m.letterHold = true
		s.m.View()
		runReads(s.m, [][]tea.KeyMsg{{{Type: tea.KeyRunes, Runes: []rune(open + "ab\x7f\x7f\x7fc\r"), Paste: true}}})
		if s.m.closeAsking() || s.m.line.open() {
			t.Errorf("%s bracketed: question %v, line %v %q, notice %q", open, s.m.closeAsking(), s.m.line.open(), s.m.line.text, s.m.notice)
		}
	}
}

func TestEscInsideAReadDropsTheRest(t *testing.T) {
	m := oneScene(t, 120, 30).m
	m.letterHold = true
	m.View()
	cursor := m.cursorID
	runReads(m, [][]tea.KeyMsg{{burst(":ab"), {Type: tea.KeyEsc}, burst("jj")}})
	if !m.line.open() || m.line.text != "ab" || m.cursorID != cursor || !strings.Contains(m.notice, "Esc inside the paste") {
		t.Errorf("line %v, cursor %s (was %s), notice %q", m.line.open(), m.cursorID, cursor, m.notice)
	}
}

// A then a digit in one burst answers with that option: A's options are
// drawn between the two keys, as between two presses, and the user's own A
// brought them up.
func TestKeyBurstAThenADigitAnswers(t *testing.T) {
	e := newPreviewEnv(t)
	e.answerable(t)
	e.setScreen(treePermScreen)
	oneOnAt(e.m, 100, 30)
	e.pick(t, "arbor-live-one")
	e.m.View()
	_, cmd := upd(e.m, burst("A3"))
	feed(e.m, cmd)
	if got := e.sent(t); len(got) != 1 || !strings.HasSuffix(got[0], "-t %400 -l -- 3") {
		t.Errorf("the burst A3 typed %q, want option 3 (notice %q)", got, e.m.notice)
	}
}

// replyReady makes the fold scene's child show an idle input line, so r's
// look at its screen opens the reply box.
func replyReady(t *testing.T) {
	capture := filepath.Join(t.TempDir(), "capture.txt")
	if err := os.WriteFile(capture, []byte(treeIdleScreen), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_TMUX_CAPTURE", capture)
	t.Setenv("FAKE_TMUX_PANEINFO", "child-tmux\tclaude\t400\tclaude")
}

// replyText is what the open reply box holds ("" when it is closed).
func replyText(m *Model) string { return strings.Join(m.agents.ReplyLines(), "\n") }

// The reviewer's and a user's bug: a reply typed right behind r in one
// burst ran on the list while r looked at the screen. "rready" opened the
// delete question with d and confirmed it with y. Now the rest waits for the
// box and goes into it.
func TestKeyBurstReplyBehindRNeverRunsOnTheList(t *testing.T) {
	s := newFoldScene(t, false, false, true)
	replyReady(t)
	now := time.Unix(1_700_000_000, 0)
	s.m.one.now = func() time.Time { return now }
	s.m.View()
	_, cmd := upd(s.m, burst("rready"))
	if s.m.tv.ConfirmOpen() || s.m.tv.AgentFoldOpen() || s.m.tv.StopPending() {
		t.Fatalf("a key of the reply ran on the list: a question opened (notice %q)", s.m.notice)
	}
	feed(s.m, cmd)
	if s.m.tv.ConfirmOpen() || s.m.tv.AgentFoldOpen() || strings.Contains(s.m.notice, "Delet") {
		t.Fatalf("a key of the reply ran on the list (notice %q)", s.m.notice)
	}
	if s.m.tree.Get(s.child.ID) == nil {
		t.Fatal("the child was deleted")
	}
	if got := replyText(s.m); !strings.Contains(got, "> ready") {
		t.Errorf("the reply box does not hold the burst's text: %q (notice %q)", got, s.m.notice)
	}
}

// Regression on a worktree agent: "rupdate it" comes as "rupdate", a
// space and "it". u must not fold; the box gets "update it". The same holds
// for r and u typed as two keys before the look ends.
func TestKeyBurstReplyWithASpaceOnAWorktreeAgentNeverFolds(t *testing.T) {
	for _, keys := range [][]tea.KeyMsg{
		{burst("rupdate"), {Type: tea.KeySpace}, burst("it")},
		{keyMsg("r"), keyMsg("u")},
	} {
		s := newFoldScene(t, false, false, true)
		replyReady(t)
		s.m.View()
		var cmds []tea.Cmd
		for _, k := range keys {
			_, cmd := upd(s.m, k)
			cmds = append(cmds, cmd)
		}
		for _, c := range cmds {
			feed(s.m, c)
		}
		want := "update it"
		if len(keys) == 2 {
			want = "u"
		}
		if s.m.tv.AgentFoldOpen() || s.m.tv.ConfirmOpen() || strings.Contains(s.m.notice, "Fold") {
			t.Errorf("%q: u folded the worktree agent (notice %q)", want, s.m.notice)
		}
		if got := replyText(s.m); !strings.Contains(got, "> "+want) {
			t.Errorf("the reply box holds %q, want %q (notice %q)", got, want, s.m.notice)
		}
	}
}

// Regression on a plain agent: "rsay hello" put nothing in the box,
// o said it moved and s wrote hide_summaries to the settings.
func TestKeyBurstReplyOnAPlainAgentTouchesNoSetting(t *testing.T) {
	e := newPreviewEnv(t)
	e.answerable(t)
	e.setScreen(treeIdleScreen)
	oneOnAt(e.m, 100, 30)
	e.pick(t, "arbor-live-one")
	e.m.View()
	hide := e.m.keys.settings.HideSummaries
	var cmds []tea.Cmd
	for _, k := range []tea.KeyMsg{burst("rsay"), {Type: tea.KeySpace}, burst("hello")} {
		_, cmd := upd(e.m, k)
		cmds = append(cmds, cmd)
	}
	for _, c := range cmds {
		feed(e.m, c)
	}
	if e.m.keys.settings.HideSummaries != hide {
		t.Error("s of the reply changed the summaries setting")
	}
	if got := replyText(e.m); !strings.Contains(got, "> say hello") {
		t.Errorf("the reply box holds %q, want say hello (notice %q)", got, e.m.notice)
	}
}

// When the box does not open (the agent is busy), what was typed behind r is
// dropped and the bottom line says so; none of it runs.
func TestKeyBurstReplyBehindRIsDroppedWhenTheBoxDoesNotOpen(t *testing.T) {
	e := newPreviewEnv(t)
	e.answerable(t)
	e.setScreen(treePermScreen) // a question on screen: no reply box
	oneOnAt(e.m, 100, 30)
	e.pick(t, "arbor-live-one")
	e.m.View()
	_, cmd := upd(e.m, burst("rsay"))
	feed(e.m, cmd)
	if e.m.agents.ReplyOpen() {
		t.Skip("the box opened on this screen")
	}
	if !strings.Contains(e.m.notice, "not taken") || !strings.Contains(e.m.notice, "say") {
		t.Errorf("the dropped keys were not named: notice %q", e.m.notice)
	}
}

// A burst against a question that came up by itself never answers it: y is
// not safe in a burst, so the read is refused.
func TestKeyBurstIsHeldByAQuestionThatCameUpByItself(t *testing.T) {
	s := newFoldScene(t, false, true, false)
	s.m.tv.Factory = func(string, string, string) (llm.Provider, error) {
		return &testkit.FakeProvider{Chunks: []string{"The child added b.txt."}}, nil
	}
	now := time.Unix(1_700_000_000, 0)
	s.m.one.now = func() time.Time { return now }
	s.m.View()
	foldToMerge(s.m)
	s.m.View()
	now = now.Add(200 * time.Millisecond)
	putFile(t, filepath.Join(s.parent.WorktreePath, "a.txt"), "changed, not committed\n")
	_, merge := s.m.Update(keyMsg("y"))
	s.m.View()
	feed(s.m, merge) // the "Ask parent to merge?" question comes up by itself
	if !strings.Contains(s.m.tv.ConfirmHint(), "Ask ") {
		t.Fatalf("the failed merge did not ask: hint %q, notice %q", s.m.tv.ConfirmHint(), s.m.notice)
	}
	s.m.View()
	_, cmd := upd(s.m, burst("yy"))
	feed(s.m, cmd)
	if !s.m.tv.ConfirmOpen() || !strings.Contains(s.m.tv.ConfirmHint(), "Ask ") || !strings.Contains(s.m.notice, "taken") {
		t.Errorf("the burst yy answered a question that came up by itself (hint %q, notice %q)", s.m.tv.ConfirmHint(), s.m.notice)
	}
}

// A long burst with one key that is not safe is refused whole, moves and
// all, and said so.
func TestKeyBurstTooLongForTheListIsRefused(t *testing.T) {
	m := oneScene(t, 120, 30).m
	m.View()
	start := rowName(m)
	upd(m, burst("jjjjjjjjjd"))
	m.View()
	if rowName(m) != start || !strings.Contains(m.notice, "none was taken") {
		t.Errorf("a 10-key burst with d on the list: row %q (was %q), notice %q", rowName(m), start, m.notice)
	}
}

// The second review's sequences: keys typed while r looks at the screen that
// are not letters (Backspace for a typo, an arrow, Enter, Esc) must not let
// the letters after them reach the list, where d y deletes the agent.
func TestKeyBurstNoKeyReachesTheListWhileRLooks(t *testing.T) {
	bs, left, enter, esc := tea.KeyMsg{Type: tea.KeyBackspace}, tea.KeyMsg{Type: tea.KeyLeft}, tea.KeyMsg{Type: tea.KeyEnter}, tea.KeyMsg{Type: tea.KeyEsc}
	for _, c := range []struct {
		name  string
		keys  []tea.KeyMsg
		reply string // what the box holds afterwards; "" when it must be closed
		note  string // a word of the last notice
	}{
		{"backspace edits the kept text", []tea.KeyMsg{burst("rredy"), bs, bs, burst("ady")}, "ready", ""},
		{"an arrow is not taken", []tea.KeyMsg{burst("rrdy"), left, burst("dy")}, "rdydy", ""},
		{"enter keeps the text", []tea.KeyMsg{burst("ryes"), enter}, "yes", ""},
		{"esc cancels the box", []tea.KeyMsg{burst("rno"), esc, burst("dy")}, "", "cancelled"},
	} {
		s := newFoldScene(t, false, false, true)
		replyReady(t)
		now := time.Unix(1_700_000_000, 0)
		s.m.one.now = func() time.Time { return now }
		s.m.View()
		var cmds []tea.Cmd
		for _, k := range c.keys {
			_, cmd := upd(s.m, k)
			cmds = append(cmds, cmd)
			if s.m.tv.ConfirmOpen() || s.m.tv.AgentFoldOpen() {
				t.Fatalf("%s: %q reached the list: a question opened (notice %q)", c.name, k.String(), s.m.notice)
			}
		}
		for _, cmd := range cmds {
			feed(s.m, cmd)
		}
		if s.m.tree.Get(s.child.ID) == nil || strings.Contains(s.m.notice, "Delet") || s.m.tv.ConfirmOpen() {
			t.Errorf("%s: a key reached the list (notice %q)", c.name, s.m.notice)
		}
		switch got := replyText(s.m); {
		case c.reply == "" && s.m.agents.ReplyOpen():
			t.Errorf("%s: the box opened after Esc: %q", c.name, got)
		case c.reply != "" && !strings.Contains(got, "> "+c.reply):
			t.Errorf("%s: the box holds %q, want %q (notice %q)", c.name, got, c.reply, s.m.notice)
		}
		if c.note != "" && !strings.Contains(s.m.notice, c.note) {
			t.Errorf("%s: notice %q, want it to say %q", c.name, s.m.notice, c.note)
		}
	}
}

// While the look runs (it can wait for another Arbor window's lock on the
// project), the bottom line says why keys do not act, and Enter says the text
// is kept rather than dropping it without a word.
func TestKeyBurstReplyWaitSaysWhy(t *testing.T) {
	s := newFoldScene(t, false, false, true)
	replyReady(t)
	s.m.View()
	upd(s.m, burst("rab"))
	if s.m.notice != replyWaitNote {
		t.Errorf("keys kept for the box: notice %q, want %q", s.m.notice, replyWaitNote)
	}
	s.m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if !strings.Contains(s.m.notice, "kept") {
		t.Errorf("Enter during the look: notice %q, want it to say the text is kept", s.m.notice)
	}
}

// A long read refused by the cap says to type a reply again (r and a reply
// whose look could not start lose it).
func TestKeyBurstCapNoticeSaysToTypeTheReplyAgain(t *testing.T) {
	m := oneScene(t, 120, 30).m
	m.View()
	upd(m, burst("confirmedit"))
	if !strings.Contains(m.notice, "press r first") {
		t.Errorf("notice %q, want it to say to type the reply again", m.notice)
	}
}

// The Identities page's text boxes take a long burst as text, as the other
// boxes do: the cap is for the list.
func TestKeyBurstLongBurstIntoAnIdentityName(t *testing.T) {
	e := rolesEnv(t)
	press(e.m, "n")
	press(e.m, "1") // an agent: the name box opens
	if e.m.keys.RoleMode() != settingsview.RoleName {
		t.Fatalf("n 1 did not start a new identity's name: mode %v", e.m.keys.RoleMode())
	}
	e.m.View()
	upd(e.m, burst("reviewerofthings"))
	if got := e.m.keys.RoleInput().Value(); !strings.Contains(got, "reviewerofthings") || strings.Contains(e.m.notice, "none was taken") {
		t.Errorf("the name box holds %q (notice %q)", got, e.m.notice)
	}
}

// Regression: words without bracketed-paste markers come as short
// messages split by spaces, none longer than burstMax. The whole read is
// counted, so none of it runs on the list (s wrote a setting, Enter showed an
// agent, c opened the start picker).
func TestKeyBurstUnbracketedPasteOfWordsIsRefusedWhole(t *testing.T) {
	m := oneScene(t, 120, 30).m
	m.View()
	start, hide := where(m), m.keys.settings.HideSummaries
	var cmds []tea.Cmd
	for i, word := range strings.Split("please update the docs and say yes", " ") {
		if i > 0 {
			_, c := m.Update(tea.KeyMsg{Type: tea.KeySpace})
			cmds = append(cmds, c)
		}
		_, c := m.Update(namedKey(word))
		cmds = append(cmds, c)
	}
	for _, c := range cmds {
		feed(m, c) // the end of the read comes in once burstGap is over
	}
	m.View()
	if where(m) != start || m.keys.settings.HideSummaries != hide || m.agents.PickerOpen() {
		t.Errorf("a key of the paste ran: %s (was %s), picker %v", where(m), start, m.agents.PickerOpen())
	}
	if !strings.Contains(m.notice, "none was taken") {
		t.Errorf("the refused paste was not said: notice %q", m.notice)
	}
}

// r and Esc in one read: Esc cancels the reply r asked for; the box never
// opens and Esc does not go to Home.
func TestKeyBurstRThenEscCancelsTheReply(t *testing.T) {
	s := newFoldScene(t, false, false, true)
	replyReady(t)
	s.m.View()
	_, c1 := s.m.Update(keyMsg("r"))
	_, c2 := s.m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	feed(s.m, c1)
	feed(s.m, c2)
	if s.m.agents.ReplyOpen() || s.m.one.overlay == ovHome {
		t.Errorf("r Esc: reply box open %v, overlay %q (notice %q)", s.m.agents.ReplyOpen(), s.m.one.overlay.name(), s.m.notice)
	}
}

// r and a reply longer than burstMax in one read ("rupdate it" is r, then
// "update", a space and "it") still lands in the box: the cap refuses a long
// read only when it does not start r's look.
func TestKeyBurstLongReplyBehindRInOneRead(t *testing.T) {
	s := newFoldScene(t, false, false, true)
	replyReady(t)
	s.m.View()
	var cmds []tea.Cmd
	for _, k := range []tea.KeyMsg{burst("rupdate"), {Type: tea.KeySpace}, burst("it")} {
		_, c := s.m.Update(k)
		cmds = append(cmds, c)
	}
	for _, c := range cmds {
		for _, next := range feed(s.m, c) { // the end of the read, then r's look
			feed(s.m, next)
		}
	}
	if s.m.tv.AgentFoldOpen() || s.m.tv.ConfirmOpen() {
		t.Fatalf("a key of the reply ran on the list (notice %q)", s.m.notice)
	}
	if got := replyText(s.m); !strings.Contains(got, "> update it") {
		t.Errorf("the box holds %q, want update it (notice %q)", got, s.m.notice)
	}
}

// The third review's case: Enter on an identity request starts the details' load,
// and "yy" (or "ky") arrives in one read before the answer. The read is held
// for burstGap; the answer lands meanwhile. It must count as come up by
// itself (the keys were typed before it), so the held keys are held by
// the rule and nothing and nothing is installed.
func TestKeyBurstHeldReadDoesNotAnswerWhatLandedMeanwhile(t *testing.T) {
	for _, keys := range []string{"yy", "ky"} {
		sc := requestScene(t)
		m := sc.m
		r, err := m.ws.ProposeCraft(workspace.CraftProposal{ProjectID: sc.a.ID, Lead: "boss", Name: "Stats", Data: []byte(statsCraft)}, m.oneNow())
		if err != nil {
			t.Fatal(err)
		}
		openOn(m, "request:"+r.ID)
		now := m.oneNow()
		m.one.now = func() time.Time { return now } // the read's wait is 25 ms: no time to read the details
		enter := pressCmd(m, "enter")
		m.Update(burst(keys)) // typed before the details' answer
		settleInbox(m, enter) // the answer, then a draw
		if m.burstGroup.on {
			_, c := m.Update(burstFlushMsg{seq: m.burstGroup.seq})
			settleInbox(m, c)
		}
		if _, err := os.Stat(m.ws.RolePath("stats.md")); err == nil {
			t.Errorf("%q typed before the request's details came up installed the identity (notice %q)", keys, m.notice)
		}
	}
}

// Ctrl+C inside a held read that is then refused still quits.
func TestKeyBurstCtrlCInARefusedReadQuits(t *testing.T) {
	m := oneScene(t, 120, 30).m
	m.View()
	m.Update(burst("please"))
	m.Update(tea.KeyMsg{Type: tea.KeySpace})
	m.Update(burst("update"))
	_, c := m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	m.Update(burstFlushMsg{seq: m.burstGroup.seq})
	if !isQuit(c) {
		t.Error("Ctrl+C in a pasted read did not quit")
	}
}

// Keys right behind a refused paste (its tail) are refused too, and the
// bottom line says so.
func TestKeyBurstTailOfARefusedPasteIsSaid(t *testing.T) {
	m := oneScene(t, 120, 30).m
	m.View()
	start := where(m)
	upd(m, burst("pleaseupdatethedocs"))
	m.Update(burst("jj")) // the next piece of the same paste
	if where(m) != start || !strings.Contains(m.notice, burstTailNote) {
		t.Errorf("the paste's tail: %s (was %s), notice %q", where(m), start, m.notice)
	}
}

// An arrow during r's look is not taken, and the bottom line says so even
// after the text that follows it and after the box opens.
func TestKeyBurstArrowDuringTheLookIsSaid(t *testing.T) {
	s := newFoldScene(t, false, false, true)
	replyReady(t)
	s.m.View()
	var cmds []tea.Cmd
	for _, k := range []tea.KeyMsg{burst("rab"), {Type: tea.KeyLeft}, burst("cd")} {
		_, c := upd(s.m, k)
		cmds = append(cmds, c)
	}
	if !strings.Contains(s.m.notice, "left") {
		t.Errorf("during the look: notice %q does not name the arrow", s.m.notice)
	}
	for _, c := range cmds {
		feed(s.m, c)
	}
	if !strings.Contains(replyText(s.m), "> abcd") || !strings.Contains(s.m.notice, "left") {
		t.Errorf("after the look: box %q, notice %q", replyText(s.m), s.m.notice)
	}
}

// A rule (added after CI split a paste across reads): a burst on the
// list runs only when all its keys are safe (moving, Enter, ":" or "/" and
// text, r and a reply, A and a digit). Any other letter refuses the whole
// burst, so a paste split anywhere can never run d y on an agent.
func TestKeyBurstWithAnUnsafeLetterIsRefusedWhole(t *testing.T) {
	for _, keys := range []string{"dy", "today", "wn", "jd"} {
		s := newFoldScene(t, false, false, true)
		s.m.View()
		start := where(s.m)
		_, c := upd(s.m, burst(keys))
		feed(s.m, c)
		if s.m.tree.Get(s.child.ID) == nil || s.m.tv.ConfirmOpen() || s.m.tv.AgentFoldOpen() || where(s.m) != start {
			t.Errorf("%q ran on the list: %s (was %s), notice %q", keys, where(s.m), start, s.m.notice)
		}
		if !strings.Contains(s.m.notice, "one key at a time") {
			t.Errorf("%q: notice %q does not say to type it one key at a time", keys, s.m.notice)
		}
	}
}

// r on a row where it opens nothing: the reply behind it is not run on the
// list either.
func TestKeyBurstReplyBehindRWhereROpensNothing(t *testing.T) {
	m := oneScene(t, 120, 30).m
	m.View()
	m.agents.SetCursorKey(m.agents.AgentRows()[0].Key) // a project heading: no agent to reply to
	start := where(m)
	_, c := upd(m, burst("rdy"))
	feed(m, c)
	if where(m) != start || m.tv.ConfirmOpen() {
		t.Errorf("the keys behind r ran: %s (was %s), notice %q", where(m), start, m.notice)
	}
}

// r and a name on the Projects page opens the rename box and types the name
// into it, rather than dropping it as "opened nothing".
func TestKeyBurstRenameOnTheProjectsPageTakesTheName(t *testing.T) {
	sc := oneScene(t, 120, 30)
	m := sc.m
	openSwitcherOn(t, m, sc.a.ID)
	m.View()
	upd(m, burst("rnew"))
	if m.switcher == nil || m.switcher.mode != ui.SwitchRename || !strings.Contains(m.switcher.input.Value(), "new") {
		t.Errorf("r new on the Projects page: switcher %+v, notice %q", m.switcher, m.notice)
	}
}

// Regression: Enter on a request row starts the read of its details,
// and a y typed right behind it (a separate key) landed on the row, where y
// approves at once. Keys typed while the details are read are held and
// dropped with a notice when the panel opens; they never answer it.
func TestKeysTypedWhileARequestIsReadAreNotTaken(t *testing.T) {
	sc := requestScene(t)
	m := sc.m
	r, err := m.ws.ProposeCraft(workspace.CraftProposal{ProjectID: sc.a.ID, Lead: "boss", Name: "Stats", Data: []byte(statsCraft)}, m.oneNow())
	if err != nil {
		t.Fatal(err)
	}
	openOn(m, "request:"+r.ID)
	now := m.oneNow()
	m.one.now = func() time.Time { return now }
	enter := pressCmd(m, "enter")
	_, y := m.Update(keyMsg("y")) // ~10 ms later, before the details' answer
	settleInbox(m, enter)
	settleInbox(m, y)
	m.View()
	if _, err := os.Stat(m.ws.RolePath("stats.md")); err == nil {
		t.Fatalf("y typed while the request was read approved it (notice %q)", m.notice)
	}
	if !strings.Contains(m.notice, "Not taken") || !strings.Contains(m.notice, "y") {
		t.Errorf("the held y was not named: notice %q", m.notice)
	}
}

// The known gap: a paste that starts with a one-letter word ("u
// please merge") comes from Bubble Tea as "u", a space and "please merge":
// the u ran at once as a key (a fold) before the rest showed it was a
// paste. Now a lone letter waits burstGap for what comes right behind it; a
// space and more text make the read a paste, refused whole.
func TestKeyBurstPasteStartingWithALetterIsRefusedWhole(t *testing.T) {
	s := newFoldScene(t, false, false, true)
	s.m.letterHold = true
	s.m.View()
	for _, k := range []tea.KeyMsg{keyMsg("u"), {Type: tea.KeySpace}, burst("please")} {
		s.m.Update(k)
	}
	if s.m.tv.AgentFoldOpen() {
		t.Fatalf("u of the paste folded before the read was counted (notice %q)", s.m.notice)
	}
	s.m.Update(burstFlushMsg{seq: s.m.burstGroup.seq})
	if s.m.tv.AgentFoldOpen() || s.m.tv.ConfirmOpen() {
		t.Fatalf("u of the paste folded the agent (notice %q)", s.m.notice)
	}
	if !strings.Contains(s.m.notice, "none was taken") {
		t.Errorf("the paste was not refused whole: notice %q", s.m.notice)
	}
}

// A letter typed alone still does what it does, once its read is over; a
// key typed right after it (no space) runs it at once, then itself.
func TestKeyBurstALoneLetterStillRuns(t *testing.T) {
	s := newFoldScene(t, false, false, true)
	s.m.letterHold = true
	s.m.View()
	s.m.Update(keyMsg("u"))
	if !s.m.burstGroup.on {
		t.Fatal("u was not held for the rest of its read")
	}
	s.m.Update(burstFlushMsg{seq: s.m.burstGroup.seq})
	if !s.m.tv.AgentFoldOpen() {
		t.Fatalf("u alone did not fold (notice %q)", s.m.notice)
	}

	s = newFoldScene(t, false, false, true)
	s.m.letterHold = true
	s.m.View()
	s.m.Update(keyMsg("u"))
	s.m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if !s.m.tv.AgentFoldOpen() {
		t.Errorf("u then Esc: u did not run before Esc (notice %q)", s.m.notice)
	}
	if s.m.notice != answerAloneNote {
		t.Errorf("u then Esc: the Esc right behind the u that opened the fold was taken (notice %q)", s.m.notice)
	}
}

// Regression (a related family): u opens the fold; the merge question comes up
// once the summary is written, with no key typed since. A y pressed the
// moment it is drawn answers it: the user's own key brought it up. (It was
// held as "came up by itself" for half a second.)
func TestYRightAfterTheFoldQuestionTheUserOpenedMerges(t *testing.T) {
	s := newFoldScene(t, false, true, false)
	s.m.tv.Factory = func(string, string, string) (llm.Provider, error) {
		return &testkit.FakeProvider{Chunks: []string{"The child added b.txt."}}, nil
	}
	now := time.Unix(1_700_000_000, 0)
	s.m.one.now = func() time.Time { return now }
	s.m.View()
	foldToMerge(s.m)
	if !strings.Contains(s.m.tv.ConfirmHint(), "Merge") {
		t.Fatalf("the fold did not ask: hint %q, notice %q", s.m.tv.ConfirmHint(), s.m.notice)
	}
	s.m.View()
	now = now.Add(100 * time.Millisecond)
	_, merge := s.m.Update(keyMsg("y"))
	if strings.Contains(s.m.notice, "not taken") || !strings.Contains(s.m.notice, "Merging") {
		t.Fatalf("y on the question u brought up was not taken: notice %q", s.m.notice)
	}
	feed(s.m, merge)
}
