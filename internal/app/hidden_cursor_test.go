package app

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/ui"
)

const bossWorkers = "arbor-workers:claude:ag000010"

type hiddenScene struct {
	*deskEnv
	k    programs.Kind
	name string
	key  string
	node *tree.Node
}

func onHidden(t *testing.T, k programs.Kind) *hiddenScene {
	t.Helper()
	name := "x-" + k.ID
	if k.IsClaudeCode() {
		name = "solo"
	}
	sc := &hiddenScene{deskEnv: needyBehindLine(t, 140, name), k: k, name: name}
	m := sc.m
	m.Update(windowSize(140, 40))
	sc.key = pinnedLines(m)[0].key
	var n *tree.Node
	for _, have := range ui.AllNodes(m.tree) {
		if have.Type == tree.NodeAgent && programs.ClaudeKey(have.ClaudeID) == sc.key {
			n = have
		}
	}
	if n == nil {
		made, err := m.tree.AddAgentNode(tree.RootID, name, tree.NodeAgent, "")
		if err != nil {
			t.Fatal(err)
		}
		n = made
	}
	n.AgentRuntime, n.Process.TmuxSession, n.LiveKey, n.ClaudeID = k.Runtime, name, sc.key, sc.key
	if k.IsClaudeCode() {
		n.ClaudeID = "ag000013"
	}
	sc.node = n
	m.oneGo(pinnedLines(m)[0])
	m.Update(windowSize(141, 40))
	sc.on(t, sc.key, "at the start")
	return sc
}

func (sc *hiddenScene) on(t *testing.T, key, when string) {
	t.Helper()
	sc.m.View()
	row, ok := sc.m.agents.CursorRow()
	if !ok || row.Key != key {
		t.Errorf("%s, %s: the cursor is on %q (%v), want %q", sc.k.ID, when, row.Key, ok, key)
		return
	}
	if !slices.ContainsFunc(sc.m.oneLines(), func(l oneLine) bool { return l.row.Selected && l.key == key }) {
		t.Errorf("%s, %s: no line is marked", sc.k.ID, when)
	}
	if listed(sc.m, sc.name) {
		t.Errorf("%s, %s: the workers line opened by itself", sc.k.ID, when)
	}
}

func (sc *hiddenScene) stops(t *testing.T) {
	t.Helper()
	in := sc.m.agents.Inner()
	gone := func(p agentsview.CodexPane) bool { return p.Name == sc.name }
	in.CodexPanes = slices.DeleteFunc(in.CodexPanes, gone)
	in.OpenCodePanes = slices.DeleteFunc(in.OpenCodePanes, gone)
	in.BasicPanes = slices.DeleteFunc(in.BasicPanes, gone)
	if sc.k.IsClaudeCode() {
		in.Sessions = slices.DeleteFunc(slices.Clone(in.Sessions), func(s claudecode.Session) bool { return s.ID == "ag000013" })
		delete(in.TmuxNames, "ag000013")
	}
}

func lineOrParent(sc *hiddenScene) string {
	if sc.k.IsClaudeCode() {
		return "claude:ag000010"
	}
	return bossWorkers
}

func TestTheCursorOnAPinnedHiddenWorkerIsNeverLost(t *testing.T) {
	cases := map[string]struct {
		change func(*testing.T, *hiddenScene)
		want   func(*hiddenScene) string
	}{
		"paused": {change: func(t *testing.T, sc *hiddenScene) {
			sc.stops(t)
			sc.node.Paused, sc.node.LiveKey = true, ""
		}},
		"stopped by a restart": {change: func(t *testing.T, sc *hiddenScene) {
			sc.stops(t)
			sc.node.StoppedByRestart, sc.node.LiveKey = true, ""
		}},
		"started again": {change: func(t *testing.T, sc *hiddenScene) {
			sc.stops(t)
			sc.node.LiveKey = ""
			sc.m.agents.Inner().Started = map[string]agentsview.StartedAgent{sc.name: {At: time.Now(), ProjectID: sc.a.ID, Program: sc.k.Program}}
		}},
		"started again and asking": {change: func(t *testing.T, sc *hiddenScene) {
			sc.stops(t)
			sc.node.LiveKey = ""
			sc.m.agents.Inner().Started = map[string]agentsview.StartedAgent{sc.name: {At: time.Now(), ProjectID: sc.a.ID, Program: sc.k.Program, Trust: true}}
		}, want: func(sc *hiddenScene) string {
			if sc.k.IsOpenCode() || sc.k.Limited() {
				return bossWorkers
			}
			return "tmux:" + sc.name
		}},
		"deleted": {change: func(t *testing.T, sc *hiddenScene) {
			session := ""
			if sc.k.IsClaudeCode() {
				session = "ag000013"
			}
			sc.m.agents.RowDeleted(sc.a.ID, sc.node.ID, sc.key, session)
			sc.stops(t)
			sc.node.Status, sc.node.EndedByYou = tree.StatusKilled, true
		}, want: func(sc *hiddenScene) string {
			if sc.k.IsClaudeCode() {
				return "claude:ag000010"
			}
			return "claude:ag000011"
		}},
		"gone": {change: func(t *testing.T, sc *hiddenScene) {
			sc.stops(t)
			sc.node.Status, sc.node.EndedByYou = tree.StatusKilled, true
		}, want: lineOrParent},
	}
	for word, c := range cases {
		for _, k := range programs.All() {
			sc := onHidden(t, k)
			c.change(t, sc)
			sc.m.Update(windowSize(142, 40))
			want := bossWorkers
			if c.want != nil {
				want = c.want(sc)
			}
			sc.on(t, want, word)
		}
	}
}

