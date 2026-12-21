package agentsview

import (
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
)

// The screens below stand in for OpenCode's terminal program. Each row is
// drawn the way OpenCode's own source draws it, tag v2.4.6 of
// github.com/anomalyco/opencode (the same in v2.5.1), every padding row and
// gap row included; the paths below are under packages/tui/src. A box's left
// border ("┃", ui/border.ts SplitBorder) runs down every row of the box.
//
// The prompt (component/prompt/index.tsx): the rows of the prompt box, its
// metadata row "Build · <model> <provider>" (PromptMetadataRow, 2036), its
// bottom rule "╹▀▀▀" (2052-2078: "╹" 2059, "▀" 2070) and under it the status
// row (2079-2163):
// while the session runs, the spinner (ui/spinner.ts createFrames, style
// "blocks": eight cells of "■" and "⬝"; "[⋯]" with animations off) and
// PromptInterruptStatus (137-172: "esc interrupt", "esc again to interrupt"
// once armed); while it is idle, the session's folder (footerLocation and
// locationLabel, 1786-1807: the folder, ":branch" in git, shortened from the
// left); then, on the right (feature-plugins/prompt/footer.tsx), the running
// shells and the context usage once the session has an answer
// (util/session.ts formatContextUsage), or "shift+tab agents" before that,
// and "ctrl+p commands". The row texts match what a real OpenCode 2.4.6 drew
// (testdata/opencode).
//
// The conversation lines are made up.
const (
	ocConversation = "  Fix the typo in the README\n\n   → Read README.md\n\n   The typo is on line 3; fixing it now.\n\n"
	ocPromptRows   = "  ┃\n  ┃\n  ┃\n  ┃  Build · Big Pickle OpenCode\n  ╹▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀\n"

	ocWorkingScreen      = ocConversation + ocPromptRows + "   ⬝⬝■■⬝⬝⬝⬝ esc interrupt               ↓ 1 shell · 12.3K (6%)  ctrl+p commands\n"
	ocArmedScreen        = ocConversation + ocPromptRows + "   ■⬝⬝⬝⬝⬝⬝⬝ esc again to interrupt                  12.3K (6%)  ctrl+p commands\n"
	ocStillSpinnerScreen = ocConversation + ocPromptRows + "   [⋯] esc interrupt                                12.3K (6%)  ctrl+p commands\n\n\n"
	ocIdleScreen         = ocConversation + ocPromptRows + "  ~/code/app:main                                    12.3K (6%)  ctrl+p commands\n"
	ocNewSessionScreen   = ocConversation + ocPromptRows + "  ~/code/app:main                     shift+tab agents  ctrl+p commands\n"
	ocCutMarkScreen      = ocConversation + ocPromptRows + "   ⬝⬝⬝⬝⬝⬝⬝esc...upt  ↓ 1 shell · 12.3K (6%)\n"
)

// A permission request (routes/session/permission.tsx) for a shell command,
// in a pane 80 columns or wider: the box SessionQuestion draws (501-523, its
// left border 511) holds an inner box (525: padding of one row above and
// below, a gap row between its children) with the header (535-537 around
// 200-215: "△ Permission required"; a shell command has no title row) and the
// body (181-197: "$ <command>", util/permission.ts 66-72), then the action row
// (541-613: a padding row above and below, 545 and 548) with the options
// (553-597: "Allow once", "Always allow" when the request can be saved,
// "Reject"; each a button with a cell of padding either side, a cell apart)
// and the hints (598-612: "ctrl+f fullscreen" from config/keybind.ts 287,
// "⇆ select", "enter confirm", two cells apart). Below 80 columns (428) the
// action row is a column: options, a gap row, then the hints.
const (
	ocPermissionTop    = "┃\n┃  △ Permission required\n┃\n┃  $ go test ./...\n┃\n┃\n"
	ocPermissionScreen = ocConversation + ocPermissionTop +
		"┃   Allow once   Always allow   Reject                ctrl+f fullscreen  ⇆ select  enter confirm\n┃\n"
	ocNarrowPermissionScreen = ocConversation + ocPermissionTop +
		"┃   Allow once   Always allow   Reject\n┃\n┃  ctrl+f fullscreen  ⇆ select  enter confirm\n┃\n"
)

