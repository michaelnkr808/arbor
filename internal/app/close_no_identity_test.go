package app

import (
	"strconv"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func TestAProjectCloseEndsWithWhoCameBackWithoutAnIdentity(t *testing.T) {
	eachClosingProgram(t, func(t *testing.T, k programs.Kind) {
		c := handedOn(t, k)
		c.runsAs(t, "talks")
		m := c.m
		now := time.Now()
		m.one.now = func() time.Time { return now }
		m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
		m.agents.PointAgentsAt("head:" + c.a.ID)
		colon(m, "close")
		if m.closeAll == nil {
			t.Fatalf("no question: %q", m.notice)
		}
		closeStep(m, pressCmd(m, "y"))
		for _, it := range m.closeAll.items {
			if it.name != c.name && !strings.HasSuffix(it.name, c.name) {
				it.run, it.done, it.closed = &closeState{}, true, true
				continue
			}
			it.run.phase = closeStarting
			m.closeStarted(it.run, closeStartedMsg{token: it.run.token, project: c.a.ID, id: "new", codex: &agentsview.CodexFresh{}, agy: &agentsview.AntigravityFresh{},
				st: tmuxdesk.Started{Name: c.node(t).Process.TmuxSession, Pane: "%9", PID: 900, SessionID: "new"}})
		}
		if m.closeAll != nil {
			m.closeAllFinish()
		}
		row := ""
		for _, l := range m.home.closeSaid.bare {
			if strings.HasSuffix(l.name, c.name) {
				row = l.name
			}
		}
		want := row + ": its talks identity can't be brought back; :close " + row + ", then i, gives it one"
		pane := strings.Join(strings.Fields(ansi.Strip(m.closeEndText(48, 20))), " ")
		if row == "" || !strings.Contains(pane, "Started without an identity: ") || !strings.Contains(pane, want) || !strings.Contains(flatView(m), "Started without an identity:") {
			t.Fatalf("the pane at its end: %q\n%s", pane, ansi.Strip(m.View()))
		}
		for range 2 {
			now = now.Add(closeSaidStays + time.Second)
			pressCmd(m, "j")
			if line := bottomLine(m); !strings.Contains(line, want) {
				t.Fatalf("the list no longer says it: %q", line)
			}
		}
		m.openOverlay(ovHome)
		if home := flatView(m); !strings.Contains(home, row+" (its talks identity can't be brought back)") || !strings.Contains(home, "What to do: :close ") {
			t.Errorf("Home:\n%s", ansi.Strip(m.View()))
		}
		m.closeMarkClosed(&closeState{projectID: c.a.ID, name: row})
		if home := flatView(m); strings.Contains(home, "its talks identity") {
			t.Errorf("Home once it was closed again:\n%s", ansi.Strip(m.View()))
		}
	})
}

func TestHomeSaysAMissingIdentityWhileTheCloseIsStillTheLastNotice(t *testing.T) {
	m := newCloseEnv(t).m
	m.closeSay("Closed 1 of 1 agent of demo", "")
	s := &m.home.closeSaid
	s.projectID, s.project, s.bare = m.project.ID, "demo", []closeLeft{closeBareOf("lit", "talks")}
	if said := strings.Join(m.closeSaidHome(), " "); !strings.Contains(said, "lit (its talks identity can't be brought back)") || !strings.Contains(said, ":close lit, then i, gives it one") {
		t.Errorf("Home: %q", said)
	}
	if m.owedNow() == "" {
		t.Error("Arbor would start again over it")
	}
}

func manyNames(n int) []string {
	return strings.Fields("literature experiment presentations planning review writing figures data notes statistics")[:n]
}

func TestHomeNamesEveryAgentWithoutAnIdentityOfManyWithTheSame(t *testing.T) {
	m := newCloseEnv(t).m
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	s := &m.home.closeSaid
	s.projectID, s.project = m.project.ID, "demo-lab"
	for _, n := range manyNames(6) {
		s.bare = append(s.bare, closeBareOf("demo-"+n, "Reader"))
	}
	m.openOverlay(ovHome)
	home := flatView(m)
	for _, l := range s.bare {
		if !strings.Contains(strings.ReplaceAll(home, "- ", "-"), l.name) {
			t.Errorf("Home does not name %s:\n%s", l.name, ansi.Strip(m.View()))
		}
	}
}

func TestHomeShowsManyAgentsPageByPageAndKeepsThemUntilAllWereShown(t *testing.T) {
	for _, without := range []bool{true, false} {
		m := newCloseEnv(t).m
		now := time.Now()
		m.one.now = func() time.Time { return now }
		m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
		var all []closeLeft
		for _, n := range manyNames(10) {
			if name := "demo-" + n; without {
				all = append(all, closeBareOf(name, n+" reader"))
			} else {
				all = append(all, closeLeftOf(name, "it is in the "+n+" view, which Arbor can't read", false))
			}
		}
		m.closeSay("", closeLeftHome("demo-lab", all))
		s := &m.home.closeSaid
		if s.projectID, s.project, s.left = m.project.ID, "demo-lab", all; without {
			s.leftOut, s.left, s.bare = "", nil, all
		}
		now = now.Add(closeSaidStays + time.Second)
		m.openOverlay(ovHome)
		seen := map[string]bool{}
		for page := 1; ; page++ {
			home := strings.ReplaceAll(flatView(m), "- ", "-")
			for _, l := range all {
				seen[l.name] = seen[l.name] || strings.Contains(home, l.name+" (")
			}
			left := len(all) - len(seenOnly(seen))
			if left == 0 {
				break
			}
			if want := "and " + strconv.Itoa(left) + " more: a key shows them"; page > len(all) || !strings.Contains(home, want) {
				t.Fatalf("without %v, page %d lacks %q:\n%s", without, page, want, ansi.Strip(m.View()))
			}
			if page == 1 {
				pressCmd(m, "esc")
				m.openOverlay(ovHome)
				continue
			}
			pressCmd(m, "j")
		}
		if pressCmd(m, "j"); strings.Contains(flatView(m), "demo-lab") {
			t.Errorf("without %v: once all were shown it stays:\n%s", without, ansi.Strip(m.View()))
		}
	}
}

func seenOnly(seen map[string]bool) []string {
	var names []string
	for name, is := range seen {
		if is {
			names = append(names, name)
		}
	}
	return names
}

func TestHomeKeepsWhoTheLastLineDidNotName(t *testing.T) {
	m := newCloseEnv(t).m
	now := time.Now()
	m.one.now = func() time.Time { return now }
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	left := []closeLeft{closeLeftOf("lit", "waiting for you", false)}
	m.closeSay("Closed 1 of 2 agents of demo-lab (why: the log)", closeLeftHome("demo-lab", left))
	s := &m.home.closeSaid
	s.projectID, s.project, s.left = m.project.ID, "demo-lab", left
	m.notice = ""
	m.openOverlay(ovHome)
	flatView(m)
	now = now.Add(closeSaidStays + time.Second)
	pressCmd(m, "j")
	if home := flatView(m); !strings.Contains(home, "lit (waiting for you)") {
		t.Errorf("Home no longer says it:\n%s", ansi.Strip(m.View()))
	}
}
