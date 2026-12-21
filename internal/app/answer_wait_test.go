package app

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/inboxview"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func waitOnAnUnreadRow(t *testing.T) (*previewEnv, tea.Cmd) {
	t.Helper()
	return waitOnAnUnreadRowAt(t, nil)
}

func waitOnAnUnreadRowAt(t *testing.T, clock func() time.Time) (*previewEnv, tea.Cmd) {
	t.Helper()
	e := newInboxPreviewEnv(t, treePermScreen)
	e.pick(t, "arbor-live-one")
	other := ""
	for _, r := range e.m.agents.InboxRows() {
		if r.TmuxName != "" && r.Name != "arbor-live-one" {
			other = r.Key
			break
		}
	}
	if other == "" {
		t.Fatal("no other agent row")
	}
	here, _ := e.m.agents.CursorRow()
	e.m.agents.PointAgentsAt(other)
	feed(e.m, e.m.agentsAfterKey())
	e.m.agents.PointAgentsAt(here.Key)
	e.m.one.now = clock
	_, cmd := e.m.Update(keyMsg("A"))
	if cmd == nil || !e.m.agents.AnswerWaiting() {
		t.Fatalf("A did not start a wait: command %v, notice %q", cmd != nil, e.m.notice)
	}
	return e, cmd
}

func landsWithoutChoices(t *testing.T, e *previewEnv, cmd tea.Cmd, after string) {
	t.Helper()
	if e.m.agents.AnswerWaiting() {
		t.Errorf("%s: the wait is still on", after)
	}
	feed(e.m, cmd)
	if e.m.agents.AnswerModeOn() {
		t.Errorf("%s: the choices opened when the read landed (notice %q)", after, e.m.notice)
	}
	e.m.View()
	e.key("1")
	if got := e.sent(t); len(got) != 0 {
		t.Errorf("%s: a digit typed %q", after, got)
	}
}

func unreadInboxRow(t *testing.T) *previewEnv {
	t.Helper()
	e := newInboxPreviewEnv(t, treePermScreen)
	fromInbox(t, e)
	it, _ := e.m.inbox.Selected(e.m.inboxItems())
	for _, r := range e.m.agents.InboxRows() {
		if r.Key != it.RowKey && r.TmuxName != "" {
			e.m.agents.PointAgentsAt(r.Key)
			feed(e.m, e.m.agentsAfterKey())
			return e
		}
	}
	t.Fatal("no other agent row to read first")
	return nil
}

func TestInboxAWaitsForTheScreenInsteadOfAskingForASecondA(t *testing.T) {
	e := unreadInboxRow(t)
	_, cmd := e.m.Update(keyMsg("A"))
	if cmd == nil || strings.Contains(e.m.notice, "press A again") || !strings.HasPrefix(e.m.notice, "Reading ") {
		t.Fatalf("A on an unread inbox row: command %v, notice %q", cmd != nil, e.m.notice)
	}
	if e.m.agents.AnswerModeOn() {
		t.Fatal("the choices opened before the screen was read")
	}
	feed(e.m, cmd)
	if !e.m.agents.AnswerModeOn() {
		t.Errorf("the choices did not open after the read; notice %q", e.m.notice)
	}
}

func TestADigitRightBehindAWhileWaitingIsNotAnAnswer(t *testing.T) {
	e := unreadInboxRow(t)
	e.m.letterHold = true
	_, cmd := e.m.Update(keyMsg("A"))
	if cmd == nil {
		t.Fatalf("no read; notice %q", e.m.notice)
	}
	_, none := e.m.Update(keyMsg("3"))
	if none != nil || !strings.Contains(e.m.notice, "Still reading") || !strings.Contains(e.m.notice, "nothing was pressed") {
		t.Errorf("digit behind A: command %v, notice %q", none != nil, e.m.notice)
	}
	if strings.Contains(e.m.notice, "came too close") {
		t.Errorf("the key gate spoke for a key no question is open for: %q", e.m.notice)
	}
	feed(e.m, cmd)
	if got := e.sent(t); len(got) != 0 {
		t.Errorf("typed %q for a digit pressed before the options were seen", got)
	}
	if !e.m.agents.AnswerModeOn() {
		t.Errorf("the choices did not open after the read; notice %q", e.m.notice)
	}
}