func TestDrawingNeverMovesTheCursorOffAPinnedHiddenWorker(t *testing.T) {
	sc := onHidden(t, programs.ByID(programs.IDCodex))
	(stateRig{m: sc.m}).pane(sc.name).State = agentsview.CodexIdle
	sc.m.View()
	if row, _ := sc.m.agents.CursorRow(); row.Key != sc.key || len(sc.m.agents.Inner().CrewOpen) != 0 {
		t.Errorf("a draw moved the cursor to %q, open lines %v", row.Key, sc.m.agents.Inner().CrewOpen)
	}
	sc.m.Update(windowSize(142, 40))
	sc.on(t, bossWorkers, "once answered")
}

func hiddenChild(t *testing.T) (*foldScene, string) {
	t.Helper()
	s := newFoldScene(t, false, false, true)
	selectAgent(t, s.m, "parent")
	command(s.m, "lead")
	if err := s.m.ws.AddWorker(s.a.ID, "child-tmux", "parent"); err != nil {
		t.Fatal(err)
	}
	p, _, err := s.m.ws.ProjectByID(s.a.ID)
	if err != nil || p.Lead != "parent" {
		t.Fatalf("the lead is %q (%v), notice %q", p.Lead, err, s.m.notice)
	}
	in := s.m.agents.Inner()
	in.Projects[s.a.ID] = p
	key := ""
	for i := range in.Sessions {
		if in.TmuxNames[in.Sessions[i].ID] == "child-tmux" {
			in.Sessions[i].State = claudecode.StateNeedsYou
			key = programs.ClaudeKey(in.Sessions[i].ID)
		}
	}
	s.m.View()
	if rowListed(s.m, "child-tmux") || len(pinnedLines(s.m)) != 1 || pinnedLines(s.m)[0].key != key {
		t.Fatalf("the child is not only pinned: %v, %+v", rowNames(s.m), pinnedLines(s.m))
	}
	s.m.oneGo(pinnedLines(s.m)[0])
	s.m.View()
	return s, key
}

func TestDAndYOnAPinnedHiddenWorkerLeaveTheCursorOnARow(t *testing.T) {
	s, key := hiddenChild(t)
	s.key("d")
	s.m.View()
	s.key("y")
	for i := 0; i < 5 && !s.child.EndedByYou; i++ {
		s.m.View()
	}
	if !s.child.EndedByYou {
		t.Fatalf("not deleted; notice %q", s.m.notice)
	}
	if row, ok := s.m.agents.CursorRow(); !ok || row.Key == key || row.Head {
		t.Errorf("after d and y the cursor is on %q (%v)", row.Key, ok)
	}
}

func TestAPinnedHiddenWorkerKilledFromOutsideLeavesTheCursorOnARow(t *testing.T) {
	s, key := hiddenChild(t)
	s.listing(finished("pppp1111", "parent", s.parent.WorktreePath))
	for i := range 4 {
		pollAndLook(t, s.claudeEnv)
		if row, ok := s.m.agents.CursorRow(); !ok || i == 3 && row.Key == key {
			t.Errorf("poll %d: the cursor is on %q (%v), rows %v", i+1, row.Key, ok, rowNames(s.m))
		}
	}
}

func (sc *hiddenScene) set(asks bool) {
	if p := (stateRig{m: sc.m}).pane(sc.name); p != nil {
		p.State = agentsview.CodexIdle
		if asks {
			p.State = agentsview.CodexNeedsYou
		}
		return
	}
	in := sc.m.agents.Inner()
	for i := range in.Sessions {
		if programs.ClaudeKey(in.Sessions[i].ID) == sc.key {
			in.Sessions[i].State = claudecode.StateIdle
			if asks {
				in.Sessions[i].State = claudecode.StateNeedsYou
			}
		}
	}
}

func (sc *hiddenScene) stays(t *testing.T, when string) {
	t.Helper()
	sc.m.View()
	if row, ok := sc.m.agents.CursorRow(); !ok || row.Key != sc.key {
		t.Errorf("%s, %s: the cursor is on %q (%v), want %q", sc.k.ID, when, row.Key, ok, sc.key)
	}
}

