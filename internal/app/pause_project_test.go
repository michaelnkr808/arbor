package app

import (
	"fmt"

	"github.com/charmbracelet/x/ansi"
	"github.com/michaelnkr808/arbor/internal/ui"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// w on a project's heading (pause_project.go): the pane, the team before the
// lead, each skip with its reason, the look again right before each pause,
// the scroll rule, and n, Esc or any other key dropping the offer. The pause
// of one agent is stood in for (pauseAllOne) where the test is about the
// order; the real one (a single w and its y) is the scenario suite's
// (internal/scenario/pauseproject_test.go).

// pauseEnv is a closeEnv (boss the lead, spec a specialist, solo a plain
// agent) whose pause of one agent only records the name and marks its
// record paused, as a pause that worked leaves it.
type pauseEnv struct {
	*closeEnv
	paused []string
	T      *testing.T
}

// pauseTick is any message: the run moves on after each one (Update).
type pauseTick struct{}

func newPauseEnv(t *testing.T) *pauseEnv {
	t.Helper()
	p := &pauseEnv{closeEnv: newCloseEnv(t)}
	was := pauseAllOne
	pauseAllOne = func(m *Model, row agentsview.Row) (tea.Cmd, string) {
		p.paused = append(p.paused, row.Name)
		p.node(row.Name).Paused = true
		return func() tea.Msg { return pauseTick{} }, ""
	}
	wasTick := pauseTickCmd
	pauseTickCmd = func(*pauseBatch) tea.Cmd { return nil } // the tests deliver the ticks
	t.Cleanup(func() { pauseAllOne, pauseTickCmd = was, wasTick })
	return p
}

// pauseKeyMsg is the key message of a key name ("y", "esc").
func pauseKeyMsg(name string) tea.KeyMsg {
	if name == "esc" {
		return tea.KeyMsg{Type: tea.KeyEsc}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(name)}
}

func (p *pauseEnv) node(name string) *tree.Node { return p.m.tree.Get(p.nodes[name]) }

// pauseOf pauses the agents named the way a pause leaves them: the record
// says paused and the process is no longer listed (its row is the record's).
func (p *pauseEnv) pauseOf(t *testing.T, names ...string) {
	t.Helper()
	gone := map[string]string{}
	for _, n := range names {
		p.node(n).Paused = true
		gone[n] = "gone"
	}
	if len(gone) == 3 { // an empty listing is read as no answer: one agent elsewhere keeps it an answer
		p.listing(fakeSession{ID: "ag000099", Name: "elsewhere", Cwd: t.TempDir(), State: "idle", Status: "idle", Age: time.Hour, SessionID: "sess-elsewhere"})
	} else {
		p.list(gone)
	}
	p.poll(t)
}

// onHeading puts the cursor on the project's heading and presses w.
func (p *pauseEnv) onHeading() {
	p.m.agents.PointAgentsAt("head:" + p.a.ID)
	pressCmd(p.m, "w")
}

// run answers y and delivers a message after each pause until the run ends.
func (p *pauseEnv) run(t *testing.T) {
	t.Helper()
	pressCmd(p.m, "y")
	for i := 0; i < 10 && p.m.pauseAll != nil; i++ {
		p.m.Update(pauseTick{})
	}
	if p.m.pauseAll != nil {
		t.Fatalf("the run did not end; notice %q", p.m.notice)
	}
}

func TestPauseOnAHeadingPausesTheTeamThenTheLead(t *testing.T) {
	p := newPauseEnv(t)
	m := p.m
	p.onHeading()
	if m.one.overlay != ovPauseAll || m.pauseAll == nil {
		t.Fatalf("no pane; notice %q", m.notice)
	}
	text := m.pauseAllText(100, 40)
	for _, want := range []string{"Pause 3 agents of", "Will pause:", "spec", "solo", "boss (the lead, last)", "y pauses   n cancels"} {
		if !strings.Contains(text, want) {
			t.Errorf("pane lacks %q:\n%s", want, text)
		}
	}
	if len(p.paused) != 0 {
		t.Fatalf("paused before y: %v", p.paused)
	}
	p.run(t)
	if len(p.paused) != 3 || p.paused[2] != "boss" {
		t.Fatalf("paused %v, want the team then boss", p.paused)
	}
	if !strings.HasPrefix(m.notice, "Paused 3 of 3 agents of") || strings.Contains(m.notice, "skipped") {
		t.Errorf("notice %q", m.notice)
	}
	if log := closeLogText(m); !strings.Contains(log, "Pause of 3 agents of") || !strings.Contains(log, "Paused 3 of 3 agents of") {
		t.Errorf("log:\n%s", log)
	}
}

// Every reason a single w (or a close) would refuse leaves the agent out of
// the plan, named with the reason.
func TestPauseOnAHeadingSkipsWithTheReason(t *testing.T) {
	for _, c := range []struct {
		name string
		set  func(p *pauseEnv, n *tree.Node)
		why  string
	}{
		{"paused already", func(p *pauseEnv, _ *tree.Node) { p.pauseOf(p.T, "solo") }, "paused already"},
		{"stopped by a restart", func(p *pauseEnv, n *tree.Node) {
			n.StoppedByRestart = true
			p.list(map[string]string{"solo": "gone"})
			p.poll(p.T)
		}, "a restart stopped it"},
		// The tracking rule binds no record to a listing whose record is
		// not of a live agent Arbor started: w says it has no record.
		{"a record that is not a live agent's", func(_ *pauseEnv, n *tree.Node) { n.Outside = true }, "Arbor has no record of it"},
		{"identity unknown", func(_ *pauseEnv, n *tree.Node) {
			n.Process.ProcUnknown, n.Process.AgentPID, n.Process.AgentStart = true, 4242, ""
		}, "can't tell yet which process"},
		{"another window closes it", func(p *pauseEnv, n *tree.Node) {
			now := time.Now()
			if err := p.m.ws.ClaimClose(workspace.CloseKey(p.a.ID, "solo"), workspace.CloseClaim{Token: "1-other", Session: "solo", Until: now.Add(5 * time.Minute)}, now); err != nil {
				panic(err)
			}
		}, "being closed in another window"},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := newPauseEnv(t)
			p.T = t
			c.set(p, p.node("solo"))
			p.onHeading()
			if p.m.pauseAll == nil {
				t.Fatalf("no pane; notice %q", p.m.notice)
			}
			text := p.m.pauseAllText(120, 40)
			if !strings.Contains(text, "Pause 2 agents of") || !strings.Contains(text, "Skipped:") || !strings.Contains(text, "solo: ") || !strings.Contains(text, c.why) {
				t.Errorf("pane:\n%s", text)
			}
			p.run(t)
			if strings.Join(p.paused, " ") != "spec boss" {
				t.Errorf("paused %v", p.paused)
			}
		})
	}
}

