package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/gitwork"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/settingsview"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// The panel of the one screen (onescreen_panel.go). These tests run the real
// happy paths of r, u, P, w, b, B, D and A on the one screen and check the
// words the panel draws, and that a confirming key does nothing until its panel
// has been drawn. e.key presses a key and delivers what it starts but does not
// draw; e.m.View() is the draw.

// oneOnAt turns the one screen on at a size.
func oneOnAt(m *Model, w, h int) {
	autoClock(m)
	m.Update(tea.WindowSizeMsg{Width: w, Height: h})
}

// screenOf is what the screen says now (a draw).
func screenOf(m *Model) string { return ansi.Strip(m.View()) }

// pasteScreens makes the reads of the agent's pane (%400) from now on show
// its empty input box, the one before a reply's paste, and then after, the
// box with the pasted text: a reply refuses a box that already holds text.
func (e *previewEnv) pasteScreens(t *testing.T, after string) {
	t.Helper()
	dir := t.TempDir()
	empty := "\n────────────────────────────────\n❯ \n────────────────────────────────\n  ? for shortcuts\n"
	for name, text := range map[string]string{"_400.1": empty, "_400.2": after} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("FAKE_TMUX_CAPDIR", dir)
}

// A reply box nobody can see accepts nothing; once drawn it takes the text and
// Enter sends it into the agent.
func TestOneScreenReplyBoxIsDrawnAndNeverTakesTextUnseen(t *testing.T) {
	e := newPreviewEnv(t)
	e.answerable(t)
	e.setScreen(treeIdleScreen)
	oneOnAt(e.m, 100, 30)
	e.pick(t, "arbor-live-one")
	e.key("r")
	if !e.m.agents.ReplyOpen() {
		t.Fatalf("the reply box did not open; notice %q", e.m.notice)
	}
	for _, ch := range "zz9" { // typed before any draw: none of it may reach the box
		e.key(string(ch))
	}
	e.key("enter")
	if got := strings.Join(e.sent(t), "\n"); got != "" {
		t.Fatalf("Enter sent something into the agent before the box was drawn:\n%s", got)
	}
	if strings.Contains(strings.Join(e.m.agents.ReplyLines(), "\n"), "zz9") {
		t.Error("text reached the box before it was drawn")
	}
	if s := screenOf(e.m); !strings.Contains(s, "Reply to arbor-live-one (Enter sends") {
		t.Fatalf("the box is not drawn:\n%s", s)
	}
	for _, ch := range "zz9" {
		e.key(string(ch))
	}
	if s := screenOf(e.m); !strings.Contains(s, "zz9") {
		t.Errorf("the typed text is not drawn:\n%s", s)
	}
	e.pasteScreens(t, "\n────────────────────────────────\n❯ zz9\n────────────────────────────────\n  ? for shortcuts\n")
	e.key("enter")
	if got := strings.Join(e.sent(t), "\n"); !strings.Contains(got, " -- zz9") {
		t.Errorf("a drawn box did not send:\n%s", got)
	}
	e.m.View()
	if e.m.onePanelKind() != panelNone {
		t.Error("the panel stayed open after the reply was sent")
	}
}

// A numbered prompt (A) is drawn with its options, and its digit is dropped
// until that is drawn.
func TestOneScreenAnswerOptionsAreDrawnBeforeADigitAnswers(t *testing.T) {
	e := newPreviewEnv(t)
	e.answerable(t)
	e.setScreen(treePermScreen)
	oneOnAt(e.m, 100, 30)
	e.pick(t, "arbor-live-one")
	e.m.View()
	e.key("A")
	if !e.m.agents.AnswerModeOn() {
		t.Fatalf("A did not start answer mode; notice %q", e.m.notice)
	}
	e.key("3") // not drawn yet: it must not answer
	if got := e.sent(t); len(got) != 0 {
		t.Fatalf("a digit answered before the options were drawn: %q", got)
	}
	e.key("A")
	if s := screenOf(e.m); !strings.Contains(s, "Do you want to proceed?") || !strings.Contains(s, "Press a number to answer") {
		t.Fatalf("the options are not drawn:\n%s", s)
	}
	e.key("3")
	if got := e.sent(t); len(got) != 1 || !strings.HasSuffix(got[0], "-t %400 -l -- 3") {
		t.Errorf("typed %q, want option 3", got)
	}
}