func TestAAndADigitInOneReadAreNeitherTakenAsTheAnswer(t *testing.T) {
	e := unreadInboxRow(t)
	e.m.letterHold = true
	_, tick := e.m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("A3")})
	feed(e.m, tick)
	if got := e.sent(t); len(got) != 0 {
		t.Errorf("a burst A3 typed %q before the options were seen", got)
	}
	if !strings.Contains(e.m.notice, "nothing was pressed") {
		t.Errorf("the digit of the burst was not said to be unpressed: %q", e.m.notice)
	}
}

func TestAnAnswerWaitEndsOnEveryKeyButAItsDigitsAndEsc(t *testing.T) {
	for _, k := range []string{"j", "k", "tab", "d", "w", "b", "u", "P", "m", "R", "s", "<", ">", ",", "home", "enter", "z", "r", "x", ":", "/"} {
		e, cmd := waitOnAnUnreadRow(t)
		e.m.Update(keyMsg(k))
		if e.m.agents.AnswerWaiting() {
			t.Errorf("%s did not end the wait", k)
		}
		feed(e.m, cmd)
		if e.m.agents.AnswerModeOn() && !e.m.agents.AnswerWaiting() && k != "r" {
			t.Errorf("%s: the choices opened when the read landed", k)
		}
	}
	for _, k := range []string{"A", "1", "3"} {
		e, _ := waitOnAnUnreadRow(t)
		e.m.Update(keyMsg(k))
		if !e.m.agents.AnswerWaiting() {
			t.Errorf("%s ended the wait", k)
		}
	}
	e, _ := waitOnAnUnreadRow(t)
	e.m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if e.m.agents.AnswerWaiting() {
		t.Error("Esc did not end the wait")
	}
}

func TestAMoveAndBackBeforeTheReadLandsOpensNothing(t *testing.T) {
	e, cmd := waitOnAnUnreadRow(t)
	e.m.Update(keyMsg("j"))
	e.m.Update(keyMsg("k"))
	landsWithoutChoices(t, e, cmd, "j then k")
}

func TestTabIntoTheInboxBeforeTheReadLandsOpensNothing(t *testing.T) {
	e, cmd := waitOnAnUnreadRow(t)
	e.key("tab")
	if !e.m.inbox.Open {
		t.Fatal("Tab did not open the inbox")
	}
	landsWithoutChoices(t, e, cmd, "Tab")
}

func TestDBeforeTheReadLandsOpensNothing(t *testing.T) {
	e, cmd := waitOnAnUnreadRow(t)
	e.m.Update(keyMsg("d"))
	landsWithoutChoices(t, e, cmd, "d")
}

func TestTheColonLineBeforeTheReadLandsOpensNothing(t *testing.T) {
	e, cmd := waitOnAnUnreadRow(t)
	e.m.Update(keyMsg(":"))
	if !e.m.line.open() {
		t.Fatal(": did not open the line")
	}
	if e.m.agents.AnswerWaiting() {
		t.Error("the wait is still on")
	}
	feed(e.m, cmd)
	if e.m.agents.AnswerModeOn() {
		t.Errorf("the choices opened under the : line (notice %q)", e.m.notice)
	}
}

func TestAModalThatOpensByItselfStopsTheWaitWhenTheReadLands(t *testing.T) {
	e, cmd := waitOnAnUnreadRow(t)
	e.m.openSwitcher()
	feed(e.m, cmd)
	if e.m.agents.AnswerModeOn() || e.m.agents.AnswerWaiting() {
		t.Errorf("mode %v, waiting %v", e.m.agents.AnswerModeOn(), e.m.agents.AnswerWaiting())
	}
	if !strings.Contains(e.m.notice, "Stopped waiting") {
		t.Errorf("notice %q", e.m.notice)
	}
}

func TestASecondAThroughTheAppStartsNoSecondRead(t *testing.T) {
	e, cmd := waitOnAnUnreadRow(t)
	_, again := e.m.Update(keyMsg("A"))
	if again != nil || !strings.HasPrefix(e.m.notice, "Still reading ") {
		t.Errorf("second A: command %v, notice %q", again != nil, e.m.notice)
	}
	feed(e.m, cmd)
	if !e.m.agents.AnswerModeOn() {
		t.Errorf("the choices did not open; notice %q", e.m.notice)
	}
}

func TestEscThroughTheAppCancelsTheWait(t *testing.T) {
	e, cmd := waitOnAnUnreadRow(t)
	e.m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	landsWithoutChoices(t, e, cmd, "Esc")
}