// Each agent is looked at again right before its pause: one paused, or
// taken by a close, after the pane was drawn is skipped with the reason,
// and nothing is done to it.
func TestPauseOnAHeadingLooksAgainBeforeEachPause(t *testing.T) {
	p := newPauseEnv(t)
	m := p.m
	p.onHeading()
	if m.pauseAll == nil || len(m.pauseAll.items) != 3 {
		t.Fatalf("no pane of three; notice %q", m.notice)
	}
	// Meanwhile: spec was paused (from another window, say) and another
	// window started closing solo.
	p.pauseOf(t, "spec")
	now := time.Now()
	if err := m.ws.ClaimClose(workspace.CloseKey(p.a.ID, "solo"), workspace.CloseClaim{Token: "1-other", Session: "solo", Until: now.Add(5 * time.Minute)}, now); err != nil {
		t.Fatal(err)
	}
	p.run(t)
	if strings.Join(p.paused, " ") != "boss" {
		t.Fatalf("paused %v, want boss only", p.paused)
	}
	for _, want := range []string{"Paused 1 of 3 agents of", "spec: paused already", "solo: it is being closed in another window"} {
		if !strings.Contains(m.notice+closeLogText(m), want) {
			t.Errorf("notice %q and log lack %q", m.notice, want)
		}
	}
}