// The box that asks why a permission is rejected (permission.tsx RejectPrompt,
// 309-402, its left border 318): an inner box (322: padding of one row above
// and below, a gap row between its children) with "△ Reject permission"
// (323-326) and "Tell OpenCode what to do differently" (327-329), then a row
// (331-401: a padding row above and below, 334 and 337) with the reason being
// typed (343-361) and "enter confirm", "esc cancel" (362-400). Below 80
// columns (283) that row is a column: the reason, a gap row, the keys.
const (
	ocRejectTop          = "┃\n┃  △ Reject permission\n┃\n┃  Tell OpenCode what to do differently\n┃\n┃\n"
	ocRejectScreen       = ocConversation + ocRejectTop + "┃  use go vet instead                                enter confirm  esc cancel\n┃\n"
	ocNarrowRejectScreen = ocConversation + ocRejectTop + "┃  use go vet instead\n┃\n┃  enter confirm  esc cancel\n┃\n"
)

// A question form (routes/session/form.tsx) with one field: the box (770-775,
// its left border 772) holds an inner box (776: padding of one row above and
// below, a gap row between its children) with the form's title (777-779), its
// message (780-784) and the field (882-1062: its question 884-886, a gap row,
// then each choice "<n>. <label>" 914-975 and "Type your own answer" 977-1025),
// then the key row (1127-1175: no padding above, a padding row below, 1133)
// with "↑↓ select" (1144), "enter" and the action (1160, actionLabel 197-211:
// "submit" for a single field), "esc dismiss" (1168, "esc close"
// while a typed choice of a many-choice field is edited, when "enter done"
// and no "↑↓ select" show).
const (
	ocFormTop    = "┃\n┃  Database\n┃\n┃  The app needs one to store its data.\n┃\n┃  Which database should it use?\n┃\n"
	ocFormScreen = ocConversation + ocFormTop +
		"┃  1. Postgres\n┃  2. SQLite\n┃  3. Type your own answer\n┃\n┃  ↑↓ select  enter submit  esc dismiss\n┃\n"
	ocFormEditingScreen = ocConversation + ocFormTop +
		"┃  1. [ ] Postgres\n┃  2. [✓] SQLite\n┃  3. [✓] Mongo\n┃\n┃  enter done  esc close\n┃\n"
)

func TestOpenCodeScreenReadsWorkingAskingAndIdle(t *testing.T) {
	for name, c := range map[string]struct {
		screen string
		want   CodexState
	}{
		"working":                                {ocWorkingScreen, CodexWorking},
		"working, interrupt armed":               {ocArmedScreen, CodexWorking},
		"working, animations off":                {ocStillSpinnerScreen, CodexWorking},
		"permission request":                     {ocPermissionScreen, CodexNeedsYou},
		"permission request, narrow":             {ocNarrowPermissionScreen, CodexNeedsYou},
		"rejecting a permission":                 {ocRejectScreen, CodexNeedsYou},
		"rejecting a permission, narrow":         {ocNarrowRejectScreen, CodexNeedsYou},
		"question form":                          {ocFormScreen, CodexNeedsYou},
		"question form, editing an answer":       {ocFormEditingScreen, CodexNeedsYou},
		"idle":                                   {ocIdleScreen, CodexIdle},
		"a new session with no answer yet":       {ocNewSessionScreen, CodexIdle},
		"working mark cut by a narrow pane":      {ocCutMarkScreen, CodexStarting},
		"empty":                                  {"", CodexStarting},
		"working mark in the conversation":       {"   ⬝⬝■■⬝⬝⬝⬝ esc interrupt\n" + ocNewSessionScreen, CodexIdle},
		"esc interrupt with no spinner before":   {ocConversation + ocPromptRows + "   press esc interrupt\n", CodexStarting},
		"permission words without the key row":   {ocConversation + "  △ Permission required\n" + ocNewSessionScreen, CodexIdle},
		"key row words without a box title":      {ocConversation + ocPromptRows + "   enter confirm\n", CodexStarting},
		"a box scrolled far above the prompt":    {"┃  △ Permission required\n┃   Allow once   Reject   ⇆ select  enter confirm\n┃\n" + ocConversation + ocConversation + ocNewSessionScreen, CodexIdle},
		"working wins over asking words above":   {"  △ Permission required\n" + ocWorkingScreen, CodexWorking},
		"a box's key row with only border below": {ocConversation + ocPermissionTop + "┃   Allow once   Reject                ctrl+f fullscreen  ⇆ select  enter confirm\n┃\n┃\n\n┃\n", CodexNeedsYou},
	} {
		state, model := OpenCodeScreen(c.screen)
		if state != c.want || model != "" {
			t.Errorf("%s: %q %q, want %q", name, state, model, c.want)
		}
	}
}