func TestTheCursorStaysOnAHiddenWorkerWhileItsReplyBoxIsOpen(t *testing.T) {
	for _, k := range programs.All() {
		sc := onHidden(t, k)
		box := &sc.m.agents.Inner().Answer.Reply
		box.Open, box.Limit, box.Who.Name, box.Who.Program = true, 500, sc.name, k.Program
		box.Input.SetValue("hi")
		sc.set(false)
		sc.m.Update(windowSize(142, 40))
		sc.stays(t, "with the box open")
		sc.m.Update(keyMsg("s"))
		sc.stays(t, "after a letter in the box")
		if box.Gone || !box.Open || box.Input.Value() != "his" {
			t.Errorf("%s: gone %v, open %v, text %q, notice %q", k.ID, box.Gone, box.Open, box.Input.Value(), sc.m.notice)
		}
		sc.m.Update(keyNamed("esc"))
		if box.Open {
			t.Fatalf("%s: Esc left the box open", k.ID)
		}
		sc.m.Update(windowSize(143, 40))
		sc.on(t, bossWorkers, "with the box closed")
	}
}

func TestTheCursorStaysOnAHiddenWorkerWhileAQuestionAboutItIsOpen(t *testing.T) {
	for _, ask := range []string{"d", "w", "A"} {
		s, key := hiddenChild(t)
		open := s.m.questionOpen
		switch ask {
		case "A":
			mode := &s.m.agents.Inner().Answer.Mode
			mode.On, mode.View, mode.Key = true, s.m.view, key
			open = s.m.agents.AnswerModeOn
		default:
			s.key(ask)
		}
		if !open() {
			t.Fatalf("%s asked nothing; notice %q", ask, s.m.notice)
		}
		in := s.m.agents.Inner()
		for i := range in.Sessions {
			in.Sessions[i].State = claudecode.StateIdle
		}
		s.m.Update(windowSize(101, 40))
		s.m.View()
		if row, _ := s.m.agents.CursorRow(); row.Key != key || !open() {
			t.Errorf("%s: the cursor went to %q under the question (open %v)", ask, row.Key, open())
		}
		s.m.Update(keyNamed("esc"))
		if open() {
			t.Fatalf("%s: Esc left the question open", ask)
		}
		if row, ok := s.m.agents.CursorRow(); !ok || !row.WorkersGroup {
			t.Errorf("%s: after Esc the cursor is on %q (%v)", ask, row.Key, ok)
		}
	}
}

func TestEnterSpaceAndAWaitAfterTheCursorLeftAHiddenWorker(t *testing.T) {
	for _, k := range programs.All() {
		for _, key := range []string{"enter", " ", "A"} {
			sc := onHidden(t, k)
			now := time.Now()
			sc.m.agents.SetClock(func() time.Time { return now })
			sc.set(false)
			sc.m.Update(windowSize(142, 40))
			sc.m.agents.CursorShown()
			msg := keyMsg(key)
			if key == "enter" {
				msg = keyNamed(key)
			}
			sc.m.Update(msg)
			if !strings.Contains(sc.m.notice, "The list changed") {
				t.Errorf("%s, %q: notice %q", k.ID, key, sc.m.notice)
			}
			sc.on(t, bossWorkers, "after "+key)
			now = now.Add(time.Second)
			sc.m.Update(msg)
			if key != "A" && !listed(sc.m, sc.name) {
				t.Errorf("%s, %q: the line does not open a second later; notice %q", k.ID, key, sc.m.notice)
			}
		}
	}
}

func TestTheCursorComesBackToAHiddenWorkerMissingForOnePoll(t *testing.T) {
	for _, k := range programs.All() {
		for _, moved := range []bool{false, true} {
			sc := onHidden(t, k)
			in := sc.m.agents.Inner()
			sessions, codex, open, basic := in.Sessions, slices.Clone(in.CodexPanes), slices.Clone(in.OpenCodePanes), slices.Clone(in.BasicPanes)
			name := in.TmuxNames["ag000013"]
			sc.stops(t)
			sc.m.Update(windowSize(142, 40))
			if row, ok := sc.m.agents.CursorRow(); !ok || row.Key == sc.key {
				t.Fatalf("%s, missing: the cursor is on %q (%v)", k.ID, row.Key, ok)
			}
			want := sc.key
			if moved {
				sc.m.Update(keyMsg("k"))
				row, _ := sc.m.agents.CursorRow()
				want = row.Key
			}
			in.Sessions, in.CodexPanes, in.OpenCodePanes, in.BasicPanes = sessions, codex, open, basic
			if name != "" {
				in.TmuxNames["ag000013"] = name
			}
			sc.m.Update(windowSize(143, 40))
			sc.on(t, want, "listed again")
		}
	}
}