// The run waits while another pane (a question of the owner's) is open, and
// goes on by itself once it closes: only messages reach it (Update), as in
// Arbor. A pane that stays open past the limit skips that agent, and the run
// still ends.
func TestPauseOnAHeadingWaitsForAnOpenPane(t *testing.T) {
	p := newPauseEnv(t)
	busy := true
	was := pauseAllSettled
	pauseAllSettled = func(*Model) bool { return !busy }
	t.Cleanup(func() { pauseAllSettled = was })
	p.onHeading()
	pressCmd(p.m, "y")
	p.m.Update(pauseTick{})
	if len(p.paused) != 0 || !strings.Contains(p.m.notice, "waits until the open pane is closed") {
		t.Fatalf("paused %v notice %q", p.paused, p.m.notice)
	}
	busy = false
	for i := 0; i < 10 && p.m.pauseAll != nil; i++ {
		p.m.Update(pauseTick{})
	}
	if len(p.paused) != 3 || p.m.pauseAll != nil {
		t.Fatalf("paused %v, run %v", p.paused, p.m.pauseAll != nil)
	}

	// A pane that never closes: each agent waits pauseWaitLimit, then is
	// skipped, and the run ends saying so.
	p = newPauseEnv(t)
	pauseAllSettled = func(*Model) bool { return false }
	p.onHeading()
	pressCmd(p.m, "y")
	for i := 0; i < 10 && p.m.pauseAll != nil; i++ {
		p.clock.jump(pauseWaitLimit + time.Second)
		p.m.Update(pauseTick{})
	}
	if p.m.pauseAll != nil || len(p.paused) != 0 || !strings.HasPrefix(p.m.notice, "Paused 0 of 3 agents") || !strings.Contains(closeLogText(p.m), "another pane stayed open") {
		t.Errorf("run %v paused %v notice %q", p.m.pauseAll != nil, p.paused, p.m.notice)
	}
}

// A pause that never answers is given up after pauseStepLimit: that agent is
// "its pause did not finish", and the run goes on and ends.
func TestPauseOnAHeadingGivesUpOnAPauseThatNeverEnds(t *testing.T) {
	p := newPauseEnv(t)
	open := 0
	was := pauseAllSettled
	pauseAllSettled = func(*Model) bool { return open == 0 }
	t.Cleanup(func() { pauseAllSettled = was })
	inner := pauseAllOne
	pauseAllOne = func(m *Model, row agentsview.Row) (tea.Cmd, string) {
		if row.Name == "spec" { // its pane stays open: its pause never answers
			open = 1
			p.paused = append(p.paused, "spec (hung)")
			return nil, ""
		}
		return inner(m, row)
	}
	p.onHeading()
	pressCmd(p.m, "y")
	p.m.Update(pauseTick{})
	if p.m.pauseAll == nil || p.m.pauseAll.cur == nil || p.m.pauseAll.cur.name != "spec" {
		t.Fatalf("spec is not under way: %q", p.m.notice)
	}
	for i := 0; i < 10 && p.m.pauseAll != nil; i++ { // its pane never closes
		p.clock.jump(pauseStepLimit + time.Second)
		p.m.Update(pauseTick{})
	}
	if p.m.pauseAll != nil || !strings.Contains(closeLogText(p.m), "spec: its pause did not finish") {
		t.Errorf("run %v notice %q log:\n%s", p.m.pauseAll != nil, p.m.notice, closeLogText(p.m))
	}
}

// Esc during a run stops it once the pause under way is done; the notice
// counts the agents never started.
func TestPauseOnAHeadingEscStopsTheRun(t *testing.T) {
	p := newPauseEnv(t)
	p.onHeading()
	pressCmd(p.m, "y")
	if p.m.pauseAll == nil || p.m.pauseAll.cur == nil {
		t.Fatalf("no pause under way: %q", p.m.notice)
	}
	pressCmd(p.m, "esc")
	for i := 0; i < 5 && p.m.pauseAll != nil; i++ {
		p.m.Update(pauseTick{})
	}
	if len(p.paused) != 1 || p.m.pauseAll != nil || p.m.notice != "Paused 1 of 3 agents of "+p.m.nameOfProject(p.a.ID)+"; stopped, not started: solo, boss" {
		t.Errorf("paused %v run %v notice %q", p.paused, p.m.pauseAll != nil, p.m.notice)
	}
}