func TestTheOpenCodeRowSaysHowItsStateIsRead(t *testing.T) {
	k := programs.ByID(programs.IDOpenCode)
	if k.State != programs.StateFromScreen || !k.Allows(programs.Notify) || !countsScreen(k) {
		t.Fatalf("OpenCode row: state %v, notify %v", k.State, k.Allows(programs.Notify))
	}
	if read := screenReaderOf(k.Program); read == nil {
		t.Fatal("no screen reader for OpenCode")
	}
	for _, id := range []string{programs.IDClaudeCode, programs.IDCodex} {
		if countsScreen(programs.ByID(id)) {
			t.Errorf("%s counts screen states now", id)
		}
	}
}

func ocPane(state CodexState) CodexPane {
	return CodexPane{Name: "oc", State: state, PaneID: "%5", Path: "/p", Runtime: "opencode", Created: time.Now()}
}

func TestEachOpenCodeStateOnItsRowAndEverywhereARowIsRead(t *testing.T) {
	m, _, _, _ := newState(t)
	for state, want := range map[CodexState]struct {
		word, list, tree string
		rank             agentRank
		needsYou         bool
	}{
		CodexWorking:  {"working", ListWorking, "working", RankWorking, false},
		CodexNeedsYou: {"needs you", ListNeedsYou, "needs-you", RankNeedsYou, true},
		CodexIdle:     {"idle", ListIdle, "idle", RankIdle, false},
		CodexStarting: {"unknown", ListUnknown, "", RankWorking, false},
	} {
		row := m.openCodeRow(ocPane(state))
		if row.State != want.word || row.Rank != want.rank || row.NeedsYou() != want.needsYou || row.Warn != want.needsYou {
			t.Errorf("%s: row %q rank %d warn %v", state, row.State, row.Rank, row.Warn)
		}
		if got := listState(row); got != want.list {
			t.Errorf("%s: arbor list says %q, want %q", state, got, want.list)
		}
		if got := treeState(row); got != want.tree {
			t.Errorf("%s: tree state %q, want %q", state, got, want.tree)
		}
	}
	m.agents.OpenCodePanes = []CodexPane{ocPane(CodexWorking)}
	if f := m.collectFacts()["oc"]; !f.Working || f.Runtime != "opencode" {
		t.Errorf("Recent's facts of a working OpenCode agent: %+v", f)
	}
	m.agents.OpenCodePanes = []CodexPane{ocPane(CodexStarting)}
	if f := m.collectFacts()["oc"]; f.Working {
		t.Errorf("a running OpenCode agent counted as working: %+v", f)
	}
	d := m.openCodeDetail(m.openCodeRow(ocPane(CodexNeedsYou)))
	if d.Reason == "" {
		t.Error("the right pane does not say an asking OpenCode agent waits")
	}
	if d := m.openCodeDetail(m.openCodeRow(ocPane(CodexWorking))); d.Reason != "" {
		t.Errorf("a working OpenCode agent has a reason: %q", d.Reason)
	}
}

// ocEvents reads the OpenCode agent "oc" in each of states, one poll each, and
// gives the events each poll after the first fired, the way handlePoll finds
// them.
func ocEvents(m *State, states ...CodexState) [][]common.AgentEvent {
	var out [][]common.AgentEvent
	m.notify.CodexPrev, m.notify.Screens = nil, nil
	for i, st := range states {
		m.agents.OpenCodePanes = []CodexPane{ocPane(st)}
		evs := m.queueAgentEvents(common.AgentSet{}, i > 0)
		if i > 0 {
			out = append(out, evs)
		}
	}
	return out
}

