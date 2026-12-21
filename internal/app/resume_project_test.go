package app

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// w on a heading whose agents are all paused (resume_project.go): the
// decision between pausing and bringing back, the lead first, each agent
// started once, a failure in the middle, Esc, q, and the look once more
// right before each resume. The resume of one agent is stood in for
// (resumeAllOne) where the test is about the run; the real one (a single w
// on a paused row) is TestResumeOnAHeadingResumesAsASingleW's and the
// scenario suite's (internal/scenario/resumeproject_test.go).

// resumeEnv is a pauseEnv whose resume of one agent records the name and
// marks the record running again, as a resume that worked leaves it. fail
// makes one refuse at its start; late makes one fail after it started (its
// answer comes back as w's "Not resumed" notice).
type resumeEnv struct {
	*pauseEnv
	resumed []string
	fail    map[string]string
	late    map[string]string
	fresh   map[string]bool // its resume answers "started fresh" (w's notice)
}

func newResumeEnv(t *testing.T) *resumeEnv {
	t.Helper()
	p := newPauseEnv(t)
	p.T = t
	r := &resumeEnv{pauseEnv: p, fail: map[string]string{}, late: map[string]string{}, fresh: map[string]bool{}}
	was := resumeAllOne
	resumeAllOne = func(m *Model, row agentsview.Row) (tea.Cmd, string) {
		r.resumed = append(r.resumed, row.Name)
		if why := r.fail[row.Name]; why != "" {
			return nil, why
		}
		if r.late[row.Name] == "" {
			p.node(row.Name).Paused = false
		}
		return func() tea.Msg { return pauseTick{} }, ""
	}
	t.Cleanup(func() { resumeAllOne = was })
	return r
}

// tick delivers one message; an agent set to fail late answers first (w's
// notice, as handleResumeDone leaves it).
func (r *resumeEnv) tick() {
	if b := r.m.pauseAll; b != nil && b.cur != nil {
		if why := r.late[b.cur.name]; why != "" {
			r.m.notice = "Not resumed: " + b.cur.name + ": " + why + ". It stays paused"
		}
		if r.fresh[b.cur.name] {
			r.m.notice = "Resumed " + b.cur.name + " in ~/x, started fresh: it had no conversation to continue."
		}
	}
	r.m.Update(pauseTick{})
}

// runAll answers y and delivers messages until the run ends.
func (r *resumeEnv) runAll(t *testing.T) {
	t.Helper()
	pressCmd(r.m, "y")
	for i := 0; i < 10 && r.m.pauseAll != nil; i++ {
		r.tick()
	}
	if r.m.pauseAll != nil {
		t.Fatalf("the run did not end; notice %q", r.m.notice)
	}
}

func TestResumeOnAHeadingBringsThemAllBackLeadFirst(t *testing.T) {
	r := newResumeEnv(t)
	m := r.m
	r.pauseOf(t, "boss", "spec", "solo")
	r.onHeading()
	if m.one.overlay != ovPauseAll || m.pauseAll == nil || !m.pauseAll.resume {
		t.Fatalf("no resume pane; notice %q", m.notice)
	}
	text := m.pauseAllText(100, 40)
	for _, want := range []string{"Bring back 3 agents of", "Will bring back:", "boss (the lead, first)", "spec", "solo", "y brings them back   n cancels"} {
		if !strings.Contains(text, want) {
			t.Errorf("pane lacks %q:\n%s", want, text)
		}
	}
	if len(r.resumed) != 0 {
		t.Fatalf("resumed before y: %v", r.resumed)
	}
	r.runAll(t)
	if len(r.resumed) != 3 || r.resumed[0] != "boss" {
		t.Fatalf("resumed %v, want boss first, then the team", r.resumed)
	}
	for _, n := range []string{"boss", "spec", "solo"} {
		if r.node(n).Paused {
			t.Errorf("%s is still paused", n)
		}
	}
	if !strings.HasPrefix(m.notice, "Brought back 3 of 3 agents of") || strings.Contains(m.notice, "not back") {
		t.Errorf("notice %q", m.notice)
	}
	if log := closeLogText(m); !strings.Contains(log, "Resume of 3 agents of") || !strings.Contains(log, "Brought back 3 of 3 agents of") {
		t.Errorf("log:\n%s", log)
	}
}

