package app

import (
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/settingsview"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func pollWindow(t *testing.T, m *Model) {
	t.Helper()
	cmd := m.agents.PollNow()
	if cmd == nil {
		t.Fatal("no poll started")
	}
	_, next := m.Update(runCmdBounded(cmd))
	for _, msg := range messages(next) {
		if _, tick := msg.(agentsview.ClaudeTickMsg); !tick {
			m.Update(msg)
		}
	}
}

func windowBeside(t *testing.T, s *foldScene) *Model {
	t.Helper()
	s.m.persist()
	a := openModel(t, s.ws, s.a, s.userHome)
	a.EnableClaude(s.client())
	a.agents.Inner().PollEvery = time.Millisecond
	a.EnableDesk(s.desk)
	a.keys = newKeySetup(&settingsview.State{Settings: keys.DefaultSettings()})
	oneOnAt(a, 100, 40)
	a.showViewRaw(common.ViewAgents)
	pollWindow(t, a)
	a.agents.SetCursorKey("claude:cccc2222")
	if row, ok := a.agents.CursorRow(); !ok || row.Key != "claude:cccc2222" {
		t.Fatalf("the other window does not list the child: %v", rowNames(a))
	}
	if n := a.oneNodeFor("claude:cccc2222"); n != s.child.ID {
		t.Fatalf("the other window's row of the child finds record %q, want %q", n, s.child.ID)
	}
	a.View()
	return a
}

func deleteChild(t *testing.T, s *foldScene) {
	t.Helper()
	s.m.View()
	s.key("d")
	s.m.View()
	s.key("y")
	for i := 0; i < 5 && !s.child.EndedByYou; i++ {
		s.m.View()
	}
	if !s.child.EndedByYou {
		t.Fatalf("the child was not deleted: %q", s.m.notice)
	}
}

func TestAKeyOnARowAnotherWindowDeletedSaysSoAndActsOnNothing(t *testing.T) {
	for _, k := range []string{"w", "d", "u", "P"} {
		t.Run(k, func(t *testing.T) {
			s := newFoldScene(t, false, true, true)
			a := windowBeside(t, s)
			deleteChild(t, s)
			calls := len(s.tmuxCalls(t))
			a.notice = ""
			press(a, k)
			want := " was deleted in another Arbor window, and this window's list has not caught up yet, so " + k + " did nothing"
			if !strings.Contains(a.notice, want) {
				t.Errorf("%s on the row of an agent the other window deleted: %q, want %q", k, a.notice, want)
			}
			if a.tv.StopPending() || a.tv.AgentFoldOpen() || a.agents.PromptOpen() || strings.Contains(a.notice, "?") {
				t.Errorf("%s on that row opened a question: %q", k, a.notice)
			}
			if got := len(s.tmuxCalls(t)); got != calls {
				t.Errorf("%s on that row asked tmux for something: %v", k, s.tmuxCalls(t)[calls:])
			}
			if n := a.tree.Get(s.child.ID); n == nil || !n.EndedByYou || n.Paused || n.Status != tree.StatusKilled {
				t.Errorf("%s changed the deleted record: %+v", k, n)
			}
		})
	}
}

func TestTheWordThatTheListHasNotCaughtUpEndsWithTheNextFullPoll(t *testing.T) {
	s := newFoldScene(t, false, true, true)
	a := windowBeside(t, s)
	before := time.Now()
	deleteChild(t, s)
	press(a, "w")
	if !strings.Contains(a.notice, "has not caught up yet") {
		t.Fatalf("w right after the other window's delete: %q", a.notice)
	}
	a.keptChanged(before)
	a.notice = ""
	press(a, "w")
	if !strings.Contains(a.notice, "has not caught up yet") {
		t.Errorf("a poll that began before the delete was read ended the word: %q", a.notice)
	}
	pollWindow(t, a)
	if row, ok := a.agents.CursorRow(); !ok || row.Key != "claude:cccc2222" {
		t.Fatalf("the deleted agent's conversation is no longer listed: %v", rowNames(a))
	}
	a.notice = ""
	press(a, "w")
	if _, noted := a.track.changed["cccc2222"]; noted || strings.Contains(a.notice, "caught up") {
		t.Errorf("w after a full poll that still lists the conversation: %q, want this window's own answer, not a word that its list has not caught up", a.notice)
	}
}

