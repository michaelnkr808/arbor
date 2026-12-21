package app

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/settingsview"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/tree"
)

var stoppingCalls = []string{"send-keys", "kill-session", "kill-pane", "load-buffer", "paste-buffer", "respawn-pane", "new-session"}

func tmuxActs(t *testing.T, e *deskEnv) int {
	t.Helper()
	n := 0
	for _, name := range stoppingCalls {
		n += len(e.tmuxCallsNamed(t, name))
	}
	return n
}

func guardDesk(t *testing.T, hide bool) *deskEnv { return guardDeskIn(t, hide, "") }

func guardDeskIn(t *testing.T, hide bool, place string) *deskEnv {
	t.Helper()
	e := newDeskEnv(t)
	otherProgramOnPath(t)
	send(e.m, tea.WindowSizeMsg{Width: 120, Height: 40})
	e.hostInTmux("arbor-live-one", 400, 500)
	e.setSessions("arbor-live-one", "oc")
	e.setPanes("400\tarbor-live-one\t%400", openCodePaneLine("oc", e.b.Path))
	cwd := e.a.Path
	if place == "other" {
		cwd = t.TempDir()
	}
	if place == "folded" || place == "other" {
		e.listing(blockedInteractive("i0000001", cwd, 500))
	} else {
		e.listing(interactive("i0000001", "x", cwd, 500, "idle", "idle"))
	}
	for i := 0; i < 2; i++ {
		e.poll(t)
	}
	goView(e.m, common.ViewAgents)
	switch place {
	case "folded":
		pointAt(e, "head:A")
		pressAll(e.m, "z", "c")
	case "foldedB":
		pointAt(e, "head:B")
		pressAll(e.m, "z", "c")
	}
	for _, row := range e.m.agents.AgentRows() {
		if place != "" && place != "foldedB" && row.Key == "claude:i0000001" {
			t.Fatalf("the Claude agent is on screen in place %q", place)
		}
		if place == "foldedB" && row.Key == "opencode:oc" {
			t.Fatal("the OpenCode agent is on screen with its project folded")
		}
	}
	if hide {
		t.Cleanup(hideClaude(t, e.bin))
		for i := 0; i < 2; i++ {
			e.poll(t)
		}
		if !e.m.agents.ClaudeListUnknown() {
			t.Fatal("the Claude list is known")
		}
	}
	goView(e.m, common.ViewAgents)
	return e
}

func pointAt(e *deskEnv, at string) {
	switch at {
	case "head:A":
		at = "head:" + e.a.ID
	case "head:B":
		at = "head:" + e.b.ID
	}
	e.m.agents.PointAgentsAt(at)
}

func replayedClaudeDesk(t *testing.T) *deskEnv { return guardDesk(t, true) }

func act(e *deskEnv, what string) {
	if word, ok := cutColon(what); ok {
		command(e.m, word)
	} else {
		press(e.m, what)
	}
}

func refusedAt(t *testing.T, at, what string) { refusedIn(t, "", at, what) }

func refusedIn(t *testing.T, place, at, what string) {
	t.Helper()
	e := guardDeskIn(t, true, place)
	pointAt(e, at)
	before := tmuxActs(t, e)
	act(e, what)
	if e.m.notice != claudeUnknownRefusal {
		t.Errorf("%s on %s: notice %q", what, at, e.m.notice)
	}
	if tmuxActs(t, e) != before {
		t.Errorf("%s on %s reached tmux", what, at)
	}
}

func asWithClaude(t *testing.T, at, what string) { asWithClaudeIn(t, "", at, what) }

func asWithClaudeIn(t *testing.T, place, at, what string) {
	t.Helper()
	outcome := func(hide bool) (string, int) {
		e := guardDeskIn(t, hide, place)
		pointAt(e, at)
		before := tmuxActs(t, e)
		act(e, what)
		notice := strings.NewReplacer(e.a.Name, "project A", e.b.Name, "project B").Replace(e.m.notice)
		return notice, tmuxActs(t, e) - before
	}
	withNotice, withActs := outcome(false)
	notice, acts := outcome(true)
	if notice == claudeUnknownRefusal || notice != withNotice || acts != withActs {
		t.Errorf("%s on %s: notice %q and %d tmux calls without claude, %q and %d with it", what, at, notice, acts, withNotice, withActs)
	}
}