// Each agent is started once, however many messages come after; w on the
// heading while the run goes starts nothing more; once all are back, w on
// the heading pauses again.
func TestResumeOnAHeadingStartsEachAgentOnce(t *testing.T) {
	r := newResumeEnv(t)
	r.pauseOf(t, "boss", "spec", "solo")
	r.onHeading()
	pressCmd(r.m, "y")
	if r.m.pauseAll == nil || r.m.pauseAll.cur == nil {
		t.Fatalf("nothing under way: %q", r.m.notice)
	}
	r.onHeading() // w again while the run goes
	if !strings.Contains(r.m.notice, "Bringing back") || !strings.Contains(r.m.notice, "is under way") {
		t.Errorf("w during the run: %q", r.m.notice)
	}
	for i := 0; i < 20; i++ {
		r.tick()
	}
	seen := map[string]int{}
	for _, n := range r.resumed {
		seen[n]++
	}
	if len(seen) != 3 || seen["boss"] != 1 || seen["spec"] != 1 || seen["solo"] != 1 {
		t.Fatalf("resumed %v, want each once", r.resumed)
	}
	r.list(nil) // the three run again
	r.poll(t)
	r.onHeading()
	if r.m.pauseAll == nil || r.m.pauseAll.resume || len(r.m.pauseAll.items) != 3 {
		t.Errorf("w on the heading once all are back does not offer the pause: %+v %q", r.m.pauseAll, r.m.notice)
	}
}

// Which w a heading gets: pause while anything w could pause runs, bring
// back when nothing runs that w could pause and something is paused. Agents
// w can't act on either way (a close holds them, Arbor did not start them)
// never decide it.
func TestWOnAHeadingDecidesPauseOrBringBack(t *testing.T) {
	claim := func(p *pauseEnv, names ...string) {
		now := time.Now()
		for _, n := range names {
			if err := p.m.ws.ClaimClose(workspace.CloseKey(p.a.ID, n), workspace.CloseClaim{Token: "1-other", Session: n, Until: now.Add(5 * time.Minute)}, now); err != nil {
				panic(err)
			}
		}
	}
	for _, c := range []struct {
		name    string
		set     func(p *pauseEnv)
		resume  bool
		items   []string
		already int
		text    string
	}{
		{"none paused", func(*pauseEnv) {}, false, []string{"spec", "solo", "boss"}, 0, "Pause 3 agents of"},
		{"all paused", func(p *pauseEnv) { p.pauseOf(p.T, "boss", "spec", "solo") }, true, []string{"boss", "spec", "solo"}, 0, "Bring back 3 agents of"},
		{"mixed", func(p *pauseEnv) { p.pauseOf(p.T, "spec") }, false, []string{"solo", "boss"}, 1,
			"1 agent paused already stays paused: this pauses the rest. Once all are paused, w on the heading brings them all back."},
		{"the lead running, its team paused", func(p *pauseEnv) { p.pauseOf(p.T, "spec", "solo") }, false, []string{"boss"}, 2, "2 agents paused already stay paused"},
		{"only the lead paused, its team held by a close", func(p *pauseEnv) {
			p.pauseOf(p.T, "boss")
			claim(p, "spec", "solo")
		}, true, []string{"boss"}, 0, "being closed in another window"},
		{"an agent Arbor has no record of runs beside paused ones", func(p *pauseEnv) {
			p.pauseOf(p.T, "boss", "spec")
			p.node("solo").Outside = true
		}, true, []string{"boss", "spec"}, 0, "solo: it is running, and Arbor has no record of it"},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := newPauseEnv(t)
			p.T = t
			c.set(p)
			p.onHeading()
			b := p.m.pauseAll
			if b == nil {
				t.Fatalf("no pane; notice %q", p.m.notice)
			}
			var items []string
			for _, it := range b.items {
				items = append(items, it.name)
			}
			if b.resume != c.resume || strings.Join(items, " ") != strings.Join(c.items, " ") || b.already != c.already {
				t.Errorf("resume %v items %v already %d, want %v %v %d", b.resume, items, b.already, c.resume, c.items, c.already)
			}
			if text := strings.Join(strings.Fields(p.m.pauseAllText(120, 40)), " "); !strings.Contains(text, c.text) {
				t.Errorf("pane lacks %q:\n%s", c.text, text)
			}
		})
	}
}