func TestAnAskingOpenCodeAgentNeedsYouOnce(t *testing.T) {
	m, _, _, _ := newState(t)
	got := ocEvents(m, CodexWorking, CodexNeedsYou, CodexNeedsYou, CodexStarting, CodexWorking)
	if len(got[0]) != 1 {
		t.Fatalf("working to asking: %+v", got[0])
	}
	ev := got[0][0]
	if ev.Kind != common.EventNeedsYou || ev.Text != "oc needs you" || ev.Key != "opencode:oc" || ev.Tmux != "oc" {
		t.Errorf("event %+v", ev)
	}
	for i, evs := range got[1:] {
		if len(evs) != 0 {
			t.Errorf("step %d fired %+v", i+2, evs)
		}
	}
}

func TestAnOpenCodeAgentFinishesWhenItStaysIdleForTwoPolls(t *testing.T) {
	m, _, _, _ := newState(t)
	got := ocEvents(m, CodexWorking, CodexIdle, CodexIdle, CodexIdle, CodexWorking, CodexIdle, CodexWorking, CodexIdle, CodexIdle)
	want := []int{0, 1, 0, 0, 0, 0, 0, 1}
	for i, evs := range got {
		if len(evs) != want[i] {
			t.Errorf("poll %d fired %+v, want %d events", i+2, evs, want[i])
			continue
		}
		for _, ev := range evs {
			if ev.Kind != common.EventFinished || ev.Text != "oc finished" || ev.Key != "opencode:oc" || ev.Tmux != "oc" {
				t.Errorf("poll %d: event %+v", i+2, ev)
			}
		}
	}
	for _, steps := range [][]CodexState{
		{CodexStarting, CodexIdle, CodexIdle},
		{CodexNeedsYou, CodexIdle, CodexIdle},
		{CodexIdle, CodexIdle, CodexIdle},
	} {
		for _, evs := range ocEvents(m, steps...) {
			if len(evs) != 0 {
				t.Errorf("%v fired %+v", steps, evs)
			}
		}
	}
}

func TestAnOpenCodeScreenUnreadableForAFewPollsKeepsWhatItShowedBefore(t *testing.T) {
	m, _, _, _ := newState(t)
	count := func(states ...CodexState) (asks, finishes int) {
		for _, evs := range ocEvents(m, states...) {
			for _, ev := range evs {
				switch ev.Kind {
				case common.EventNeedsYou:
					asks++
				case common.EventFinished:
					finishes++
				default:
					t.Errorf("%v: event %+v", states, ev)
				}
			}
		}
		return asks, finishes
	}
	for name, c := range map[string]struct {
		states         []CodexState
		asks, finishes int
	}{
		"a question unreadable for one poll":     {[]CodexState{CodexWorking, CodexNeedsYou, CodexStarting, CodexNeedsYou}, 1, 0},
		"a question unreadable for a few polls":  {[]CodexState{CodexWorking, CodexNeedsYou, CodexStarting, CodexStarting, CodexStarting, CodexNeedsYou}, 1, 0},
		"a question back after a long gap":       {[]CodexState{CodexWorking, CodexNeedsYou, CodexStarting, CodexStarting, CodexStarting, CodexStarting, CodexNeedsYou}, 2, 0},
		"an answered question, then a new one":   {[]CodexState{CodexWorking, CodexNeedsYou, CodexWorking, CodexNeedsYou}, 2, 0},
		"answered, idle, then a new one":         {[]CodexState{CodexWorking, CodexNeedsYou, CodexIdle, CodexNeedsYou}, 2, 0},
		"answered unseen, a gap, then a new one": {[]CodexState{CodexWorking, CodexNeedsYou, CodexWorking, CodexStarting, CodexNeedsYou}, 2, 0},
		"working, a gap, then idle":              {[]CodexState{CodexWorking, CodexStarting, CodexIdle, CodexIdle, CodexIdle}, 0, 1},
		"idle, a gap, then idle":                 {[]CodexState{CodexWorking, CodexIdle, CodexIdle, CodexStarting, CodexIdle, CodexIdle}, 0, 1},
		"idle, a gap, then idle, from the start": {[]CodexState{CodexIdle, CodexIdle, CodexStarting, CodexIdle, CodexIdle}, 0, 0},
		"working, a long gap, then idle":         {[]CodexState{CodexWorking, CodexStarting, CodexStarting, CodexStarting, CodexStarting, CodexIdle, CodexIdle}, 0, 0},
	} {
		asks, finishes := count(c.states...)
		if asks != c.asks || finishes != c.finishes {
			t.Errorf("%s: %d asks, %d finishes, want %d and %d", name, asks, finishes, c.asks, c.finishes)
		}
	}
}