func TestEveryKeyRouteIsSeenByTheWait(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fs := token.NewFileSet()
	callers := map[string][]string{}
	var updateKeyBody *ast.BlockStmt
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		af, err := parser.ParseFile(fs, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range af.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok || fd.Body == nil {
				continue
			}
			if fd.Name.Name == "updateKey" {
				updateKeyBody = fd.Body
			}
			ast.Inspect(fd, func(x ast.Node) bool {
				if c, ok := x.(*ast.CallExpr); ok {
					if sel, ok := c.Fun.(*ast.SelectorExpr); ok {
						callers[sel.Sel.Name] = append(callers[sel.Sel.Name], fd.Name.Name)
					}
				}
				return true
			})
		}
	}
	only := func(callee string, allowed ...string) {
		for _, from := range callers[callee] {
			if !slices.Contains(allowed, from) {
				t.Errorf("%s calls %s: a key route that skips updateKey, where the wait for A's screen ends; send keys through updateKey, or teach this test why %s is safe", from, callee, from)
			}
		}
	}
	only("updateKeyOnce", "updateKey", "updateBurst")
	only("updateBurst", "updateKey")
	only("updateKey", "Update", "updateAll", "burstGroupTakes", "lineHeldFlush", "burstFlush")
	only("updateMsg", "Update", "updateAll", "updateKeyOnce", "replyWaitAfter")
	if updateKeyBody == nil || len(updateKeyBody.List) == 0 {
		t.Fatal("updateKey not found")
	}
	first, ok := updateKeyBody.List[0].(*ast.IfStmt)
	if !ok || !strings.Contains(exprString(first.Cond), "AnswerWaiting") {
		t.Error("updateKey no longer ends A's wait before it does anything else")
	}
	if len(updateKeyBody.List) < 3 {
		t.Fatal("updateKey is too short")
	}
	if call, ok := updateKeyBody.List[1].(*ast.ExprStmt); !ok || !strings.Contains(exprString(call.X), "endAnswerModeIfMoved") {
		t.Error("updateKey no longer closes the choices of a moved highlight right after the wait's cancel")
	}
	if held, ok := updateKeyBody.List[2].(*ast.IfStmt); !ok || !strings.Contains(exprString(held.Cond), "answerCloseHolds") {
		t.Error("updateKey no longer holds back an answer key right behind that close")
	}
	only("endAnswerModeIfMoved", "updateKey", "updateAll")
}

func exprString(e ast.Expr) string {
	var b strings.Builder
	ast.Inspect(e, func(x ast.Node) bool {
		switch x := x.(type) {
		case *ast.Ident:
			b.WriteString(x.Name + " ")
		}
		return true
	})
	return b.String()
}

func (e *previewEnv) twoAskOneBusy(t *testing.T, busy string) {
	t.Helper()
	one := interactive("i0000001", "x", e.a.Path, 500, "working", "busy")
	two := interactive("i0000002", "y", e.a.Path, 700, "blocked", "waiting")
	two.Waiting = "permission prompt"
	if busy == "none" {
		two = interactive("i0000002", "y", e.a.Path, 700, "working", "busy")
	}
	if busy == "two" {
		one, two = interactive("i0000001", "x", e.a.Path, 500, "blocked", "waiting"), interactive("i0000002", "y", e.a.Path, 700, "working", "busy")
		one.Waiting = "permission prompt"
	}
	e.listing(one, two, interactive("i0000003", "plain-terminal", e.a.Path, 900, "working", "busy"))
	e.pollAndSettle(t)
}

func TestAPollMovingTheInboxHighlightDuringTheWaitOpensNothing(t *testing.T) {
	e := unreadInboxRow(t)
	_, cmd := e.m.Update(keyMsg("A"))
	if cmd == nil || !e.m.agents.AnswerWaiting() {
		t.Fatalf("A did not start a wait; notice %q", e.m.notice)
	}
	e.twoAskOneBusy(t, "one")
	it, _ := e.m.inbox.Selected(e.m.inboxItems())
	if it.Title == "arbor-live-one" {
		t.Fatalf("the poll left the highlight on %q", it.Title)
	}
	feed(e.m, cmd)
	if e.m.agents.AnswerModeOn() {
		t.Errorf("the choices opened for another agent than the highlighted %q: %q", it.Title, e.m.notice)
	}
	if !strings.Contains(e.m.notice, "Stopped waiting") {
		t.Errorf("notice %q", e.m.notice)
	}
	e.m.View()
	e.key("1")
	if got := e.sent(t); len(got) != 0 {
		t.Errorf("a digit typed %q", got)
	}
}