// An agent another computer runs, Recent and Other: w on those headings is
// refused, with words that cover both meanings.
func TestWOnAHeadingRefusalsSayBothMeanings(t *testing.T) {
	remote := agentsview.Row{Head: true, Remote: &agentsview.RemoteRef{Machine: "framework"}}
	if why := pauseHeadingRefusal(remote); !strings.Contains(why, "pauses or brings back") || !strings.Contains(why, "framework") {
		t.Errorf("remote heading: %q", why)
	}
	if why := pauseHeadingRefusal(agentsview.Row{Head: true, ProjectID: agentsview.RecentKey}); !strings.Contains(why, "pause or bring back") {
		t.Errorf("Recent heading: %q", why)
	}
}

// Agents of another project, and ones Arbor did not start, on the real
// desk: a heading with a paused agent, one a restart stopped and one Arbor
// did not start offers to bring back the paused one only, and names the
// others with the reason.
func TestResumeOnAHeadingWithAgentsArborDidNotStart(t *testing.T) {
	e := ownScene(t)
	outsideInB(t, e)
	savedTree(t, e.ws, e.b, func(tm *tree.Manager) { // beta-tmux was paused: its record says so, and its process is gone
		for _, n := range tm.State().Nodes {
			if n != nil && n.ClaudeName == "beta-tmux" {
				n.Paused, n.ResumeID = true, "sess-beta"
			}
		}
	})
	e.listing(working("a0000001", "alpha", e.a.Path),
		fakeSession{ID: "ag000077", Name: "out-agent", Cwd: e.b.Path, State: "idle", Status: "idle", PID: 7300, SessionID: "sess-out"})
	e.poll(t)
	e.poll(t)
	e.m.agents.PointAgentsAt("head:" + e.b.ID)
	pressCmd(e.m, "w")
	b := e.m.pauseAll
	if b == nil || !b.resume || len(b.items) != 1 || b.items[0].name != "beta-tmux" {
		t.Fatalf("want the resume of beta-tmux alone: %+v notice %q", b, e.m.notice)
	}
	text := e.m.pauseAllText(120, 40)
	for _, want := range []string{"out-agent: Arbor did not start it", "bravo: a restart stopped it"} {
		if !strings.Contains(text, want) {
			t.Errorf("pane lacks %q:\n%s", want, text)
		}
	}
	if e.m.tv.StopPending() {
		t.Error("w on the heading opened the stronger question")
	}
}

// One agent that can't be brought back never stops the others: one refused
// at its start, one whose resume failed after it started. The last notice
// and the log name both, with w's own reason.
func TestResumeFailureInTheMiddleDoesNotStopTheOthers(t *testing.T) {
	r := newResumeEnv(t)
	r.fail["spec"] = "Arbor did not save this agent's session id when it was paused, so it can't resume it"
	r.late["solo"] = "tmux said no"
	r.pauseOf(t, "boss", "spec", "solo")
	r.onHeading()
	r.runAll(t)
	if len(r.resumed) != 3 {
		t.Fatalf("resumed %v, want all three tried", r.resumed)
	}
	if r.node("boss").Paused || !r.node("spec").Paused || !r.node("solo").Paused {
		t.Errorf("paused: boss %v spec %v solo %v", r.node("boss").Paused, r.node("spec").Paused, r.node("solo").Paused)
	}
	all := r.m.notice + "\n" + closeLogText(r.m)
	for _, want := range []string{"Brought back 1 of 3 agents of", "spec: Arbor did not save this agent's session id", "solo: tmux said no"} {
		if !strings.Contains(all, want) {
			t.Errorf("notice and log lack %q:\n%s", want, all)
		}
	}
	if strings.Contains(all, "It stays paused") {
		t.Errorf("w's own tail is repeated:\n%s", all)
	}
}

// Esc while the run goes: the resume under way finishes, nothing more
// starts, and the notice counts the ones never started.
func TestResumeOnAHeadingEscStopsTheRun(t *testing.T) {
	r := newResumeEnv(t)
	r.pauseOf(t, "boss", "spec", "solo")
	r.onHeading()
	pressCmd(r.m, "y")
	if r.m.pauseAll == nil || r.m.pauseAll.cur == nil {
		t.Fatalf("nothing under way: %q", r.m.notice)
	}
	pressCmd(r.m, "esc")
	if !strings.HasPrefix(r.m.notice, "Stopping bringing back") {
		t.Errorf("Esc said %q", r.m.notice)
	}
	for i := 0; i < 5 && r.m.pauseAll != nil; i++ {
		r.tick()
	}
	if len(r.resumed) != 1 || r.m.pauseAll != nil || r.m.notice != "Brought back 1 of 3 agents of "+r.m.nameOfProject(r.a.ID)+"; stopped, not started: spec, solo" {
		t.Errorf("resumed %v run %v notice %q", r.resumed, r.m.pauseAll != nil, r.m.notice)
	}
	if !r.node("spec").Paused || !r.node("solo").Paused {
		t.Error("an agent not started was brought back")
	}
}

