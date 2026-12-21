package app

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func openCodePaneLine(session, dir string) string {
	return session + "\t%5\topencode\t" + dir + "\t1700000000\t/usr/bin/env -u A OPENCODE_CONFIG=/h/x.json /opt/bin/opencode --standalone"
}

func nodeOpenCodePaneLine(session, dir string) string {
	return session + "\t%5\tnode\t" + dir + "\t1700000000\t/usr/bin/env -u A \"/Users/x/Library/Application Support/arbor/bin/opencode\" --standalone"
}

func openCodeRecords(m *Model) []*tree.Node {
	var out []*tree.Node
	for _, n := range m.tree.State().Nodes {
		if n.AgentRuntime == "opencode" {
			out = append(out, n)
		}
	}
	return out
}

func openCodeEnv(t *testing.T) *deskEnv {
	e := newDeskEnv(t)
	e.setSessions("oc")
	e.setPanes(openCodePaneLine("oc", e.a.Path))
	e.listing()
	e.poll(t)
	goView(e.m, common.ViewAgents)
	e.m.agents.PointAgentsAt("opencode:oc")
	e.m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	_ = oneScreenText(e.m)
	return e
}

func TestEveryKeyOnARunningOpenCodeRowGivesTheTablesReason(t *testing.T) {
	for key, want := range map[string]string{
		"w": "Arbor doesn't know which OpenCode session it is in: it was started without a session id of Arbor's (an older Arbor started it), so Arbor will not guess one",
		"d": "Arbor didn't start this agent and can't tell which process it is, so it can't end it. Show it with Enter and quit it there",
		"b": "Arbor doesn't know which OpenCode session it is in: it was started without a session id of Arbor's (an older Arbor started it), so Arbor will not guess one",
		"u": "Only an agent with its own worktree can be folded",
	} {
		e := openCodeEnv(t)
		polled := len(e.tmuxCallsNamed(t, "capture-pane"))
		press(e.m, key)
		if e.m.notice != want {
			t.Errorf("%s: %q, want %q", key, e.m.notice, want)
		}
		for _, name := range []string{"kill-pane", "send-keys", "kill-session", "load-buffer", "paste-buffer"} {
			if got := e.tmuxCallsNamed(t, name); len(got) != 0 {
				t.Errorf("%s reached the pane: %q", key, got)
			}
		}
		if got := e.tmuxCallsNamed(t, "capture-pane"); len(got) != polled {
			t.Errorf("%s reached the pane: %q", key, got[polled:])
		}
	}
}

func TestRestartAndCloseOnAnOpenCodeRowGiveTheTablesReasons(t *testing.T) {
	for c, want := range map[string]string{
		"restart": "No agent can be restarted right now (1 agent skipped, for example oc: Arbor doesn't know which OpenCode session it is in: it was started without a session id of Arbor's (an older Arbor started it), so Arbor will not guess one)",
		"close":   "Not closed: oc: Arbor doesn't know which OpenCode session it is in: it was started without a session id of Arbor's (an older Arbor started it), so Arbor will not guess one",
	} {
		e := openCodeEnv(t)
		command(e.m, c)
		if e.m.notice != want {
			t.Errorf("%s: %q", c, e.m.notice)
		}
	}
}

func TestAnOpenCodeRecordFollowsItsPaneAndEndsWhenItIsGone(t *testing.T) {
	e := openCodeEnv(t)
	if got := rowNames(e.m); !contains(got, "oc | unknown") {
		t.Fatalf("rows %v", got)
	}
	for i := 0; i < 4; i++ {
		e.poll(t)
	}
	recs := openCodeRecords(e.m)
	if len(recs) != 1 || recs[0].ClaudeID != "oc" || recs[0].LiveKey != "opencode:oc" || recs[0].Status == tree.StatusKilled {
		t.Fatalf("records %+v", recs)
	}
	e.setPanes()
	e.setSessions()
	for i := 0; i < 8; i++ {
		e.poll(t)
	}
	for _, n := range openCodeRecords(e.m) {
		if n.Status != tree.StatusKilled {
			t.Errorf("a record whose pane is gone still runs: %+v", n)
		}
	}
	if got := rowNames(e.m); contains(got, "oc | unknown") {
		t.Errorf("rows %v", got)
	}
}

func TestAnOpenCodeAgentThatShowsAsNodeUnderAHomeWithASpaceKeepsItsRecord(t *testing.T) {
	e := newDeskEnv(t)
	e.setSessions("oc")
	e.setPanes(nodeOpenCodePaneLine("oc", e.a.Path))
	e.listing()
	for i := 0; i < 8; i++ {
		e.poll(t)
	}
	if got := rowNames(e.m); !contains(got, "oc | unknown") {
		t.Fatalf("rows %v", got)
	}
	recs := openCodeRecords(e.m)
	if len(recs) != 1 || recs[0].Status == tree.StatusKilled || recs[0].LiveKey != "opencode:oc" {
		t.Fatalf("records %+v", recs)
	}
	recs[0].Kept = true
	for i := 0; i < 8; i++ {
		e.poll(t)
	}
	if n := openCodeRecords(e.m)[0]; n.Status == tree.StatusKilled {
		t.Errorf("the record ended while its pane lives: %+v", n)
	}
}

func TestTheOneScreenShowsAnOpenCodeRowsWordStateAndWarning(t *testing.T) {
	e := openCodeEnv(t)
	screen := oneScreenText(e.m)
	line := ""
	for _, l := range strings.Split(screen, "\n") {
		if strings.Contains(l, " oc ") || strings.HasSuffix(strings.TrimSpace(l), " oc") {
			line = l
			break
		}
	}
	if !strings.Contains(line, "oc ▢") || !strings.Contains(line, "live") {
		t.Errorf("the row reads %q:\n%s", line, screen)
	}
	if !strings.Contains(strings.Join(strings.Fields(screen), " "), "OpenCode does not ask before it edits files or runs") {
		t.Errorf("no warning:\n%s", screen)
	}
}

func TestLeadOnAnOpenCodeRowSetsTheLead(t *testing.T) {
	e := openCodeEnv(t)
	command(e.m, "lead")
	if !strings.Contains(e.m.notice, "oc is now the lead") {
		t.Errorf("notice %q", e.m.notice)
	}
	if p, _, _ := e.m.ws.ProjectByID(e.a.ID); p.Lead != "oc" {
		t.Errorf("lead %q", p.Lead)
	}
}

func TestAnEndedOpenCodeRecordHasNoRow(t *testing.T) {
	e := openCodeEnv(t)
	recs := openCodeRecords(e.m)
	if len(recs) != 1 {
		t.Fatalf("records %+v", recs)
	}
	recs[0].Kept = true
	e.setPanes()
	e.setSessions()
	for i := 0; i < 8; i++ {
		e.poll(t)
	}
	n := openCodeRecords(e.m)[0]
	if n.Status != tree.StatusKilled {
		t.Fatalf("the record still runs: %+v", n)
	}
	for _, r := range rowNames(e.m) {
		if strings.Contains(r, "oc") {
			t.Errorf("rows %v", rowNames(e.m))
		}
	}
}

func TestTheKeyBarOnAnOpenCodeRowOffersOnlyWhatWorks(t *testing.T) {
	e := openCodeEnv(t)
	screen := oneScreenText(e.m)
	lines := strings.Split(screen, "\n")
	bar := lines[len(lines)-1]
	if !strings.Contains(bar, "↵ open") {
		t.Errorf("bar %q", bar)
	}
}