// q during a run asks first; n keeps the run going.
func TestPauseOnAHeadingQAsksFirst(t *testing.T) {
	p := newPauseEnv(t)
	p.onHeading()
	pressCmd(p.m, "y")
	if isQuit(pressCmd(p.m, "q")) || !p.m.quitAsk || !strings.Contains(p.m.quitQuestion(), "pause of") {
		t.Fatalf("q did not ask: ask %v question %q", p.m.quitAsk, p.m.quitQuestion())
	}
	pressCmd(p.m, "n")
	if p.m.pauseAll == nil || p.m.notice != "Not quit; the pause goes on" {
		t.Errorf("n: run %v notice %q", p.m.pauseAll != nil, p.m.notice)
	}
}

// The run's final notice counts and names every skip, the ones known when
// the plan was made too, with one agent in the singular.
func TestPauseSummaryNamesThePlannedSkips(t *testing.T) {
	p := newPauseEnv(t)
	p.pauseOf(t, "spec", "solo")
	p.onHeading()
	p.run(t)
	if !strings.HasPrefix(p.m.notice, "Paused 1 of 3 agents of") || !strings.Contains(p.m.notice+closeLogText(p.m), "spec: paused already") {
		t.Errorf("notice %q", p.m.notice)
	}
	p = newPauseEnv(t)
	p.m.pauseAll = &pauseBatch{projectID: p.a.ID, project: "pa", items: []*pauseItem{{name: "x", done: true, paused: true}}}
	p.m.pauseAllFinish()
	if p.m.notice != "Paused 1 of 1 agent of pa" {
		t.Errorf("singular: %q", p.m.notice)
	}
}

// n, Esc or any other key drops the offer and changes nothing.
func TestPauseOnAHeadingCancelled(t *testing.T) {
	for _, key := range []string{"n", "esc", "x"} {
		p := newPauseEnv(t)
		p.onHeading()
		if p.m.pauseAll == nil {
			t.Fatalf("%s: no pane", key)
		}
		pressCmd(p.m, key)
		p.m.Update(pauseTick{})
		if p.m.pauseAll != nil || p.m.one.overlay != ovNone || len(p.paused) != 0 || p.m.notice != "Nothing was paused" {
			t.Errorf("%s: batch %v overlay %v paused %v notice %q", key, p.m.pauseAll != nil, p.m.one.overlay, p.paused, p.m.notice)
		}
	}
}

// A list taller than the pane: y is refused until every line was shown;
// Shift+Down shows the rest, and then y counts.
func TestPauseOnAHeadingNeedsEveryNameSeen(t *testing.T) {
	p := newPauseEnv(t)
	m := p.m
	m.Update(tea.WindowSizeMsg{Width: 90, Height: 14}) // the pane is shorter than its list
	p.onHeading()
	text := m.pauseAllText(60, 8)
	if m.pauseAll.seen || !strings.Contains(text, "more below (Shift+Down)") || strings.Contains(text, "boss (the lead, last)") {
		t.Fatalf("a short pane shows it all:\n%s", text)
	}
	pressCmd(m, "y")
	if m.pauseAll == nil || !m.pauseAll.confirm || len(p.paused) != 0 || !strings.HasPrefix(m.notice, "Scroll to see all 3 agents first") {
		t.Fatalf("y counted unseen: paused %v notice %q", p.paused, m.notice)
	}
	for i := 0; i < 10 && !m.pauseAll.seen; i++ {
		m.pauseAllKey(tea.KeyMsg{Type: tea.KeyShiftDown})
		text = m.pauseAllText(60, 8)
	}
	if !m.pauseAll.seen || !strings.Contains(text, "boss (the lead, last)") {
		t.Fatalf("Shift+Down did not show the rest:\n%s", text)
	}
	m.pauseAllKey(pauseKeyMsg("y"))
	for i := 0; i < 10 && m.pauseAll != nil; i++ {
		m.Update(pauseTick{})
	}
	if len(p.paused) != 3 {
		t.Errorf("paused %v after the whole list was seen", p.paused)
	}
}