// q while the run goes asks first, about bringing back; y quits and the log
// names the ones not started.
func TestResumeOnAHeadingQAsksFirst(t *testing.T) {
	r := newResumeEnv(t)
	r.pauseOf(t, "boss", "spec", "solo")
	r.onHeading()
	pressCmd(r.m, "y")
	if isQuit(pressCmd(r.m, "q")) || !r.m.quitAsk || !strings.Contains(r.m.quitQuestion(), "Bringing back") {
		t.Fatalf("q did not ask: ask %v question %q", r.m.quitAsk, r.m.quitQuestion())
	}
	if !isQuit(pressCmd(r.m, "y")) {
		t.Fatalf("y did not quit: %q", r.m.notice)
	}
	if log := closeLogText(r.m); !strings.Contains(log, "Arbor quit during bringing back") || !strings.Contains(log, "not started: ") {
		t.Errorf("log:\n%s", log)
	}
}

// n, Esc or any other key in the pane brings nothing back.
func TestResumeOnAHeadingCancelled(t *testing.T) {
	for _, key := range []string{"n", "esc", "x"} {
		r := newResumeEnv(t)
		r.pauseOf(t, "boss", "spec", "solo")
		r.onHeading()
		pressCmd(r.m, key)
		r.tick()
		if r.m.pauseAll != nil || len(r.resumed) != 0 || r.m.notice != "Nothing was brought back" {
			t.Errorf("%s: run %v resumed %v notice %q", key, r.m.pauseAll != nil, r.resumed, r.m.notice)
		}
	}
}

// A resume that never answers is given up after resumeStepLimit, and the
// run goes on and ends.
func TestResumeOnAHeadingGivesUpOnAResumeThatNeverEnds(t *testing.T) {
	r := newResumeEnv(t)
	inner := resumeAllOne
	resumeAllOne = func(m *Model, row agentsview.Row) (tea.Cmd, string) {
		if row.Name == "boss" { // never answers: its record stays paused, no notice
			r.resumed = append(r.resumed, "boss (hung)")
			return nil, ""
		}
		return inner(m, row)
	}
	r.pauseOf(t, "boss", "spec", "solo")
	r.onHeading()
	pressCmd(r.m, "y")
	r.tick()
	if b := r.m.pauseAll; b == nil || b.cur == nil || b.cur.name != "boss" {
		t.Fatalf("boss is not under way: %q", r.m.notice)
	}
	for i := 0; i < 10 && r.m.pauseAll != nil; i++ {
		r.clock.jump(resumeStepLimit + time.Second)
		r.tick()
	}
	if r.m.pauseAll != nil || !strings.Contains(closeLogText(r.m), "boss: its resume did not finish") || r.node("spec").Paused {
		t.Errorf("run %v notice %q log:\n%s", r.m.pauseAll != nil, r.m.notice, closeLogText(r.m))
	}
}

// Each agent is looked at again right before its turn: one brought back
// meanwhile (another window's w) is not started a second time and counts as
// back (by another window), and one a restart stopped meanwhile is left
// alone and named with the reason.
func TestResumeOnAHeadingLooksAgainBeforeEach(t *testing.T) {
	r := newResumeEnv(t)
	r.pauseOf(t, "boss", "spec", "solo")
	r.onHeading()
	if r.m.pauseAll == nil || len(r.m.pauseAll.items) != 3 {
		t.Fatalf("no pane of three: %q", r.m.notice)
	}
	r.node("spec").Paused = false // another window brought spec back; it runs again
	r.list(map[string]string{"boss": "gone", "solo": "gone"})
	r.poll(t)
	r.node("solo").StoppedByRestart = true
	r.runAll(t)
	if strings.Join(r.resumed, " ") != "boss" {
		t.Fatalf("resumed %v, want boss only", r.resumed)
	}
	all := r.m.notice + "\n" + closeLogText(r.m)
	for _, want := range []string{"Brought back 2 of 3 agents of", "(1 of them by another window)", "solo: a restart stopped it"} {
		if !strings.Contains(all, want) {
			t.Errorf("notice and log lack %q:\n%s", want, all)
		}
	}
}