func TestAPollReplacingTheListRowDuringTheWaitOpensNothing(t *testing.T) {
	e, cmd := waitOnAnUnreadRow(t)
	e.listing(
		interactive("i0000002", "y", e.a.Path, 700, "working", "busy"),
		interactive("i0000003", "plain-terminal", e.a.Path, 900, "working", "busy"),
	)
	e.pollAndSettle(t)
	feed(e.m, cmd)
	if e.m.agents.AnswerModeOn() || e.m.agents.AnswerWaiting() {
		t.Errorf("mode %v, waiting %v, notice %q", e.m.agents.AnswerModeOn(), e.m.agents.AnswerWaiting(), e.m.notice)
	}
	e.m.View()
	e.key("1")
	if got := e.sent(t); len(got) != 0 {
		t.Errorf("a digit typed %q", got)
	}
}

func TestEveryWaitThatEndsSaysTrulyWhy(t *testing.T) {
	cases := []struct {
		name  string
		setup func(t *testing.T) (*previewEnv, tea.Cmd)
		move  func(t *testing.T, e *previewEnv)
		want  string
	}{
		{"the inbox highlight moved", func(t *testing.T) (*previewEnv, tea.Cmd) {
			e := unreadInboxRow(t)
			_, cmd := e.m.Update(keyMsg("A"))
			return e, cmd
		}, func(t *testing.T, e *previewEnv) { e.twoAskOneBusy(t, "one") }, "the highlighted agent in the inbox changed"},
		{"the list cursor moved", waitOnAnUnreadRow, func(t *testing.T, e *previewEnv) {
			here, _ := e.m.agents.CursorRow()
			for _, r := range e.m.agents.InboxRows() {
				if r.TmuxName != "" && r.Key != here.Key {
					e.m.agents.PointAgentsAt(r.Key)
					return
				}
			}
			t.Fatal("no other row")
		}, "the cursor moved to another agent"},
		{"something opened over it", waitOnAnUnreadRow, func(t *testing.T, e *previewEnv) { e.m.openSwitcher() }, "something opened over it"},
		{"the view changed", waitOnAnUnreadRow, func(t *testing.T, e *previewEnv) { goView(e.m, common.ViewSettings) }, "the view changed"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e, cmd := c.setup(t)
			c.move(t, e)
			feed(e.m, cmd)
			if e.m.agents.AnswerWaiting() || e.m.agents.AnswerModeOn() {
				t.Fatalf("waiting %v, mode %v", e.m.agents.AnswerWaiting(), e.m.agents.AnswerModeOn())
			}
			if !strings.HasPrefix(e.m.notice, "Stopped waiting for ") || !strings.Contains(e.m.notice, c.want) {
				t.Errorf("notice %q does not say %q", e.m.notice, c.want)
			}
		})
	}
}

func TestAPollMovingTheInboxHighlightClosesTheOpenChoices(t *testing.T) {
	e := unreadInboxRow(t)
	e.key("A")
	if !e.m.agents.AnswerModeOn() {
		t.Fatalf("choices not open: %q", e.m.notice)
	}
	e.twoAskOneBusy(t, "one")
	it, _ := e.m.inbox.Selected(e.m.inboxItems())
	if it.Title == "arbor-live-one" {
		t.Fatalf("the poll left the highlight on %q", it.Title)
	}
	if e.m.agents.AnswerModeOn() || !strings.Contains(e.m.notice, "highlight moved") {
		t.Errorf("mode %v, notice %q", e.m.agents.AnswerModeOn(), e.m.notice)
	}
	e.m.View()
	settledScreen(e.m)
	e.key("1")
	if got := e.sent(t); len(got) != 0 {
		t.Errorf("a digit typed %q", got)
	}
}

func TestADigitInTheBatchOfTheMoveAnswersNothing(t *testing.T) {
	e := unreadInboxRow(t)
	e.key("A")
	if !e.m.agents.AnswerModeOn() {
		t.Fatalf("choices not open: %q", e.m.notice)
	}
	one := interactive("i0000001", "x", e.a.Path, 500, "working", "busy")
	two := interactive("i0000002", "y", e.a.Path, 700, "blocked", "waiting")
	two.Waiting = "permission prompt"
	e.listing(one, two, interactive("i0000003", "plain-terminal", e.a.Path, 900, "working", "busy"))
	for _, msg := range messages(e.poll(t)) {
		e.m.agents.Update(msg)
	}
	e.m.View()
	settledScreen(e.m)
	e.key("1")
	if got := e.sent(t); len(got) != 0 {
		t.Errorf("a digit typed %q", got)
	}
	if e.m.agents.AnswerModeOn() {
		t.Error("the choices are still open")
	}
}