// D draws the diff in the panel; with the agent shown beside Arbor the panel
// takes Arbor's whole pane (the list is hidden), Arbor widens its tmux pane for
// it and gives the width back when the diff closes.
func TestOneScreenDiffPanelTakesTheWholePaneWidensAndRestores(t *testing.T) {
	e := newDiffEnv(t)
	oneOnAt(e.m, 100, 30)
	shown := &fakeShown{origins: map[string]string{"%400": "arbor-live-one"}}
	e.m.agents.UseLiveSidebar(shown)
	e.pick(t, "arbor-live-one")
	if s := screenOf(e.m); !strings.Contains(s, "needs you") && !strings.Contains(s, "arbor-live-one") {
		t.Fatalf("no list before the diff:\n%s", s)
	}
	e.key("D")
	s := screenOf(e.m)
	for _, want := range []string{"fork point", "tracked.txt", "+TWO changed", "diff"} {
		if !strings.Contains(s, want) {
			t.Errorf("the diff panel lacks %q:\n%s", want, s)
		}
	}
	if strings.Contains(s, "welcome") || strings.Contains(s, "other ·") || strings.Contains(s, "arbor · ") {
		t.Errorf("the list is still drawn behind the panel:\n%s", s)
	}
	if shown.widens != 1 || !shown.wide {
		t.Errorf("Arbor's pane was widened %d times (wide %v), want once", shown.widens, shown.wide)
	}
	e.key("esc")
	if s := screenOf(e.m); strings.Contains(s, "+TWO changed") || !strings.Contains(s, "arbor · ") {
		t.Errorf("Esc did not close the diff panel and bring the list back:\n%s", s)
	}
	if shown.restores != 1 || shown.wide {
		t.Errorf("Arbor's pane was restored %d times (wide %v), want once", shown.restores, shown.wide)
	}
	if !shown.isShown() {
		t.Error("closing the panel put the agent back")
	}
}

func (f *fakeShown) isShown() bool { return f.origins != nil }

// With nothing shown the panel takes the welcome's place and nothing is widened.
func TestOneScreenPanelTakesTheWelcomesPlaceWhenNothingIsShown(t *testing.T) {
	e := newDiffEnv(t)
	oneOnAt(e.m, 140, 30)
	shown := &fakeShown{}
	e.m.agents.UseLiveSidebar(shown)
	e.pick(t, "arbor-live-one")
	if s := screenOf(e.m); !strings.Contains(s, "Nothing open yet.") {
		t.Fatalf("no welcome before the diff:\n%s", s)
	}
	e.key("D")
	s := screenOf(e.m)
	if strings.Contains(s, "Nothing open yet.") || !strings.Contains(s, "+TWO changed") || !strings.Contains(s, "arbor-live-one") {
		t.Errorf("the diff should replace the welcome and leave the list:\n%s", s)
	}
	if shown.widens != 0 {
		t.Errorf("widened with nothing shown")
	}
}

// foldScene is a parent and a child agent branch, each with a real git
// worktree under Arbor's home, listed by the fake claude with a session id and
// folder, on the one screen with the cursor on the child.
type foldScene struct {
	*deskEnv
	parent, child *tree.Node
	cwt           string
}