func TestAKeyOnARowWhoseRecordAnotherWindowTookOutOfTheFileSaysSo(t *testing.T) {
	s := newFoldScene(t, false, true, true)
	a := windowBeside(t, s)
	saved := onDisk(t, s.ws, s.a)
	st := saved.State()
	delete(st.Nodes, s.child.ID)
	for _, n := range st.Nodes {
		n.ChildrenIDs = slices.DeleteFunc(n.ChildrenIDs, func(id string) bool { return id == s.child.ID })
	}
	if err := tree.Save(s.m.savePath, st); err != nil {
		t.Fatal(err)
	}
	a.notice = ""
	press(a, "w")
	if !strings.Contains(a.notice, " was removed in another Arbor window, and this window's list has not caught up yet, so w did nothing") {
		t.Errorf("w on the row of a record another window took out of the file: %q", a.notice)
	}
}

func TestARowWithNoRecordThatNoWindowRemovedStillSaysNoRecord(t *testing.T) {
	s := newFoldScene(t, false, true, true)
	s.m.View()
	if err := s.m.tree.RemoveNode(s.child.ID); err != nil {
		t.Fatal(err)
	}
	s.m.notice = ""
	s.key("w")
	if strings.Contains(s.m.notice, "another Arbor window") || !strings.Contains(s.m.notice, "no record") {
		t.Errorf("w on a row whose record this window itself lost: %q, want no record", s.m.notice)
	}
}

func TestAPollThatNoLongerListsARemovedAgentForgetsItsRow(t *testing.T) {
	s := newFoldScene(t, false, true, true)
	a := windowBeside(t, s)
	deleteChild(t, s)
	press(a, "w")
	if _, noted := a.track.changed["cccc2222"]; !noted {
		t.Fatalf("the deleted child's listing was not noted: %q", a.notice)
	}
	s.listing(finished("pppp1111", "parent", s.parent.WorktreePath))
	pollWindow(t, a)
	if len(a.track.changed) != 0 {
		t.Errorf("a poll that no longer lists the deleted child kept its note: %v", a.track.changed)
	}
}

func pauseChild(t *testing.T, s *foldScene) {
	t.Helper()
	lines, err := os.ReadFile(s.panes)
	if err != nil {
		t.Fatal(err)
	}
	s.setPanes(strings.TrimSpace(string(lines)), "child-tmux\t%400\t500")
	s.m.View()
	s.key("w")
	s.m.View()
	s.key("y")
	for i := 0; i < 5 && !s.child.Paused; i++ {
		s.m.View()
	}
	if !s.child.Paused {
		t.Fatalf("the child was not paused: %q", s.m.notice)
	}
	delete(s.procs, 500)
	s.setPanes(strings.TrimSpace(string(lines)))
	s.listing(finished("pppp1111", "parent", s.parent.WorktreePath))
	pollAndLook(t, s.claudeEnv)
	pollAndLook(t, s.claudeEnv)
}

func TestAKeyOnARowAnotherWindowPausedSaysSoAndActsOnNothing(t *testing.T) {
	for _, k := range []string{"w", "d", "u", "P"} {
		t.Run(k, func(t *testing.T) {
			s := newFoldScene(t, false, true, true)
			a := windowBeside(t, s)
			pauseChild(t, s)
			calls := len(s.tmuxCalls(t))
			a.notice = ""
			press(a, k)
			a.View()
			want := " is not running the way this row shows it any more (another Arbor window saved that), and this window's list has not caught up yet, so " + k + " did nothing"
			if !strings.Contains(a.notice, want) {
				t.Errorf("%s on the row of an agent the other window paused: %q, want %q", k, a.notice, want)
			}
			if a.tv.StopPending() || a.tv.AgentFoldOpen() || a.agents.PromptOpen() || strings.Contains(a.notice, "?") {
				t.Errorf("%s on that row opened a question: %q", k, a.notice)
			}
			if got := len(s.tmuxCalls(t)); got != calls {
				t.Errorf("%s on that row asked tmux for something: %v", k, s.tmuxCalls(t)[calls:])
			}
			if n := a.tree.Get(s.child.ID); n == nil || !n.Paused {
				t.Errorf("%s changed the paused record: %+v", k, n)
			}
		})
	}
}

func TestAKeyOnARowAnotherWindowFoldedSaysSoAndActsOnNothing(t *testing.T) {
	s := newFoldScene(t, true, true, true)
	a := windowBeside(t, s)
	lines, err := os.ReadFile(s.panes)
	if err != nil {
		t.Fatal(err)
	}
	s.setPanes(strings.TrimSpace(string(lines)), "child-tmux\t%400\t500")
	s.m.View()
	s.key("u")
	s.m.View()
	s.key("y")
	for i := 0; i < 5 && s.child.Status != tree.StatusFolded; i++ {
		s.m.View()
	}
	if s.child.Status != tree.StatusFolded {
		t.Fatalf("the child was not folded: %q", s.m.notice)
	}
	a.notice = ""
	press(a, "w")
	want := " was folded in another Arbor window, and this window's list has not caught up yet, so w did nothing"
	if !strings.Contains(a.notice, want) {
		t.Errorf("w on the row of an agent the other window folded: %q, want %q", a.notice, want)
	}
	if a.tv.StopPending() || a.tv.AgentFoldOpen() || strings.Contains(a.notice, "?") {
		t.Errorf("w on that row opened a question: %q", a.notice)
	}
}