// Every agent paused already: w offers to bring them all back
// (resume_project_test.go has the rest), and pauses nothing.
func TestPauseOnAHeadingWhenAllArePaused(t *testing.T) {
	p := newPauseEnv(t)
	p.pauseOf(t, "boss", "spec", "solo")
	p.onHeading()
	if p.m.pauseAll == nil || !p.m.pauseAll.resume || p.m.one.overlay != ovPauseAll || len(p.paused) != 0 {
		t.Errorf("batch %+v overlay %v paused %v notice %q", p.m.pauseAll, p.m.one.overlay, p.paused, p.m.notice)
	}
}

// One agent left to pause still asks: one key never stops a lead unasked.
func TestPauseOnAHeadingWithOneAgentStillAsks(t *testing.T) {
	p := newPauseEnv(t)
	p.pauseOf(t, "spec", "solo")
	p.onHeading()
	if p.m.pauseAll == nil || p.m.one.overlay != ovPauseAll || len(p.paused) != 0 {
		t.Fatalf("w paused the lead unasked: paused %v notice %q", p.paused, p.m.notice)
	}
	if text := p.m.pauseAllText(100, 40); !strings.Contains(text, "Pause 1 agent of") {
		t.Errorf("pane:\n%s", text)
	}
}

// Another computer's heading, Recent and Other are refused with the reason.
func TestPauseHeadingRefusals(t *testing.T) {
	remote := agentsview.Row{Head: true, Remote: &agentsview.RemoteRef{Machine: "framework"}}
	if why := pauseHeadingRefusal(remote); !strings.Contains(why, "framework") || !strings.Contains(why, "this computer") {
		t.Errorf("remote heading: %q", why)
	}
	if why := pauseHeadingRefusal(agentsview.Row{Head: true, ProjectID: agentsview.RecentKey}); !strings.Contains(why, "Recent") {
		t.Errorf("Recent heading: %q", why)
	}
	if why := pauseHeadingRefusal(agentsview.Row{Head: true}); !strings.Contains(why, "Other") {
		t.Errorf("Other heading: %q", why)
	}
	if why := pauseHeadingRefusal(agentsview.Row{Head: true, ProjectID: "p1"}); why != "" {
		t.Errorf("a project's heading is refused: %q", why)
	}
}

// The last notice fits one line of 80 columns: the count, the first names
// and "and N more"; the log keeps every reason.
func TestPauseSummaryFitsOneLine(t *testing.T) {
	var names []string
	for i := 0; i < 8; i++ {
		names = append(names, fmt.Sprintf("bright-moss-%d", i))
	}
	s := pauseAllShort("Paused 0 of 8 agents of proj-abc", names, "")
	if len([]rune(s)) > pauseLineWidth || !strings.Contains(s, "and ") || !strings.Contains(s, "bright-moss-0") {
		t.Errorf("%q (%d)", s, len([]rune(s)))
	}
	// Esc's "stopped" part is kept whole; the names give way to it.
	s = pauseAllShort("Paused 0 of 8 agents of proj-abc", names, "; stopped: 2 not started")
	if len([]rune(s)) > pauseLineWidth || !strings.Contains(s, "; stopped: 2 not started") || !strings.Contains(s, "8 skipped") {
		t.Errorf("%q (%d)", s, len([]rune(s)))
	}
}

// pauseFlow runs a command to its end and hands every message to Update,
// and theirs, a few rounds.
func pauseFlow(m *Model, cmd tea.Cmd) {
	for round := 0; round < 6 && cmd != nil; round++ {
		var next []tea.Cmd
		for _, msg := range messages(cmd) {
			_, c := m.Update(msg)
			next = append(next, c)
		}
		cmd = tea.Batch(next...)
	}
}