func TestADigitRightAfterTheChoicesClosedByAMoveIsNotAViewKey(t *testing.T) {
	e := unreadInboxRow(t)
	e.key("A")
	e.twoAskOneBusy(t, "one")
	view := e.m.view
	e.key("2")
	if e.m.view != view || e.m.agents.AnswerModeOn() {
		t.Errorf("view %v -> %v, mode %v", view, e.m.view, e.m.agents.AnswerModeOn())
	}
}

func TestTheListCursorMovedUnderOpenChoicesStaysSafeEvenWithoutTheCloseCheck(t *testing.T) {
	e := newInboxPreviewEnv(t, treePermScreen)
	e.pick(t, "arbor-live-one")
	e.key("A")
	if !e.m.agents.AnswerModeOn() {
		t.Fatalf("choices not open: %q", e.m.notice)
	}
	here, _ := e.m.agents.CursorRow()
	for _, r := range e.m.agents.InboxRows() {
		if r.TmuxName != "" && r.Key != here.Key {
			e.m.agents.PointAgentsAt(r.Key)
			break
		}
	}
	e.m.View()
	settledScreen(e.m)
	e.key("1")
	if got := e.sent(t); len(got) != 0 {
		t.Errorf("a digit typed %q", got)
	}
}

func TestAKeyMuchLaterThanTheCloseDoesItsNormalJob(t *testing.T) {
	e := unreadInboxRow(t)
	now := time.Unix(1_700_000_000, 0)
	e.m.one.now = func() time.Time { return now }
	e.key("A")
	e.twoAskOneBusy(t, "one")
	e.m.View()
	_, _ = e.m.Update(keyMsg("2"))
	if e.m.notice != oneHoldNotice {
		t.Fatalf("a digit right behind the close: notice %q", e.m.notice)
	}
	now = now.Add(time.Second)
	e.m.notice = ""
	e.m.Update(keyMsg("2"))
	if e.m.notice == oneHoldNotice {
		t.Errorf("a digit a second after the close was still held back")
	}
}

func TestYNAndEnterRightBehindACloseOntoARequestDoNothing(t *testing.T) {
	for _, k := range []string{"y", "n", "enter"} {
		e := unreadInboxRow(t)
		e.writeRole(t, "literature.md", litRole)
		if err := e.m.ws.SetProjectLead(e.a.ID, "boss"); err != nil {
			t.Fatal(err)
		}
		now := time.Unix(1_700_000_000, 0)
		e.m.one.now = func() time.Time { return now }
		e.key("A")
		if !e.m.agents.AnswerModeOn() {
			t.Fatalf("choices not open: %q", e.m.notice)
		}
		r, err := e.m.ws.AskSpecialist(workspace.SpecialistAsk{ProjectID: e.a.ID, Lead: "boss", Craft: "Literature", Name: "lit", Why: "we need the related work"}, now)
		if err != nil {
			t.Fatal(err)
		}
		refreshRequests(e.m)
		e.twoAskOneBusy(t, "none")
		it, _ := e.m.inbox.Selected(e.m.inboxItems())
		if it.Kind != inboxview.KindRequest || it.RequestID != r.ID {
			t.Fatalf("%s: the highlight is on %+v", k, it)
		}
		e.m.letterHold = true
		before := len(e.tmuxCallsNamed(t, "new-session"))
		e.key(k)
		if e.m.notice != oneHoldNotice {
			t.Errorf("%s right behind the close: notice %q", k, e.m.notice)
		}
		if got := len(e.tmuxCallsNamed(t, "new-session")); got != before {
			t.Errorf("%s started something: %d new sessions", k, got-before)
		}
	}
}

func TestADigitRightAfterTheChoicesAFreshReadOpenedAnswersThem(t *testing.T) {
	e, cmd := waitOnAnUnreadRow(t)
	now := time.Now().Add(2 * time.Second)
	e.m.one.now = func() time.Time { return now }
	e.m.letterHold = true
	feed(e.m, cmd)
	if !e.m.agents.AnswerModeOn() {
		t.Fatalf("the choices did not open: %q", e.m.notice)
	}
	e.m.View()
	e.key("1")
	got := e.sent(t)
	if len(got) != 1 || !strings.HasSuffix(got[0], "-t %400 -l -- 1") {
		t.Errorf("a digit right behind the choices A asked for typed %q (notice %q)", got, e.m.notice)
	}
}

