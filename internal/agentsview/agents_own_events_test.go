package agentsview

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

const (
	eventsPane     = 100
	eventsReporter = 102
)

func eventsClock() time.Time { return time.UnixMilli(1000) }

func eventLines(pid int, events ...string) string {
	text := fmt.Sprintf("{\"v\":1,\"pid\":%d,\"at\":1,\"event\":\"begin\"}\n", pid)
	for _, e := range events {
		f := strings.Fields(e + " ")
		text += fmt.Sprintf("{\"v\":1,\"pid\":%d,\"at\":2,\"event\":%q,\"session\":%q", pid, f[0], f[1])
		if len(f) > 2 {
			text += fmt.Sprintf(",\"id\":%q", f[2])
		}
		text += "}\n"
	}
	return text
}

func eventsDesk(fail bool) *tmuxdesk.Desk {
	desk := tmuxdesk.New()
	desk.ReadProcessTable = func(context.Context) (map[int]int, error) {
		if fail {
			return nil, errors.New("ps failed")
		}
		return map[int]int{eventsPane: 1, 101: eventsPane, eventsReporter: 101, 300: 1}, nil
	}
	return desk
}

func putEvents(t *testing.T, ws *workspace.Workspace, name, text string) {
	t.Helper()
	path := ws.OwnEventsPath(name)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func reportingRuntime(t *testing.T) string {
	t.Helper()
	for _, k := range programs.All() {
		if k.Reporter().Set() {
			return k.Runtime
		}
	}
	t.Fatal("no program reports its own events")
	return ""
}

func TestThePollTakesAnAgentsOwnEventsBeforeItsScreen(t *testing.T) {
	const own, other = "ses_own", "ses_other"
	for _, c := range []struct {
		name       string
		file       string
		screen     CodexState
		failed     bool
		shownFrom  string
		shown      string
		unreported bool
		psFails    bool
		state      CodexState
		wantFailed bool
		told       bool
	}{
		{name: "it works", file: eventLines(eventsReporter, "started "+own), screen: CodexIdle, state: CodexWorking, told: true},
		{name: "it asks", file: eventLines(eventsReporter, "started "+own, "asked "+own+" per_1"), screen: CodexWorking, state: CodexNeedsYou, told: true},
		{name: "it was answered", file: eventLines(eventsReporter, "started "+own, "asked "+own+" per_1", "answered "+own+" per_1"), screen: CodexNeedsYou, state: CodexWorking, told: true},
		{name: "it finished", file: eventLines(eventsReporter, "started "+own, "finished "+own), screen: CodexWorking, state: CodexIdle, told: true},
		{name: "it failed", file: eventLines(eventsReporter, "started "+own, "failed "+own), screen: CodexWorking, state: CodexIdle, wantFailed: true, told: true},
		{name: "it was stopped", file: eventLines(eventsReporter, "started "+own, "stopped "+own), screen: CodexIdle, failed: true, state: CodexIdle, told: true},
		{name: "no file, as with an agent of an older Arbor", screen: CodexWorking, state: CodexWorking},
		{name: "no file, a failure on screen", screen: CodexIdle, failed: true, state: CodexIdle, wantFailed: true},
		{name: "resumed with nothing said yet", file: eventLines(eventsReporter), screen: CodexIdle, state: CodexIdle},
		{name: "its process is gone", file: eventLines(999, "started "+own), screen: CodexIdle, state: CodexIdle},
		{name: "another agent's process", file: eventLines(300, "started "+own), screen: CodexIdle, state: CodexIdle},
		{name: "the processes can't be read", file: eventLines(eventsReporter, "started "+own), psFails: true, screen: CodexIdle, state: CodexIdle},
		{name: "a damaged file", file: eventLines(eventsReporter, "started "+own) + "rubbish\n", screen: CodexIdle, state: CodexIdle},
		{name: "another session's event", file: eventLines(eventsReporter, "started "+other), screen: CodexIdle, state: CodexIdle},
		{name: "its pane moved to that session", file: eventLines(eventsReporter, "started "+other), shownFrom: own, shown: other, screen: CodexIdle, state: CodexWorking, told: true},
		{name: "its pane shows a session nobody can name", file: eventLines(eventsReporter, "started "+own), shownFrom: own, screen: CodexIdle, state: CodexIdle},
		{name: "a box it never reports", file: eventLines(eventsReporter, "started "+own, "failed "+own), unreported: true, screen: CodexNeedsYou, state: CodexNeedsYou},
	} {
		t.Run(c.name, func(t *testing.T) {
			ws := workspace.Open(t.TempDir())
			if c.file != "" {
				putEvents(t, ws, "a", c.file)
			}
			question := tmuxdesk.Question{About: "Run it?"}
			was := CodexPane{Name: "a", Runtime: reportingRuntime(t), PaneID: "%1", proc: eventsPane, State: c.screen, Failed: c.failed, NotIdle: "why", Asks: "asks", Question: question, Unread: true, shownFrom: c.shownFrom, shown: c.shown, unreported: c.unreported}
			panes := []CodexPane{was}
			takeOwnEvents(context.Background(), eventsDesk(c.psFails), ws, panes, func(string) string { return own }, eventsClock)
			got := panes[0]
			if got.State != c.state || got.Failed != c.wantFailed || got.told != c.told {
				t.Errorf("state %q failed %v told %v, want %q %v %v", got.State, got.Failed, got.told, c.state, c.wantFailed, c.told)
			}
			if got.NotIdle != was.NotIdle || got.Asks != was.Asks || got.Question != question || got.Unread != was.Unread {
				t.Errorf("an event changed what the screen says before typing: %+v", got)
			}
		})
	}
}

func TestOnlyAProgramWithAReporterIsReadFromItsEvents(t *testing.T) {
	ws := workspace.Open(t.TempDir())
	putEvents(t, ws, "a", eventLines(eventsReporter, "started ses_own"))
	for _, k := range programs.All() {
		panes := []CodexPane{{Name: "a", Runtime: k.Runtime, proc: eventsPane, State: CodexIdle}}
		takeOwnEvents(context.Background(), eventsDesk(false), ws, panes, func(string) string { return "ses_own" }, eventsClock)
		if panes[0].told != k.Reporter().Set() {
			t.Errorf("%s: told %v", k.Name, panes[0].told)
		}
	}
}

func eventKinds(m *State, panes ...CodexPane) []common.EventKind {
	m.agents.OpenCodePanes = panes
	var kinds []common.EventKind
	for _, ev := range m.screenEvents() {
		kinds = append(kinds, ev.Kind)
	}
	return kinds
}

func TestAReportedFinishIsSaidAtOnceAndAReadOneAfterTwoPolls(t *testing.T) {
	pane := func(state CodexState, change func(*CodexPane)) CodexPane {
		p := ocPane(state)
		if change != nil {
			change(&p)
		}
		return p
	}
	told := func(p *CodexPane) { p.told = true }
	failed := func(p *CodexPane) { p.told, p.Failed = true, true }
	for name, c := range map[string]struct {
		polls []CodexPane
		want  string
	}{
		"reported":           {[]CodexPane{pane(CodexWorking, told), pane(CodexIdle, told)}, "[] [" + fmt.Sprint(common.EventFinished) + "]"},
		"reported as failed": {[]CodexPane{pane(CodexWorking, told), pane(CodexIdle, failed)}, "[] [" + fmt.Sprint(common.EventFailed) + "]"},
		"reported question":  {[]CodexPane{pane(CodexWorking, told), pane(CodexNeedsYou, told)}, "[] [" + fmt.Sprint(common.EventNeedsYou) + "]"},
		"read":               {[]CodexPane{pane(CodexWorking, nil), pane(CodexIdle, nil), pane(CodexIdle, nil)}, "[] [] [" + fmt.Sprint(common.EventFinished) + "]"},
	} {
		m, _, _, _ := newState(t)
		var got []string
		for _, p := range c.polls {
			got = append(got, fmt.Sprint(eventKinds(m, p)))
		}
		if strings.Join(got, " ") != c.want {
			t.Errorf("%s: events %s, want %s", name, strings.Join(got, " "), c.want)
		}
	}
}

func TestAReportedStateStandsThroughAResizeAndAnUnreadScreen(t *testing.T) {
	was := ocPane(CodexWorking)
	was.Size, was.told = "80x24", true
	now := ocPane(CodexIdle)
	now.Size, now.told, now.Unread = "120x40", true, true
	panes := []CodexPane{now}
	steadyThroughResize([]CodexPane{was}, panes)
	if panes[0].State != CodexIdle || panes[0].kept {
		t.Errorf("state %q kept %v", panes[0].State, panes[0].kept)
	}
	if got := paneTurnRead(panes[0]); got != turnIdle {
		t.Errorf("turn read %v", got)
	}
}

func TestAnAgentWhoseHelperWorksIsNotFinished(t *testing.T) {
	const own, helper = "ses_own", "ses_helper"
	for name, c := range map[string]struct {
		then []string
		want string
	}{
		"it goes on with what the helper found": {[]string{"started " + own, "finished " + own}, "[] [] [] [] [" + fmt.Sprint(common.EventFinished) + "]"},
		"nothing comes after the helper":        {[]string{"", ""}, "[] [] [] [" + fmt.Sprint(common.EventFinished) + "] []"},
	} {
		m, _, _, _ := newState(t)
		ws := workspace.Open(t.TempDir())
		file := eventLines(eventsReporter, "started "+own) + fmt.Sprintf("{\"v\":1,\"pid\":%d,\"at\":2,\"event\":\"made\",\"session\":%q,\"parent\":%q}\n", eventsReporter, helper, own)
		line := func(events ...string) string {
			_, rest, _ := strings.Cut(eventLines(eventsReporter, events...), "\n")
			return rest
		}
		steps := []string{"", line("started "+helper, "finished "+own), line("finished " + helper)}
		for _, e := range c.then {
			if e != "" {
				e = line(e)
			}
			steps = append(steps, e)
		}
		var got []string
		for _, step := range steps {
			file += step
			putEvents(t, ws, "oc", file)
			p := ocPane(CodexIdle)
			p.proc = eventsPane
			panes := []CodexPane{p}
			takeOwnEvents(context.Background(), eventsDesk(false), ws, panes, func(string) string { return own }, eventsClock)
			got = append(got, fmt.Sprint(eventKinds(m, panes...)))
		}
		if strings.Join(got, " ") != c.want {
			t.Errorf("%s: events %s, want %s", name, strings.Join(got, " "), c.want)
		}
	}
}