// Without the stand-in, each agent goes through a single w and its y: what
// the run says for solo is what w and y on solo's own row say.
func TestPauseOnAHeadingPausesAsASingleW(t *testing.T) {
	was := pauseTickCmd
	pauseTickCmd = func(*pauseBatch) tea.Cmd { return nil }
	t.Cleanup(func() { pauseTickCmd = was })
	r := newCloseEnv(t)
	m := r.m
	selectAgent(t, m, "solo")
	pressCmd(m, "w")
	if !m.tv.AgentFoldOpen() {
		t.Fatalf("w on solo asked nothing: %q", m.notice)
	}
	pauseFlow(m, pressCmd(m, "y"))
	single := m.notice
	soloPaused := r.m.tree.Get(r.nodes["solo"]).Paused

	r = newCloseEnv(t)
	m = r.m
	m.agents.PointAgentsAt("head:" + r.a.ID)
	pressCmd(m, "w")
	if m.pauseAll == nil {
		t.Fatalf("no pane: %q", m.notice)
	}
	pauseFlow(m, pressCmd(m, "y"))
	for i := 0; i < 10 && m.pauseAll != nil; i++ {
		_, c := m.Update(pauseTick{})
		pauseFlow(m, c)
	}
	if m.pauseAll != nil {
		t.Fatalf("the run did not end: %q", m.notice)
	}
	t.Logf("single w: %q; the run: %q", single, m.notice)
	if got := r.m.tree.Get(r.nodes["solo"]).Paused; got != soloPaused {
		t.Errorf("solo paused %v by the run, %v by a single w", got, soloPaused)
	}
	if !soloPaused {
		if want := pauseNotPausedWhy(single, "solo"); !strings.Contains(closeLogText(m), "solo: "+want) {
			t.Errorf("the run's reason for solo is not w's %q:\n%s", want, closeLogText(m))
		}
	}
}

// The reviewer's repro: a single w's pause still works when w and y on the
// heading come; the run waits for it and then goes on by itself, through
// messages only, and ends.
func TestPauseOnAHeadingAfterASingleWStillEnds(t *testing.T) {
	r := newCloseEnv(t)
	m := r.m
	was := pauseTickCmd
	pauseTickCmd = func(*pauseBatch) tea.Cmd { return nil }
	t.Cleanup(func() { pauseTickCmd = was })
	selectAgent(t, m, "solo")
	pressCmd(m, "w")
	single := pressCmd(m, "y")
	m.agents.PointAgentsAt("head:" + r.a.ID)
	pressCmd(m, "w")
	if m.pauseAll != nil || !strings.Contains(m.notice, "still working") {
		t.Fatalf("w on the heading while a pause works: run %v notice %q", m.pauseAll != nil, m.notice)
	}
	pauseFlow(m, single)
	pressCmd(m, "w")
	if m.pauseAll == nil {
		t.Fatalf("no pane once the pause ended: %q", m.notice)
	}
	c := pressCmd(m, "y")
	pauseFlow(m, c)
	for i := 0; i < 10 && m.pauseAll != nil; i++ {
		_, c := m.Update(pauseTick{})
		pauseFlow(m, c)
	}
	if m.pauseAll != nil {
		t.Fatalf("the run is stuck: %q", m.notice)
	}
}