func newFoldScene(t *testing.T, merged, withSession, tmux bool) *foldScene {
	t.Helper()
	e := newDeskEnv(t)
	repo := e.a.Path
	if err := os.RemoveAll(filepath.Join(repo, ".git")); err != nil {
		t.Fatal(err)
	}
	diffGit(t, repo, "init", "-q", "-b", "main")
	diffGit(t, repo, "config", "user.name", "T")
	diffGit(t, repo, "config", "user.email", "t@example.com")
	putFile(t, filepath.Join(repo, "a.txt"), "one\n")
	diffGit(t, repo, "add", "-A")
	diffGit(t, repo, "commit", "-q", "-m", "init")
	g, err := gitwork.New(e.ws.Home())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	pwt, pbr, err := g.CreateWorktree(ctx, repo, e.a.ID, "parent", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	fork := diffGit(t, pwt, "rev-parse", "HEAD")
	cwt, cbr, err := g.CreateWorktree(ctx, repo, e.a.ID, "child", fork)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{pwt, cwt} {
		diffGit(t, d, "config", "user.name", "T")
		diffGit(t, d, "config", "user.email", "t@example.com")
	}
	ps, cs := finished("pppp1111", "parent", pwt), finished("cccc2222", "child", cwt)
	if withSession { // b needs the conversation id to fork; P, w and u must not start a summary
		ps.SessionID, cs.SessionID = "sess-parent", "sess-child"
	}
	if tmux { // the child lives in a tmux session Arbor started (w pauses only those)
		e.hostInTmux("child-tmux", 400, 500)
		cs = interactive("cccc2222", "child-tmux", cwt, 500, "idle", "idle")
		cs.SessionID = "sess-child" // a pause records it to resume the same session later
	}
	e.listing(ps, cs)
	parent := addClaudeNode(t, e.m, "pppp1111", "parent", "idle")
	child := addClaudeNode(t, e.m, "cccc2222", "child", "idle")
	parent.WorktreePath, parent.WorktreeBranch, parent.BaseBranch, parent.ForkPoint = pwt, pbr, "main", fork
	child.WorktreePath, child.WorktreeBranch, child.BaseBranch, child.ForkPoint = cwt, cbr, "main", fork
	child.BranchKind, child.ParentAgentID, child.Kept = tree.BranchAgent, parent.ID, true
	if tmux { // Arbor started it in tmux: the node remembers the session, pane and process
		child.Process.TmuxSession, child.Process.TmuxPane, child.Process.TmuxPID = "child-tmux", "%400", 500
	}
	putFile(t, filepath.Join(cwt, "b.txt"), "hello\n")
	diffGit(t, cwt, "add", "-A")
	diffGit(t, cwt, "commit", "-q", "-m", "child work")
	if merged {
		child.MergeAsked = "asked"
		pollAndLook(t, e.claudeEnv)
		diffGit(t, pwt, "merge", "-q", "--no-ff", "-m", "merge child", cbr)
	}
	pollAndLook(t, e.claudeEnv)
	// the model settings (no summary provider runs here: the ship message falls back to a plain one)
	e.m.keys = newKeySetup(&settingsview.State{Settings: keys.DefaultSettings()})
	oneOnAt(e.m, 100, 40)
	e.m.showViewRaw(common.ViewAgents)
	e.m.agents.SetCursorKey("claude:cccc2222")
	if row, ok := e.m.agents.CursorRow(); !ok || !strings.HasPrefix(row.Name, "child") {
		t.Fatalf("the cursor is not on the child: %v", rowNames(e.m))
	}
	return &foldScene{deskEnv: e, parent: parent, child: child, cwt: cwt}
}

func (s *foldScene) key(k string) {
	_, cmd := s.m.Update(keyMsg(k))
	feed(s.m, cmd)
}

// u opens the finish pane, y before it is drawn does nothing, and after the
// draw the pane (with what y will do) is on screen.
func TestOneScreenUDrawsTheFoldPaneAndYWaitsForTheDraw(t *testing.T) {
	s := newFoldScene(t, true, false, false)
	s.m.View()
	s.key("u")
	if !s.m.tv.AgentFoldOpen() {
		t.Fatalf("u did not open the finish pane; notice %q", s.m.notice)
	}
	s.key("y") // the pane has not been drawn: this y agrees to nothing
	if !s.m.tv.AgentFoldOpen() {
		t.Fatal("an undrawn y answered the fold pane")
	}
	if _, err := os.Stat(s.cwt); err != nil {
		t.Fatal("the child's folder changed before the pane was drawn")
	}
	screen := screenOf(s.m)
	for _, want := range []string{"Finish the fold of", "confirm"} {
		if !strings.Contains(screen, want) {
			t.Errorf("the fold panel lacks %q:\n%s", want, screen)
		}
	}
	if s.m.oneShowing() != true || s.m.view != common.ViewAgents {
		t.Errorf("u left the one screen: view %v", s.m.view)
	}
	s.key("esc")
	if s.m.tv.AgentFoldOpen() {
		t.Error("Esc did not close the pane")
	}
	if _, err := os.Stat(s.cwt); err != nil {
		t.Error("Esc removed the child's folder")
	}
}

// P draws the ship pane (branch, message, stat) and n on it, undrawn, does nothing.
func TestOneScreenPDrawsTheShipPane(t *testing.T) {
	s := newFoldScene(t, false, false, false)
	s.m.View()
	s.key("P")
	if !s.m.tv.AgentFoldOpen() {
		t.Fatalf("P did not open the ship pane; notice %q", s.m.notice)
	}
	s.key("n") // undrawn: must not cancel or anything else
	if !s.m.tv.AgentFoldOpen() {
		t.Fatal("an undrawn n answered the ship pane")
	}
	screen := screenOf(s.m)
	for _, want := range []string{"pull request against main", "n cancels"} {
		if !strings.Contains(screen, want) {
			t.Errorf("the ship panel lacks %q:\n%s", want, screen)
		}
	}
	s.key("n")
	if s.m.tv.AgentFoldOpen() {
		t.Error("a drawn n did not cancel")
	}
}

// w draws the pause pane.
func TestOneScreenWDrawsThePausePane(t *testing.T) {
	s := newFoldScene(t, false, false, true)
	s.m.View()
	s.key("w")
	if !s.m.tv.AgentFoldOpen() {
		t.Fatalf("w did not open the pause pane; notice %q", s.m.notice)
	}
	s.key("y") // undrawn
	if !s.m.tv.AgentFoldOpen() {
		t.Fatal("an undrawn y answered the pause pane")
	}
	screen := screenOf(s.m)
	if !strings.Contains(strings.ToLower(screen), "pause") {
		t.Errorf("the pause panel does not say what it does:\n%s", screen)
	}
	s.key("esc")
	if s.m.tv.AgentFoldOpen() {
		t.Error("Esc did not close the pause pane")
	}
}

// b draws the branch question's header (what Enter will do), and Enter before
// that is drawn does nothing.
func TestOneScreenBDrawsTheBranchHeaderAndEnterWaitsForIt(t *testing.T) {
	s := newFoldScene(t, false, true, false)
	s.m.View()
	s.key("b")
	if !s.m.agents.PromptOpen() {
		t.Fatalf("b did not open the branch question; notice %q", s.m.notice)
	}
	for _, ch := range "try it" { // typed before the header is drawn
		s.key(string(ch))
	}
	s.key("enter")
	if !s.m.agents.PromptOpen() {
		t.Fatal("an undrawn Enter confirmed the branch")
	}
	screen := screenOf(s.m)
	if !strings.Contains(screen, "Branch child into a new worktree") && !strings.Contains(screen, "into a new worktree") {
		t.Errorf("the branch header is not drawn:\n%s", screen)
	}
	s.key("esc")
	if s.m.agents.PromptOpen() {
		t.Error("Esc did not cancel the branch question")
	}
}

// Enter on a Recent record opens the record in a panel.
func TestOneScreenEnterOnARecentRecordShowsItInAPanel(t *testing.T) {
	sc := oneScene(t, 120, 30)
	m := sc.m
	m.agents.Inner().Folded = nil
	m.agents.PointAgentsAt("head:" + agentsview.RecentKey)
	if row, _ := m.agents.CursorRow(); !row.Head {
		t.Fatal("no Recent heading")
	}
	m.agents.Fold("o")
	var rec agentsview.Row
	for _, r := range m.agents.AgentRows() {
		if r.ProjectID == agentsview.RecentKey && !r.Head {
			rec = r
		}
	}
	if rec.Key == "" {
		t.Fatal("no record under Recent")
	}
	m.agents.SetCursorKey(rec.Key)
	press(m, "enter")
	s := screenOf(m)
	if !strings.Contains(s, "A finished agent.") || !strings.Contains(s, "old-one") {
		t.Errorf("the record is not drawn in a panel:\n%s", s)
	}
	press(m, "esc")
	if strings.Contains(screenOf(m), "A finished agent.") {
		t.Error("Esc did not close the record")
	}
}

// Two nodes with one agent key: the folded one is never used, and the choice is
// the same every time.
func TestOneNodeForSkipsFoldedAndKilledAndIsDeterministic(t *testing.T) {
	sc := oneScene(t, 120, 30)
	m := sc.m
	var live *tree.Node
	for _, n := range m.tree.State().Nodes {
		if n.Type == tree.NodeAgent && n.ClaudeName == "arbor-live-one" {
			live = n
		}
	}
	if live == nil {
		for _, n := range m.tree.State().Nodes {
			if n.Type == tree.NodeAgent && n.ClaudeName == "arbor-live-one" {
				live = n
			}
		}
	}
	if live == nil {
		t.Fatal("no node for the agent")
	}
	key := "claude:" + live.ClaudeID
	dup := addClaudeNode(t, m, live.ClaudeID, "dup", "idle")
	for _, status := range []tree.NodeStatus{tree.StatusFolded, tree.StatusKilled} {
		dup.Status = status
		for i := 0; i < 30; i++ {
			if got := m.oneNodeFor(key); got != live.ID {
				t.Fatalf("with a %s duplicate oneNodeFor = %q, want %q", status, got, live.ID)
			}
		}
	}
	// two live nodes: the first in the tree's order, always
	dup.Status = tree.StatusIdle
	first := m.oneNodeFor(key)
	for i := 0; i < 30; i++ {
		if m.oneNodeFor(key) != first {
			t.Fatal("oneNodeFor changed its mind between calls")
		}
	}
}

// A pinned needs-you row of another project advertises the same keys as one of
// the open project (b branch, u fold): they act in the agent's own project.
func TestOneScreenPinnedRowOfAnotherProjectAdvertisesTheSameKeys(t *testing.T) {
	sc := oneScene(t, 140, 30)
	m := sc.m
	sc.listing(
		working("ag000001", "bg-one", sc.a.Path),
		blocked("ag000009", "far-needy", sc.b.Path),
	)
	sc.poll(t)
	m.agents.PointAgentsAt("claude:ag000009")
	m.oneGo(oneLine{key: "claude:ag000009", pinned: true})
	line := bottomLine(m)
	if !strings.Contains(line, "b branch") || !strings.Contains(line, "u fold") { // they act in the agent's own project now
		t.Errorf("the bar hides keys that work on another project's agent: %q", line)
	}
	if !strings.Contains(line, "r reply") {
		t.Errorf("the bar lost r reply: %q", line)
	}
	m.agents.PointAgentsAt("claude:ag000001")
	if line := bottomLine(m); !strings.Contains(line, "b branch") {
		t.Errorf("an agent of this project lost b branch: %q", line)
	}
}