func TestWithoutClaudeCodeEveryActionOnAClaudeRowIsRefused(t *testing.T) {
	for _, what := range []string{"r", "a", "A", "w", "d", "b", "u", "P", "R", ":close", ":restart", ":autopilot", ":adopt"} {
		t.Run(what, func(t *testing.T) { refusedAt(t, "claude:i0000001", what) })
	}
}

func TestWithoutClaudeCodeTheSameKeysOnAnOpenCodeRowAreNotRefusedForClaude(t *testing.T) {
	for _, what := range []string{"r", "w", "d", ":close"} {
		t.Run(what, func(t *testing.T) {
			e := replayedClaudeDesk(t)
			e.m.agents.PointAgentsAt("opencode:oc")
			if row, ok := e.m.agents.CursorRow(); !ok || row.Name != "oc" {
				t.Fatalf("cursor on %+v", row)
			}
			act(e, what)
			if e.m.notice == claudeUnknownRefusal {
				t.Errorf("%s on an OpenCode row was refused for Claude", what)
			}
		})
	}
}

func TestWithoutClaudeCodeAWordThatNamesAnAgentIsJudgedByThatAgent(t *testing.T) {
	for _, word := range []string{":close arbor-live-one", ":restart arbor-live-one"} {
		t.Run(word+" from an OpenCode row", func(t *testing.T) { refusedAt(t, "opencode:oc", word) })
	}
	for _, word := range []string{":close oc", ":restart oc"} {
		t.Run(word+" from a Claude row", func(t *testing.T) { asWithClaude(t, "claude:i0000001", word) })
	}
}

func TestWithoutClaudeCodeAHeadingIsJudgedByTheAgentsUnderIt(t *testing.T) {
	for _, what := range []string{"w", ":close", ":restart"} {
		t.Run(what+" over a Claude agent", func(t *testing.T) { refusedAt(t, "head:A", what) })
		t.Run(what+" over OpenCode agents only", func(t *testing.T) { asWithClaude(t, "head:B", what) })
	}
}

func TestWithoutClaudeCodeLettersStillReachSettingsAndIdentities(t *testing.T) {
	const letters = "radwbuAPR"
	for _, at := range []string{"claude:i0000001", "head:A"} {
		t.Run("Settings, cursor on "+at, func(t *testing.T) { lettersReachSettings(t, at, letters) })
		t.Run("Identities, cursor on "+at, func(t *testing.T) { lettersReachIdentities(t, at, letters) })
	}
}

func lettersReachSettings(t *testing.T, at, letters string) {
	{
		e := replayedClaudeDesk(t)
		pointAt(e, at)
		openSettings(e.m)
		onRow(e.m, settingsview.RowModel)
		press(e.m, "enter")
		backspaces(e.m, 40)
		typeText(e.m, letters)
		if got := e.m.keys.EditInput().Value(); got != letters || e.m.notice == claudeUnknownRefusal {
			t.Errorf("cursor on %s: the Settings value is %q, notice %q", at, got, e.m.notice)
		}
	}
}

func lettersReachIdentities(t *testing.T, at, letters string) {
	{
		e := replayedClaudeDesk(t)
		pointAt(e, at)
		e.m.openOverlay(ovIdentities)
		e.m.View()
		press(e.m, "n")
		e.m.View()
		press(e.m, "1")
		e.m.View()
		typeText(e.m, letters)
		if text := pageText(e.m); !strings.Contains(text, "Name: "+letters) || e.m.notice == claudeUnknownRefusal {
			t.Errorf("cursor on %s: the identity's name did not get the letters, notice %q:\n%s", at, e.m.notice, text)
		}
	}
}

func TestWithoutClaudeCodeZaFoldsAHeading(t *testing.T) {
	e := replayedClaudeDesk(t)
	pointAt(e, "head:A")
	before := len(e.m.agents.AgentRows())
	pressAll(e.m, "z", "a")
	if e.m.notice == claudeUnknownRefusal || len(e.m.agents.AgentRows()) >= before {
		t.Errorf("za did not fold: %d rows before, %d after, notice %q", before, len(e.m.agents.AgentRows()), e.m.notice)
	}
}