// The reviewer's race: another window pauses the agent between the run's
// last look and its pause. The run must refuse, never resume it.
func TestPauseOnAHeadingNeverResumesAnAgentPausedMeanwhile(t *testing.T) {
	r := newCloseEnv(t)
	m := r.m
	was, wasTick := pauseAllBeforeOne, pauseTickCmd
	pauseTickCmd = func(*pauseBatch) tea.Cmd { return nil }
	pauseAllBeforeOne = func(m *Model, row agentsview.Row) {
		if row.Name == "solo" { // another window paused it, a moment ago
			m.tree.Get(r.nodes["solo"]).Paused = true
		}
	}
	t.Cleanup(func() { pauseAllBeforeOne, pauseTickCmd = was, wasTick })
	m.agents.PointAgentsAt("head:" + r.a.ID)
	pressCmd(m, "w")
	pauseFlow(m, pressCmd(m, "y"))
	for i := 0; i < 10 && m.pauseAll != nil; i++ {
		_, c := m.Update(pauseTick{})
		pauseFlow(m, c)
	}
	if n := m.tree.Get(r.nodes["solo"]); !n.Paused || strings.Contains(m.notice+closeLogText(m), "Resum") {
		t.Errorf("solo was resumed: %+v notice %q", n, m.notice)
	}
	if !strings.Contains(closeLogText(m), "solo: ") {
		t.Errorf("solo is not named as skipped:\n%s", closeLogText(m))
	}
}

// An agent Arbor did not start (an adopted one, which w on its row stops
// after a stronger question) is skipped with that reason, and no question
// is left open.
func TestPauseOnAHeadingSkipsAnAgentArborDidNotStart(t *testing.T) {
	e := ownScene(t)
	outsideInB(t, e)
	e.m.agents.PointAgentsAt("head:" + e.b.ID)
	pressCmd(e.m, "w")
	if e.m.tv.StopPending() {
		t.Fatal("w on the heading opened the stronger question")
	}
	text := e.m.notice
	if e.m.pauseAll != nil {
		text = e.m.pauseAllText(120, 40)
	}
	if !strings.Contains(text+closeLogText(e.m), "out-agent: Arbor did not start it") || !strings.Contains(text, "out-agent") {
		t.Errorf("out-agent is not skipped with its reason: %q", text)
	}
}

// Every way out of Arbor ends through Shutdown, which finishes a pause whose
// y was pressed (agentops FinishPause): none is left half done.
func TestShutdownFinishesAPauseUnderWay(t *testing.T) {
	r := newCloseEnv(t)
	m := r.m
	selectAgent(t, m, "solo")
	pressCmd(m, "w")
	if cmd := pressCmd(m, "y"); cmd == nil || !m.tv.AgentFoldOpen() {
		t.Fatalf("y started no pause: %q", m.notice)
	} // its command is never run: Arbor quits first
	m.Shutdown()
	if m.tv.AgentFoldOpen() {
		t.Errorf("the pause is still under way after Shutdown: %q", m.notice)
	}
}

// q then y during a project's pause quits, and the log names the agents
// never started.
func TestPauseOnAHeadingQuitLogsTheOnesNotStarted(t *testing.T) {
	p := newPauseEnv(t)
	p.onHeading()
	pressCmd(p.m, "y")
	pressCmd(p.m, "q")
	if !isQuit(pressCmd(p.m, "y")) {
		t.Fatalf("y did not quit: %q", p.m.notice)
	}
	if p.m.pauseAll != nil || !strings.Contains(closeLogText(p.m), "Arbor quit during the pause of") || !strings.Contains(closeLogText(p.m), "not started: solo, boss") {
		t.Errorf("log:\n%s", closeLogText(p.m))
	}
}

// A stronger question open elsewhere (w on an agent Arbor did not start)
// keeps w on a heading from starting a run on top of it. By keys that
// question takes every key first ("Not stopped"), so the guard is called
// straight, as a message arriving with the question open would.
func TestPauseOnAHeadingWaitsForAStopQuestion(t *testing.T) {
	e := ownScene(t)
	outsideInB(t, e)
	e.m.agents.PointAgentsAt("head:" + e.a.ID)
	head, ok := e.m.headingUnderCursor()
	if !ok {
		t.Fatal("no heading under the cursor")
	}
	cursorOnAgent(t, e, "out-agent", e.b)
	pressCmd(e.m, "w")
	if !e.m.tv.StopPending() {
		t.Fatalf("w on out-agent asked nothing: %q", e.m.notice)
	}
	e.m.pauseProjectCommand(head)
	if e.m.pauseAll != nil || !strings.Contains(e.m.notice, "Another agent action is open") || !e.m.tv.StopPending() {
		t.Errorf("run %v notice %q stop question %v", e.m.pauseAll != nil, e.m.notice, e.m.tv.StopPending())
	}
}

