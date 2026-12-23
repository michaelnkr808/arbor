package agentsview

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/tokens"
)

func TestACodexAgentShowsTheConversationItsRecordNames(t *testing.T) {
	home, dir := t.TempDir(), t.TempDir()
	t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))
	start := time.Now().Add(-time.Hour)
	older, newer := "0199aaaa-0000-7000-8000-000000000001", "0199aaaa-0000-7000-8000-000000000002"
	codexThreadFile(t, home, dir, older, start.Add(time.Minute), 70000, "")
	codexThreadFile(t, home, dir, newer, start.Add(2*time.Minute), 10000, "")
	panes := []CodexPane{{Name: "a", Path: dir, PaneID: "%1", PanePID: 10, Created: start}, {Name: "b", Path: dir, PaneID: "%2", PanePID: 20, Created: start}}
	records := map[string][]codexRecord{"a": {{conv: older, reported: true, pid: 10}}, "b": {{conv: newer, reported: true, pid: 99}}}
	own := codexConversations(nil, codexHome(home), records, panes)
	got, _ := readFiles(&tokens.Cache{}, tokenTargets(home, codexHome(home), nil, nil, panes, own))
	if len(got) != 1 || got["codex:a"].Text() != "70%" {
		t.Errorf("figures %+v", got)
	}
}

func TestAFailedOpenCodeTurnIsAnnouncedAsFailed(t *testing.T) {
	for _, name := range []string{"failed-free-limit-120.txt", "failed-error-44.txt"} {
		screen := stuckScreen(t, name)
		state, _ := OpenCodeScreen(screen)
		pane := ocPane(state)
		pane.Failed = screenFailed("opencode", state, screen)
		m, _, _, _ := newState(t)
		var evs []common.AgentEvent
		for i, p := range []CodexPane{ocPane(CodexWorking), pane, pane} {
			m.agents.OpenCodePanes = []CodexPane{p}
			evs = append(evs, m.queueAgentEvents(common.AgentSet{}, i > 0)...)
		}
		if len(evs) != 1 || evs[0].Kind != common.EventFailed || evs[0].Text != "oc failed" {
			t.Errorf("%s: %+v", name, evs)
		}
	}
}