func TestWithoutClaudeCodeTheInboxJudgesItsItemNotTheListCursor(t *testing.T) {
	e := newDeskEnv(t)
	otherProgramOnPath(t)
	e.hostInTmux("arbor-live-one", 400, 500)
	e.setSessions("arbor-live-one", "oc")
	e.setPanes("400\tarbor-live-one\t%400", openCodePaneLine("oc", e.b.Path))
	e.listing(blockedInteractive("i0000001", e.a.Path, 500))
	e.poll(t)
	t.Cleanup(hideClaude(t, e.bin))
	e.poll(t)
	e.m.agents.PointAgentsAt("opencode:oc")
	if row, ok := e.m.agents.CursorRow(); !ok || row.Name != "oc" {
		t.Fatalf("cursor on %+v", row)
	}
	press(e.m, "tab")
	if !e.m.inboxShowing() {
		t.Fatal("no inbox")
	}
	for _, key := range []string{"r", "A", "p"} {
		before := tmuxActs(t, e)
		e.m.notice = ""
		press(e.m, key)
		if e.m.notice != claudeUnknownRefusal || tmuxActs(t, e) != before {
			t.Errorf("%s: notice %q", key, e.m.notice)
		}
	}
}

func TestWithoutClaudeCodeAClaudeAgentOffScreenIsStillJudged(t *testing.T) {
	for _, place := range []string{"folded", "other"} {
		heading := "head:A"
		if place == "other" {
			heading = "head:"
		}
		for _, what := range []string{"w", ":close", ":restart"} {
			t.Run(place+" heading "+what, func(t *testing.T) { refusedIn(t, place, heading, what) })
		}
		for _, what := range []string{":restart arbor-live-one", "R", ":restart"} {
			t.Run(place+" "+what, func(t *testing.T) { refusedIn(t, place, "opencode:oc", what) })
		}
		t.Run(place+" inbox", func(t *testing.T) { inboxRefusedIn(t, place) })
	}
}

func TestWithoutClaudeCodeAFoldedHeadingOverOpenCodeOnlyWorks(t *testing.T) {
	for _, what := range []string{"w", ":close", ":restart"} {
		t.Run(what, func(t *testing.T) { asWithClaudeIn(t, "foldedB", "head:B", what) })
	}
}

func inboxRefusedIn(t *testing.T, place string) {
	t.Helper()
	e := guardDeskIn(t, true, place)
	e.m.agents.PointAgentsAt("opencode:oc")
	press(e.m, "tab")
	if !e.m.inboxShowing() {
		t.Fatal("no inbox")
	}
	for _, key := range []string{"r", "A", "p"} {
		before := tmuxActs(t, e)
		e.m.notice = ""
		press(e.m, key)
		if e.m.notice != claudeUnknownRefusal || tmuxActs(t, e) != before {
			t.Errorf("%s: notice %q", key, e.m.notice)
		}
	}
}

func TestWithoutClaudeCodeACrewWorkerRecordIsNotJudged(t *testing.T) {
	e := newDeskEnv(t)
	otherProgramOnPath(t)
	e.hostInTmux("alpha", 1000, 1001)
	lead := recordedAgent(e.m.tree, "alpha", "conv-alpha", e.a.Path, 1000)
	lead.Process.AgentPID = 1001
	worker, err := e.m.tree.AddAgentNode(lead.ID, "helper", tree.NodeCrewWorker, "")
	if err != nil {
		t.Fatal(err)
	}
	worker.ClaudeID, worker.AgentRuntime = "crew-helper", tree.RuntimeClaude
	t.Cleanup(hideClaude(t, e.bin))
	for i := 0; i < agentsview.MissesToRemove+5; i++ {
		settle(e.m, e.poll(t))
	}
	if got := e.m.tree.Get(worker.ID); got == nil || got.Status == tree.StatusKilled {
		t.Errorf("the crew worker record was judged: %+v", got)
	}
}

func cutColon(s string) (string, bool) {
	if len(s) > 1 && s[0] == ':' {
		return s[1:], true
	}
	return s, false
}