// At 80 columns the heading's bottom line still names w, and the pane's
// long last line is wrapped, never cut.
func TestPauseFitsEightyColumns(t *testing.T) {
	if got := ansi.Strip(ui.RenderOneBar(ui.OneBar{Ctx: ui.HintAgentsHead, Width: 80, Needs: 1})); !strings.Contains(got, "w (un)pause") || ansi.StringWidth(strings.TrimRight(got, " ")) > 80 {
		t.Errorf("heading line: %q", got)
	}
	p := newPauseEnv(t)
	p.onHeading()
	p.m.pauseAll.seen = false // a window too short for the list
	text := ansi.Strip(p.m.pauseAllText(40, 8))
	if !strings.Contains(text, "more below (Shift+Down)") {
		t.Errorf("the marker is cut:\n%s", text)
	}
	if !strings.Contains(strings.Join(strings.Fields(text), " "), "Shift+Down shows the rest; y counts once all were shown; n cancels") {
		t.Errorf("the scroll hint is cut:\n%s", text)
	}
}

// Another window holds the project's lock all the while Arbor quits: the
// paused record is not written without the lock, and the owner is told so
// plainly, on the way out and in the log, with the conversation to continue.
// With the lock free (after a short wait) the record is saved.
func TestShutdownSaysSoWhenThePauseCanNotBeRecorded(t *testing.T) {
	q := quitLockWait
	quitLockWait = 100 * time.Millisecond
	was := pauseSettle
	t.Cleanup(func() { quitLockWait, pauseSettle = q, was })
	pauseSettle = func(m *Model) (string, string, bool, bool) { // a stop that worked
		name, resume, _, ok := m.tv.SettlePause()
		return name, resume, ok, ok
	}
	r := newCloseEnv(t)
	m := r.m
	selectAgent(t, m, "solo")
	pressCmd(m, "w")
	if cmd := pressCmd(m, "y"); cmd == nil {
		t.Fatalf("y started no pause: %q", m.notice)
	}
	lock, err := workspace.Open(m.ws.Home()).LockProject(r.a.ID, 0) // the other window
	if err != nil {
		t.Fatal(err)
	}
	m.Shutdown()
	lock.Release()
	err = m.SaveErr()
	if err == nil || !strings.Contains(err.Error(), "solo was stopped for its pause, but its paused record could not be saved") {
		t.Fatalf("no warning on the way out: %v", err)
	}
	if !strings.Contains(closeLogText(m), "solo was stopped for its pause") {
		t.Errorf("the log does not say so:\n%s", closeLogText(m))
	}
	m.Shutdown() // Shutdown runs again after the program ends: the warning stays
	if err := m.SaveErr(); err == nil || !strings.Contains(err.Error(), "solo was stopped") {
		t.Errorf("the second Shutdown lost the warning: %v", err)
	}

	// The lock is free: the record is saved and nothing is said.
	r = newCloseEnv(t)
	m = r.m
	selectAgent(t, m, "solo")
	pressCmd(m, "w")
	pressCmd(m, "y")
	m.Shutdown()
	if err := m.SaveErr(); err != nil && strings.Contains(err.Error(), "solo was stopped") {
		t.Errorf("warned with the lock free: %v", err)
	}
}

// When the run ends while q's question is up, the question still speaks of
// the pause, not of a close.
func TestPauseQuitQuestionAfterTheRunEnds(t *testing.T) {
	p := newPauseEnv(t)
	p.onHeading()
	pressCmd(p.m, "y")
	pressCmd(p.m, "q")
	for i := 0; i < 10 && p.m.pauseAll != nil; i++ {
		p.m.Update(pauseTick{})
	}
	if q := p.m.quitQuestion(); strings.Contains(q, "close") || !strings.Contains(q, "pause") {
		t.Errorf("question %q", q)
	}
}