func TestADigitBeforeTheChoicesAreDrawnIsStillRefused(t *testing.T) {
	e, cmd := waitOnAnUnreadRow(t)
	now := time.Now().Add(2 * time.Second)
	e.m.one.now = func() time.Time { return now }
	e.m.letterHold = true
	feed(e.m, cmd)
	e.key("1")
	if got := e.sent(t); len(got) != 0 {
		t.Errorf("a digit typed %q before the choices were drawn", got)
	}
}

func TestADigitTypedDuringTheWaitKeepsTheHoldAfterTheChoicesOpen(t *testing.T) {
	e, cmd := waitOnAnUnreadRow(t)
	now := time.Now().Add(2 * time.Second)
	e.m.one.now = func() time.Time { return now }
	e.m.letterHold = true
	e.m.Update(keyMsg("1"))
	feed(e.m, cmd)
	if !e.m.agents.AnswerModeOn() {
		t.Fatalf("the choices did not open: %q", e.m.notice)
	}
	e.m.View()
	e.key("1")
	if got := e.sent(t); len(got) != 0 {
		t.Errorf("a digit typed %q right behind choices that came up after another key", got)
	}
}

func TestADigitAtTheInstantOfTheAIsNotAnAnswer(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	e, cmd := waitOnAnUnreadRowAt(t, func() time.Time { return now })
	e.m.letterHold = true
	feed(e.m, cmd)
	if !e.m.agents.AnswerModeOn() {
		t.Fatalf("the choices did not open: %q", e.m.notice)
	}
	e.m.View()
	e.key("1")
	if got := e.sent(t); len(got) != 0 {
		t.Errorf("a digit at the very instant of the A typed %q (notice %q)", got, e.m.notice)
	}
}

func TestAPastedA1IsNotAnAnswer(t *testing.T) {
	e := newInboxPreviewEnv(t, treePermScreen)
	e.pick(t, "arbor-live-one")
	e.m.letterHold = true
	_, cmd := e.m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("A1"), Paste: true})
	feed(e.m, cmd)
	e.m.View()
	if got := e.sent(t); len(got) != 0 || e.m.agents.AnswerModeOn() {
		t.Errorf("a pasted A1 typed %q, mode %v", got, e.m.agents.AnswerModeOn())
	}
}

func TestADigitTheCloseHoldRefusedDuringTheWaitStillCounts(t *testing.T) {
	e, cmd := waitOnAnUnreadRowAt(t, nil)
	now := time.Now().Add(2 * time.Second)
	e.m.one.now = func() time.Time { return now }
	e.m.letterHold = true
	e.m.gate.closed = true
	e.m.Update(keyMsg("1"))
	if e.m.notice != oneHoldNotice {
		t.Fatalf("the digit was not refused by the close hold: %q", e.m.notice)
	}
	e.m.gate.closed = false
	feed(e.m, cmd)
	if !e.m.agents.AnswerModeOn() {
		t.Fatalf("the choices did not open: %q", e.m.notice)
	}
	e.m.View()
	now = now.Add(100 * time.Millisecond)
	e.key("1")
	if got := e.sent(t); len(got) != 0 {
		t.Errorf("a digit typed %q after a refused digit during the wait", got)
	}
}

func TestADigitFortyMillisecondsAfterARefusedDigitIsRefusedToo(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	e, cmd := waitOnAnUnreadRowAt(t, func() time.Time { return now })
	e.m.letterHold = true
	feed(e.m, cmd)
	e.m.View()
	e.key("1")
	if len(e.sent(t)) != 0 {
		t.Fatal("the first digit, right behind the draw, was not refused")
	}
	now = now.Add(40 * time.Millisecond)
	e.key("1")
	if got := e.sent(t); len(got) != 0 {
		t.Errorf("a second digit typed %q after a refused one", got)
	}
}

func TestADigitFortyMillisecondsAfterARefusedPasteIsRefused(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	e, cmd := waitOnAnUnreadRowAt(t, func() time.Time { return now })
	e.m.letterHold = true
	now = now.Add(time.Second)
	feed(e.m, cmd)
	e.m.View()
	e.m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("x"), Paste: true})
	now = now.Add(40 * time.Millisecond)
	e.key("1")
	if got := e.sent(t); len(got) != 0 {
		t.Errorf("a digit typed %q after a refused paste", got)
	}
}
