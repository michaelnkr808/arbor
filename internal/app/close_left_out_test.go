package app

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/autopilot"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func flatView(m *Model) string {
	return strings.Join(strings.Fields(ansi.Strip(m.View())), " ")
}

func TestAProjectCloseKeepsSayingWhoWasLeftOutAndWhatToDo(t *testing.T) {
	eachClosingProgram(t, func(t *testing.T, k programs.Kind) {
		h := handedOn(t, k)
		m := h.m
		now := time.Now()
		m.one.now = func() time.Time { return now }
		m.leadSendFn = func(context.Context, autopilot.Target, string) error { return errInputNotEmpty }
		m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
		m.agents.PointAgentsAt("head:" + h.a.ID)
		colon(m, "close")
		if m.closeAll == nil {
			t.Fatalf("no pane: %q", m.notice)
		}
		closeStep(m, pressCmd(m, "y"))
		if m.closeAll != nil {
			t.Fatalf("not over: %q", m.notice)
		}
		row := ""
		for _, l := range m.home.closeSaid.left {
			if strings.HasSuffix(l.name, h.name) {
				row = l.name
			}
		}
		want := row + ": its box has unsent text; send or clear it, then :close " + row
		pane := strings.Join(strings.Fields(ansi.Strip(m.closeEndText(48, 20))), " ")
		if row == "" || !strings.Contains(pane, want) || !strings.Contains(flatView(m), "Not closed:") {
			t.Fatalf("the pane at its end: %q\n%s", pane, ansi.Strip(m.View()))
		}
		for range 3 {
			now = now.Add(closeSaidStays + time.Second)
			pressCmd(m, "j")
			h.poll(t)
			if line := bottomLine(m); !strings.Contains(line, want) {
				t.Fatalf("the list no longer says it: %q", line)
			}
		}
		m.openOverlay(ovHome)
		if home := flatView(m); !strings.Contains(home, row+" (its input box has text in it") || !strings.Contains(home, "What to do: send or clear it, then :close ") {
			t.Errorf("Home:\n%s", ansi.Strip(m.View()))
		}
		pressCmd(m, "j")
		if home := flatView(m); strings.Contains(home, "send or clear it") {
			t.Errorf("Home after a key:\n%s", ansi.Strip(m.View()))
		}
		m.closeOverlay()
		if line := bottomLine(m); strings.Contains(line, "Not closed") {
			t.Errorf("the list after it was read: %q", line)
		}
	})
}

func TestWhoWasLeftOutIsAllThereBesideAnAgentAndGoesAsEachIsClosed(t *testing.T) {
	r := newCloseEnv(t)
	m := r.m
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	r.set(t, "solo", "needs-you")
	r.send.fail = errInputNotEmpty
	m.agents.PointAgentsAt("head:" + r.a.ID)
	colon(m, "close")
	closeStep(m, pressCmd(m, "y"))
	if m.closeAll != nil {
		t.Fatalf("not over: %q", m.notice)
	}
	left := []string{"solo: waiting for you; answer it, then :close solo", "spec: its box has unsent text; send or clear it, then :close spec", "boss: its box has unsent text; send or clear it, then :close boss"}
	beside := &fakeShown{origins: map[string]string{"%400": "arbor-live-one"}}
	m.agents.UseLiveSidebar(beside)
	if !m.agents.IsShown() {
		t.Fatal("no agent is shown beside Arbor")
	}
	for _, step := range []string{"right after it", "later"} {
		line := bottomLine(m)
		for _, want := range left {
			if !strings.Contains(line, want) {
				t.Errorf("%s the list lacks %q: %q", step, want, line)
			}
		}
		r.clock.jump(closeSaidStays + time.Second)
		pressCmd(m, "j")
	}
	beside.origins = nil
	m.closeMarkClosed(&closeState{projectID: r.a.ID, name: "solo"})
	if line := bottomLine(m); strings.Contains(line, "solo:") || !strings.Contains(line, left[1]) || !strings.Contains(line, left[2]) {
		t.Errorf("after solo was closed: %q", line)
	}
	m.closeMarkClosed(&closeState{projectID: r.a.ID, name: "spec"})
	m.closeMarkClosed(&closeState{projectID: r.a.ID, name: "boss"})
	if line := bottomLine(m); strings.Contains(line, "Not closed") {
		t.Errorf("after the others were closed: %q", line)
	}
}

func TestManyLeftOutAreAllNamedInTheRoomThereIs(t *testing.T) {
	m := newCloseEnv(t).m
	var names []string
	s := &m.home.closeSaid
	s.projectID, s.project, s.head, s.line, s.leftOut = m.project.ID, "demo-lab", "Closed 0 of 9 agents of demo-lab", "x", "y"
	for _, n := range strings.Fields("literature experiment presentations planning review writing figures data notes") {
		names = append(names, "demo-"+n)
		s.left = append(s.left, closeLeftOf("demo-"+n, errInputNotEmpty.Error(), true))
	}
	for what, text := range map[string]string{"the pane": m.closeEndText(48, 20), "the line": strings.Join(s.leftLines(80, 4), "\n")} {
		flat := strings.ReplaceAll(strings.Join(strings.Fields(ansi.Strip(text)), " "), "- ", "-")
		if !strings.Contains(flat, strings.Join(names, ", ")) || strings.Contains(flat, "…") {
			t.Errorf("%s: %q", what, flat)
		}
	}
}