// The guard right before each resume, through the real resumeAllOne: an
// agent that changed between the run's last look and its turn is refused
// with the reason, and w's other meanings never run on it (a restore of an
// agent a restart stopped, the stronger stop question of one Arbor did not
// start). Without the look in resumeAllOneReal, PauseOrResume would do them.
func TestResumeOnAHeadingLooksOnceMoreRightBeforeEach(t *testing.T) {
	for _, c := range []struct {
		name, why string
		set       func(p *pauseEnv)
	}{
		{"a restart stopped it meanwhile", "boss: a restart stopped it", func(p *pauseEnv) { p.node("boss").StoppedByRestart = true }},
		{"it is an agent Arbor did not start now", "boss: Arbor did not start it", func(p *pauseEnv) { p.node("boss").Outside = true }},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := newPauseEnv(t)
			p.T = t
			was := pauseAllBeforeOne
			pauseAllBeforeOne = func(m *Model, row agentsview.Row) {
				if row.Name == "boss" {
					c.set(p)
				}
			}
			t.Cleanup(func() { pauseAllBeforeOne = was })
			p.pauseOf(t, "boss", "spec", "solo")
			p.onHeading()
			if p.m.pauseAll == nil || !p.m.pauseAll.resume {
				t.Fatalf("no resume pane: %q", p.m.notice)
			}
			pauseFlow(p.m, pressCmd(p.m, "y"))
			if p.m.tv.StopPending() || p.m.tv.RestorePending() || (p.m.pauseAll != nil && p.m.pauseAll.cur != nil && p.m.pauseAll.cur.name == "boss") {
				t.Fatalf("w's other meaning ran on boss: notice %q", p.m.notice)
			}
			for i := 0; i < 10 && p.m.pauseAll != nil; i++ {
				_, cmd := p.m.Update(pauseTick{})
				pauseFlow(p.m, cmd)
			}
			if !strings.Contains(closeLogText(p.m), c.why) {
				t.Errorf("the log does not name boss with %q:\n%s", c.why, closeLogText(p.m))
			}
		})
	}
}

// Without the stand-in, each agent goes through w on its paused row: what
// the run leaves for solo is what a single w on solo's row leaves.
func TestResumeOnAHeadingResumesAsASingleW(t *testing.T) {
	p := newPauseEnv(t)
	p.T = t
	p.pauseOf(t, "boss", "spec", "solo")
	selectAgent(t, p.m, "solo")
	pauseFlow(p.m, pressCmd(p.m, "w"))
	single := p.m.notice
	soloPaused := p.node("solo").Paused

	p = newPauseEnv(t)
	p.T = t
	p.pauseOf(t, "boss", "spec", "solo")
	p.onHeading()
	if p.m.pauseAll == nil || !p.m.pauseAll.resume {
		t.Fatalf("no resume pane: %q", p.m.notice)
	}
	pauseFlow(p.m, pressCmd(p.m, "y"))
	for i := 0; i < 20 && p.m.pauseAll != nil; i++ {
		_, c := p.m.Update(pauseTick{})
		pauseFlow(p.m, c)
	}
	if p.m.pauseAll != nil {
		t.Fatalf("the run did not end: %q", p.m.notice)
	}
	t.Logf("single w: %q; the run: %q", single, p.m.notice)
	if got := p.node("solo").Paused; got != soloPaused {
		t.Errorf("solo paused %v after the run, %v after a single w", got, soloPaused)
	}
	if soloPaused {
		if want := resumeNotBackWhy(single, "solo"); !strings.Contains(closeLogText(p.m), "solo: "+want) {
			t.Errorf("the run's reason for solo is not w's %q:\n%s", want, closeLogText(p.m))
		}
	}
}

func TestResumeNotBackWhy(t *testing.T) {
	for in, want := range map[string]string{
		"Not resumed: solo: tmux said no. It stays paused":                                 "tmux said no",
		"Not resumed: solo: boom. The worktree folder was put back at /x. It stays paused": "boom. The worktree folder was put back at /x",
		"Not resumed: solo-x: gone. It stays stopped":                                      "gone",
		"Resuming solo...": "it did not come back",
		"":                 "it did not come back",
		"Arbor did not save this agent's session id when it was paused, so it can't resume it": "Arbor did not save this agent's session id when it was paused, so it can't resume it",
	} {
		if got := resumeNotBackWhy(in, "solo"); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}
