package app

import (
	"context"
	"github.com/michaelnkr808/arbor/internal/common"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/crew"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// Every key the app says works must work.
//
// The idea in plain words: the hint line, the status bar and the "?" list all
// name keys. A key that is named but does nothing is a lie, and the owner found
// one ("z fold": z alone waits for a second key). This test reads the names out
// of the key table (ui.KeyTable) and out of the hand-written status bars, then
// presses each one in the view it is named in, through Model.Update (the real
// key handler of that view), on a scene that has something for the key to act
// on. A key passes when pressing it changes what is drawn or leaves a notice.
// A key that leaves everything exactly as it was fails the test.
//
// A key is tried on every scene of its view and passes on the first one where
// it does something, except hint fragments: a fragment such as "u fold" is
// shown only while the cursor is on one kind of row, so it must work on that
// kind of row (the scene for the fragment's hint context).

// ---- the scene ----

// keyScene is a project with agents to act on.
type keyScene struct {
	*deskEnv
	shown *fakeShown
}

// fakeShown stands in for the tmux pane swap: it says which pane is beside
// Arbor, so Esc has something to put back.
type fakeShown struct {
	origins map[string]string
	hides   int
	// Arbor's pane was widened for a panel: how often, how often it went back.
	widens, restores int
	wide             bool
	// Arbor's pane was sized to a share of the window: each percent asked for.
	sizes        []int
	sizeRestores int
}

func (f *fakeShown) Toggle(context.Context, tmuxdesk.Target, string) (tmuxdesk.Outcome, error) {
	return tmuxdesk.Shown, nil
}
func (f *fakeShown) Focus(context.Context) error { return nil }
func (f *fakeShown) SetLabel(context.Context, string) error {
	return nil
}
func (f *fakeShown) OpenAttach(context.Context, string, string) (tmuxdesk.Outcome, error) {
	return tmuxdesk.Shown, nil
}
func (f *fakeShown) Hide(context.Context) error {
	f.hides++
	f.origins = nil
	return nil
}
func (f *fakeShown) RestoreMarked(context.Context) (int, error) { return 0, nil }
func (f *fakeShown) AttachShown() string                        { return "" }
func (f *fakeShown) Origins() map[string]string                 { return f.origins }
func (f *fakeShown) Widen(context.Context) error {
	f.widens++
	f.wide = true
	return nil
}
func (f *fakeShown) Size(_ context.Context, percent, _ int) error {
	f.sizes = append(f.sizes, percent)
	return nil
}
func (f *fakeShown) RestoreSize(context.Context) error {
	f.sizeRestores++
	return nil
}
func (f *fakeShown) Restore(context.Context) error {
	if f.wide {
		f.restores++
	}
	f.wide = false
	return nil
}

// newKeyScene builds the scene: a tmux agent, two background agents (one that
// needs you), a worker waiting for y or n, a task and a log line.
func newKeyScene(t *testing.T) *keyScene {
	t.Helper()
	e := newDeskEnv(t)
	// One frozen instant for the whole scene: the Recent group reads "today"
	// from this clock and the finished agent below ends at it, so a run that
	// crosses midnight (UTC or local) cannot split them across two days.
	frozen := time.Now()
	e.m.agents.Inner().Now = func() time.Time { return frozen }
	e.hostInTmux("arbor-live-one", 400, 500)
	e.hostInTmux("far-one", 800, 850)
	e.listing(
		interactive("i0000001", "one", e.a.Path, 500, "working", "busy"),
		working("ag000001", "bg-one", e.a.Path),
		blocked("ag000002", "needy", e.a.Path),
		interactive("i0000009", "far", "/nowhere", 850, "working", "busy"), // a folder of no project: under Other
		interactive("i0000008", "term", e.a.Path, 900, "working", "busy"),  // not in tmux: one of the owner's terminals
	)
	e.poll(t)
	m := e.m
	// one agent finished today: the Recent group
	m.agents.HandleHistoryDone(agentsview.HistoryDoneMsg{Rec: workspace.HistoryRecord{Name: "old-one", ProjectID: e.a.ID, Project: e.a.Name, Runtime: "claude", Ended: frozen, HowItEnded: workspace.EndedFinished}})
	// bg-one is a lead: three live workers (one blocked) and a finished one
	m.agents.Inner().Crews = map[string]crew.Lead{"ag000001": {Workers: []crew.Worker{
		{ID: "w1", Description: "first", AgentType: "general-purpose", SpawnDepth: 1},
		{ID: "w2", Description: "second", AgentType: "general-purpose", SpawnDepth: 1},
		{ID: "w3", Description: "old", AgentType: "general-purpose", Finished: true, SpawnDepth: 1, Report: crew.Report{Status: crew.ReportDone, ID: "d"}},
	}}}
	sc := &keyScene{deskEnv: e, shown: &fakeShown{}}
	return sc
}

// shownBesideArbor makes the tmux agent look like it is beside Arbor.
func (sc *keyScene) shownBesideArbor() {
	sc.shown.origins = map[string]string{"%400": "arbor-live-one"}
	sc.m.agents.UseLiveSidebar(sc.shown)
}

// pointAgents puts the Agents cursor on the first row that match says yes to.
func (sc *keyScene) pointAgents(t *testing.T, what string, match func(r agentsview.Row) bool) {
	t.Helper()
	goView(sc.m, common.ViewAgents)
	sc.m.agents.Inner().OtherOpen = true
	for _, r := range sc.m.agents.AgentRows() {
		if match(r) {
			sc.m.agents.PointAgentsAt(r.Key)
			return
		}
	}
	t.Fatalf("no %s row in %v", what, rowNames(sc.m))
}

// ---- pressing keys ----

// keyNames are the names the tests use for keys that are not one character.
var keyNames = map[string]tea.KeyMsg{
	"enter":    {Type: tea.KeyEnter},
	"tab":      {Type: tea.KeyTab},
	"esc":      {Type: tea.KeyEsc},
	"up":       {Type: tea.KeyUp},
	"down":     {Type: tea.KeyDown},
	"pgup":     {Type: tea.KeyPgUp},
	"pgdown":   {Type: tea.KeyPgDown},
	"ctrl+b":   {Type: tea.KeyCtrlB},
	"shift+up": {Type: tea.KeyShiftUp},
}

func keyOf(name string) tea.KeyMsg {
	if k, ok := keyNames[name]; ok {
		return k
	}
	return namedKey(name)
}

// look is everything a key could change that the owner can see: what is drawn
// (which includes the hint line, the status bar and any notice), the notice,
// and the view.
func look(m *Model) string {
	return ansi.Strip(m.View()) + "\x00" + m.notice + "\x00" + string(rune(m.view))
}

// settleKey runs the command a key returned (a key may start a read and show the
// answer when it comes back), waits a moment for it, and hands what it made to
// the model. It reports whether the command asked to quit. A command that
// takes longer than the wait (a blink, a long poll) is left alone.
func settleKey(m *Model, cmd tea.Cmd, depth int) (quit bool) {
	if cmd == nil || depth > 2 {
		return false
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	select {
	case msg := <-done:
		switch msg := msg.(type) {
		case tea.QuitMsg:
			return true
		case tea.BatchMsg:
			for _, c := range msg {
				quit = settleKey(m, c, depth+1) || quit
			}
		case nil:
		default:
			_, next := m.Update(msg)
			quit = settleKey(m, next, depth+1) || quit
		}
	case <-time.After(300 * time.Millisecond):
	}
	return quit
}

// pressChanges presses a sequence of keys and says whether the last one did
// something: the screen or notice changed once its command (if any) answered,
// or the key asked to quit.
func pressChanges(m *Model, seq ...string) bool {
	for i, k := range seq {
		before := look(m)
		_, cmd := m.Update(keyOf(k))
		if i < len(seq)-1 {
			continue
		}
		if settleKey(m, cmd, 0) {
			return true
		}
		// A key that only arms a prefix ("z" or "g" waiting for its second
		// key) has not done anything yet: that is what a chord is.
		if m.motion.prefix != "" || m.agents.FoldPrefixPending() {
			return false
		}
		return look(m) != before || m.notice != ""
	}
	return false
}

// ---- which keys, from the table and from the status bars ----

// firstKey turns the first word of a hint fragment into the key it names; ok
// is false for a word that is not a key (a count, a heading).
func firstKey(fragment string) (string, bool) {
	word, _, _ := strings.Cut(fragment, " ")
	switch word {
	case "↵":
		return "enter", true
	case "␣", "space":
		return " ", true
	case "Esc":
		return "esc", true
	case "Tab":
		return "tab", true
	case "j/k":
		return "j", true
	case "PgUp/PgDn":
		return "pgup", true
	case "Shift+letter":
		return "F", true
	case "":
		return "", false
	}
	if r := []rune(word); len(r) == 1 {
		return word, true
	}
	return "", false
}

// ---- the views and their scenes ----

// viewScene is one place the cursor can stand in a view.
type viewScene struct {
	name string
	// hint is the hint context this scene stands for ("" for none).
	hint string
	make func(t *testing.T) *Model
}

// scenesOf are the scenes of a view. A key that has a hint fragment is tried
// on the scene of that fragment's context; every key is also tried on all of
// the view's scenes.
func scenesOf(view string) []viewScene {
	switch view {
	case ui.KeyAgents:
		return []viewScene{
			{"a tmux agent", ui.HintAgentsSession, func(t *testing.T) *Model {
				sc := newKeyScene(t)
				sc.pointAgents(t, "tmux agent", func(r agentsview.Row) bool { return r.TmuxName != "" && r.Session != nil })
				return sc.m
			}},
			{"a project heading", ui.HintAgentsHead, func(t *testing.T) *Model {
				sc := newKeyScene(t)
				sc.pointAgents(t, "heading", func(r agentsview.Row) bool { return r.Head && r.ProjectID == sc.a.ID })
				return sc.m
			}},
			{"a background agent that needs you", "", func(t *testing.T) *Model {
				sc := newKeyScene(t)
				sc.pointAgents(t, "needy", func(r agentsview.Row) bool { return r.Name == "needy" })
				return sc.m
			}},
			{"the workers line of a lead", ui.HintAgentsFold, func(t *testing.T) *Model {
				sc := newKeyScene(t)
				sc.pointAgents(t, "workers line", func(r agentsview.Row) bool { return r.WorkersGroup })
				return sc.m
			}},
			{"a worker of a lead", ui.HintAgentsWorker, func(t *testing.T) *Model {
				sc := newKeyScene(t)
				sc.m.agents.Inner().CrewOpen = map[string]bool{"claude:ag000001": true}
				sc.pointAgents(t, "worker", func(r agentsview.Row) bool { return r.Worker })
				return sc.m
			}},
			{"one of your own terminals", ui.HintAgentsDim, func(t *testing.T) *Model {
				sc := newKeyScene(t)
				sc.pointAgents(t, "terminal", func(r agentsview.Row) bool { return r.Name == "term" })
				return sc.m
			}},
			{"the Other heading", ui.HintAgentsOther, func(t *testing.T) *Model {
				sc := newKeyScene(t)
				sc.pointAgents(t, "Other heading", func(r agentsview.Row) bool { return r.Head && r.ProjectID == "" })
				return sc.m
			}},
			{"an agent under Other", ui.HintAgentsOtherAg, func(t *testing.T) *Model {
				sc := newKeyScene(t)
				sc.pointAgents(t, "far agent", func(r agentsview.Row) bool { return r.Name == "far-one" })
				return sc.m
			}},
			{"the Recent heading", ui.HintAgentsRecent, func(t *testing.T) *Model {
				sc := newKeyScene(t)
				sc.pointAgents(t, "Recent heading", func(r agentsview.Row) bool { return r.Head && r.ProjectID == agentsview.RecentKey })
				return sc.m
			}},
			{"a record under Recent", ui.HintAgentsRecord, func(t *testing.T) *Model {
				sc := newKeyScene(t)
				sc.pointAgents(t, "Recent heading", func(r agentsview.Row) bool { return r.Head && r.ProjectID == agentsview.RecentKey })
				sc.m.agents.Fold("o")
				sc.pointAgents(t, "record", func(r agentsview.Row) bool { return r.ProjectID == agentsview.RecentKey && !r.Head })
				return sc.m
			}},
			{"a node row", ui.HintAgentsNode, func(t *testing.T) *Model {
				sc := newKeyScene(t)
				paused, err := sc.m.tree.AddAgentNode(tree.RootID, "paused-one", tree.NodeAgent, "") // a paused agent is a row of its node
				if err != nil {
					t.Fatal(err)
				}
				paused.Paused = true
				sc.pointAgents(t, "node", func(r agentsview.Row) bool { return r.NodeID != "" })
				return sc.m
			}},
			{"an agent shown beside Arbor", ui.HintShown, func(t *testing.T) *Model {
				sc := newKeyScene(t)
				sc.shownBesideArbor()
				sc.pointAgents(t, "tmux agent", func(r agentsview.Row) bool { return r.TmuxName != "" && r.Session != nil })
				return sc.m
			}},
		}
	}
	return nil
}