func TestACloseOfAGrokBuildAgentKeepsItsSkip(t *testing.T) {
	for _, skip := range []bool{true, false} {
		standInOnPath(t, "grok")
		real := closeStartGrok
		c := newGKCloseEnv(t)
		closeStartGrok = real
		agentNamed(c.m.tree, c.name).SkipPermissions = skip
		started := c.m.agents.Inner().Started[c.name]
		started.Skip = skip
		c.m.agents.Inner().Started[c.name] = started
		c.ask(t)
		c.show(t, gkScreen(t, "turn-thinking"))
		c.show(t, gkScreen(t, "turn-wrapup-answer"))
		c.show(t, gkScreen(t, "turn-wrapup-answer"))
		words := strings.Join(startWords(t, c.deskEnv), " ")
		if strings.Contains(words, "--always-approve") != skip || agentNamed(c.m.tree, c.name).SkipPermissions != skip {
			t.Errorf("skip %v on its record, started with %q", skip, words[:min(len(words), 900)])
		}
	}
}

func TestAGrokBuildAgentThatLostAFlagThatLimitsItStartsWithoutSkipAsTheQuestionSays(t *testing.T) {
	for _, gone := range []bool{true, false} {
		standInOnPath(t, "grok")
		real := closeStartGrok
		c := newGKCloseEnv(t)
		closeStartGrok = real
		n := agentNamed(c.m.tree, c.name)
		if n.SkipPermissions = true; gone {
			n.LaunchGone = "--disallowedTools"
		} else {
			n.LaunchLost = "--disallowedTools"
		}
		started := c.m.agents.Inner().Started[c.name]
		started.Skip = true
		c.m.agents.Inner().Started[c.name] = started
		c.ask(t)
		asked := c.m.closing.left.Words()
		c.show(t, gkScreen(t, "turn-thinking"))
		c.show(t, gkScreen(t, "turn-wrapup-answer"))
		c.show(t, gkScreen(t, "turn-wrapup-answer"))
		words := strings.Join(startWords(t, c.deskEnv), " ")
		if words == "" || strings.Contains(words, "--always-approve") || agentNamed(c.m.tree, c.name).SkipPermissions {
			t.Errorf("gone %v: skip %v on its record, started with %q", gone, agentNamed(c.m.tree, c.name).SkipPermissions, words[:min(len(words), 900)])
		}
		if !strings.Contains(asked, "without") || !strings.Contains(asked, "skip") {
			t.Errorf("gone %v: the question says %q", gone, asked)
		}
	}
}

func TestEachProgramsQuestionSaysThatItsSkipIsLeftOut(t *testing.T) {
	m := newCloseEnv(t).m
	for _, k := range programs.All() {
		if k.SkipFlag() == "" {
			continue
		}
		for what, n := range map[string]*tree.Node{
			"lost": {AgentRuntime: k.Runtime, SkipPermissions: true, LaunchLost: "--disallowedTools"},
			"gone": {AgentRuntime: k.Runtime, SkipPermissions: true, LaunchGone: "--disallowedTools"},
			"none": {AgentRuntime: k.Runtime, SkipPermissions: true},
		} {
			if left := m.closeLeftNow(&closeState{}, n, "lit", nil); left.Barred != (left.Words() != "") || left.Barred != (what != "none") {
				t.Errorf("%s, %s: starts without skip %v, the question says %q", k.Name, what, left.Barred, left.Words())
			}
		}
	}
}

func TestHomeSaysWhatToDoForEachReason(t *testing.T) {
	m := newCloseEnv(t).m
	s := &m.home.closeSaid
	s.left = []closeLeft{
		closeLeftOf("spec", agentsview.ElsewhereWhy(tmuxdesk.ErrAgentView), false),
		closeLeftOf("solo", errInputNotEmpty.Error(), true),
		closeLeftOf("lit", errInputNotEmpty.Error(), true),
	}
	said := strings.Join(s.todoLines(79, closeAllNoteRows), " ")
	for _, want := range []string{"spec: " + openIt, "solo, lit: send or clear it, then :close NAME"} {
		if !strings.Contains(said, want) {
			t.Errorf("Home lacks %q: %q", want, said)
		}
	}
	s.left = []closeLeft{closeLeftOf("spec", closeAtRestWhy("paused"), false)}
	if said := strings.Join(s.todoLines(79, closeAllNoteRows), " "); said != "What to do: w on its row brings it back, then :close closes it" {
		t.Errorf("a paused one: %q", said)
	}
}

func TestAReasonThatNeverSettlesSendsNobodyToCloseAgain(t *testing.T) {
	for why, again := range map[string]bool{
		"Arbor did not start it, so it can't start it again under the same name and identity": false,
		"it was started with its own --settings, which Arbor can't carry over":                false,
		"being closed in another window":                                                      true,
	} {
		l := closeLeftOf("lit", why, false)
		if said := l.words([]string{"lit"}); strings.Contains(said, ":close lit") != again || !strings.Contains(said, why) {
			t.Errorf("%q", said)
		}
	}
}