func TestARecordAnotherWindowChangedHasOnlyAWordTheFileProves(t *testing.T) {
	live := func() *tree.Node {
		return &tree.Node{ID: "1.1", Type: tree.NodeAgent, ClaudeID: "c1", Status: tree.StatusIdle}
	}
	stopped := "is not running the way this row shows it any more (another Arbor window saved that)"
	cases := []struct {
		name   string
		change func(*tree.Node) *tree.Node
		saved  bool
		want   string
	}{
		{"taken out of the file", func(*tree.Node) *tree.Node { return nil }, true, "was removed in another Arbor window"},
		{"never saved here", func(*tree.Node) *tree.Node { return nil }, false, ""},
		{"deleted by d", func(n *tree.Node) *tree.Node { n.EndedByYou, n.Status = true, tree.StatusKilled; return n }, true, "was deleted in another Arbor window"},
		{"folded by u", func(n *tree.Node) *tree.Node { n.EndedByYou, n.Status = true, tree.StatusFolded; return n }, true, "was folded in another Arbor window"},
		{"paused by w", func(n *tree.Node) *tree.Node { n.Paused, n.ClaudeState = true, "paused"; return n }, true, stopped},
		{"in the middle of a :restart", func(n *tree.Node) *tree.Node {
			n.Paused, n.ResumeID, n.ClaudeState = true, "conv-1", "paused"
			return n
		}, true, stopped},
		{"in the middle of a :close", func(n *tree.Node) *tree.Node {
			n.StoppedByRestart, n.Paused, n.LiveKey, n.ClaudeID, n.ClaudeState = false, true, "tmux:x", "tmux:x", "paused"
			return n
		}, true, stopped},
		{"its tmux server went away", func(n *tree.Node) *tree.Node { n.StoppedByRestart, n.ClaudeState = true, ""; return n }, true, stopped},
		{"ended on its own", func(n *tree.Node) *tree.Node { n.Status = tree.StatusKilled; return n }, true, ""},
		{"still live", func(n *tree.Node) *tree.Node { n.ClaudeState = "working"; return n }, true, ""},
	}
	for _, c := range cases {
		if got := changedElsewhere(live(), c.change(live()), c.saved); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	paused := live()
	paused.Paused = true
	if got := changedElsewhere(paused, paused, true); got != "" {
		t.Errorf("a record this window already held paused: %q", got)
	}
}

func TestAKeyOnTheOldRowAfterThisWindowResumedTheAgentIsNotRefused(t *testing.T) {
	s := newFoldScene(t, false, true, true)
	a := windowBeside(t, s)
	pauseChild(t, s)
	press(a, "w")
	if _, noted := a.track.changed["cccc2222"]; !noted {
		t.Fatalf("the other window's pause was not noted: %q", a.notice)
	}
	restoreWorld(t, a, map[string]string{"sess-child": s.cwt})
	a.agents.SetOutsideOps(t.TempDir(), func(pid int) (string, error) {
		if pid == 9001 {
			return "Sat Nov 14 09:00:01 2026", nil
		}
		if start, err := psStandIn(pid); err == nil {
			return start, nil
		}
		return "", errors.New("not running")
	}, nil)
	a.agents.SetCursorKey(agentsview.NodeRowKey(s.a.ID, s.child.ID))
	a.View()
	_, cmd := a.Update(keyMsg("w"))
	feed(a, cmd)
	if n := a.tree.Get(s.child.ID); n == nil || n.Paused || !strings.HasPrefix(a.notice, "Resumed") {
		t.Fatalf("this window did not resume the agent: %q", a.notice)
	}
	a.agents.SetCursorKey("claude:cccc2222")
	if row, ok := a.agents.CursorRow(); !ok || row.Key != "claude:cccc2222" {
		t.Fatalf("the old listing's row is not drawn after the resume: %v", rowNames(a))
	}
	a.View()
	a.notice = ""
	press(a, "w")
	if strings.Contains(a.notice, "another Arbor window") {
		t.Errorf("w on the old row of the agent this window resumed itself: %q", a.notice)
	}
}