func TestAFinishedOpenCodeTurnGoesIntoRecent(t *testing.T) {
	m, _, _, _ := newState(t)
	m.agents.OpenCodePanes = []CodexPane{ocPane(CodexWorking)}
	m.rememberHistory()
	var finished []common.AgentEvent
	for _, evs := range ocEvents(m, CodexWorking, CodexIdle, CodexIdle) {
		finished = append(finished, evs...)
	}
	m.HistoryListener(finished)
	if len(finished) != 1 || len(m.history.Pending) != 1 {
		t.Fatalf("events %+v, %d records queued", finished, len(m.history.Pending))
	}
}

func TestAnOpenCodeScreenArborCannotReadFiresNothing(t *testing.T) {
	m, _, _, _ := newState(t)
	for _, steps := range [][]CodexState{
		{CodexWorking, CodexStarting},
		{CodexStarting, CodexStarting},
		{CodexStarting, CodexWorking},
		{CodexNeedsYou, CodexStarting},
	} {
		for _, evs := range ocEvents(m, steps...) {
			if len(evs) != 0 {
				t.Errorf("%v fired %+v", steps, evs)
			}
		}
	}
}

func TestOpenCodeEventsKeepTheQuietRules(t *testing.T) {
	m, _, _, _ := newState(t)
	if m.heldBack(common.AgentEvent{Kind: common.EventNeedsYou, Name: "oc", Tmux: "oc"}, "oc") != true {
		t.Error("an event of Arbor's own session is not held back")
	}
	m.notify.Cfg = m.notify.Cfg.WithMuted("oc", true)
	if !m.heldBack(common.AgentEvent{Kind: common.EventNeedsYou, Name: "oc", Tmux: "oc"}, "") {
		t.Error("a muted OpenCode agent is not held back")
	}
}

func TestAnIdleOrAskingOpenCodeAgentLetsTheDeskGoCalmARunningOneDoesNot(t *testing.T) {
	m, _, _, _ := newState(t)
	now := time.Now()
	m.agents.calm.clock = func() time.Time { return now }
	m.agents.Polled = true
	m.agents.Sessions = nil
	m.deskCalm()
	now = now.Add(calmAfter + time.Second)
	for state, calm := range map[CodexState]bool{CodexNeedsYou: true, CodexIdle: true, CodexWorking: false, CodexStarting: false} {
		m.agents.OpenCodePanes = []CodexPane{ocPane(state)}
		if got := m.deskCalm(); got != calm {
			t.Errorf("%s: calm %v, want %v", state, got, calm)
		}
	}
}

func TestOtherProgramsReadAsBefore(t *testing.T) {
	m, _, _, _ := newState(t)
	agy := CodexPane{Name: "ag", Runtime: "agy", PaneID: "%6", State: CodexNeedsYou, Created: time.Now()}
	if row := m.basicRow(agy); !row.Warn || row.Rank != RankNeedsYou || row.State != string(CodexNeedsYou) {
		t.Errorf("Antigravity row %q warn %v", row.State, row.Warn)
	}
	agy.State = CodexWorking
	if row := m.basicRow(agy); row.State != string(CodexWorking) || treeState(row) != "working" {
		t.Errorf("Antigravity working row %q tree %q", row.State, treeState(row))
	}
	agy.State = CodexStarting
	if row := m.basicRow(agy); treeState(row) != "" {
		t.Errorf("Antigravity running row tree %q", treeState(row))
	}
	m.agents.BasicPanes = []CodexPane{agy}
	if snap := m.codexSeen(); len(snap) != 1 {
		t.Errorf("basic panes in the events: %v", snap)
	}
	for _, f := range m.collectFacts() {
		if f.Working {
			t.Errorf("a basic pane counted as working in Recent: %+v", f)
		}
	}
	if screenReaderOf("codex") != nil || screenReaderOf("claude") != nil {
		t.Error("a program that reads no screen here got a reader")
	}
}
