package agentsview

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tokens"
)

func TestAFailedOpenCodeAgentThatGoesAwayIsNotAlsoFinished(t *testing.T) {
	screen := stuckScreen(t, "failed-error-44.txt")
	state, _ := OpenCodeScreen(screen)
	failed := ocPane(state)
	failed.Failed = screenFailed("opencode", state, screen)
	m, _, _, _ := newState(t)
	var evs []common.AgentEvent
	for i, panes := range [][]CodexPane{{ocPane(CodexWorking)}, {failed}, {failed}, nil, nil} {
		m.agents.OpenCodePanes = panes
		evs = append(evs, m.queueAgentEvents(common.AgentSet{}, i > 0)...)
	}
	if len(evs) != 1 || evs[0].Kind != common.EventFailed {
		t.Errorf("%+v", evs)
	}
}

func TestAnOnlyConversationStopsBeingShownWhenAnotherBegins(t *testing.T) {
	home, dir := t.TempDir(), t.TempDir()
	t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))
	start := time.Now().Add(-time.Hour)
	codexThreadFile(t, home, dir, "0199aaaa-0000-7000-8000-000000000001", start.Add(time.Minute), 70000, "")
	panes := []CodexPane{{Name: "a", Path: dir, PaneID: "%1", Created: start}}
	cache := &tokens.Cache{}
	got, _ := readFiles(cache, tokenTargets(home, codexHome(home), nil, nil, panes))
	if got["codex:a"].Text() != "70%" {
		t.Fatalf("figures %+v", got)
	}
	codexThreadFile(t, home, dir, "0199aaaa-0000-7000-8000-000000000002", start.Add(2*time.Minute), 10000, "")
	if got, _ := readFiles(cache, tokenTargets(home, codexHome(home), nil, nil, panes)); len(got) != 0 {
		t.Errorf("figures %+v", got)
	}
}

func TestACodexConversationThatAppearsIsReadOnTheNextPoll(t *testing.T) {
	home, dir := t.TempDir(), t.TempDir()
	t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))
	start := time.Now().Add(-time.Hour)
	panes := []CodexPane{{Name: "a", Path: dir, PaneID: "%1", Created: start}}
	cache := &tokens.Cache{}
	if got, _ := readFiles(cache, tokenTargets(home, codexHome(home), nil, nil, panes)); len(got) != 0 {
		t.Fatalf("figures %+v", got)
	}
	codexThreadFile(t, home, dir, "0199aaaa-0000-7000-8000-000000000001", start.Add(time.Minute), 70000, "")
	if got, _ := readFiles(cache, tokenTargets(home, codexHome(home), nil, nil, panes)); got["codex:a"].Text() != "70%" {
		t.Errorf("figures %+v", got)
	}
}

func TestACodexQuestionWithNoTokenCountShowsNoContext(t *testing.T) {
	m, _, _, _ := newState(t)
	row := Row{Rank: RankIdle}
	m.agents.Tokens = map[string]tokens.Figure{"codex:a": {Asked: true}}
	row.Key = "codex:a"
	m.markTokens(&row)
	if row.Context != "" || row.State != "asked?" {
		t.Errorf("context %q state %q", row.Context, row.State)
	}
}

func TestTheUnknownCodexRefusalPromisesNothingToAnAgentThatDoesNotReport(t *testing.T) {
	m, _, _, _ := newState(t)
	m.agents.CodexPanes = []CodexPane{{Name: "a", Path: t.TempDir(), PaneID: "%1"}, {Name: "b", Path: t.TempDir(), PaneID: "%2"}}
	m.agents.CodexPanes[1].Path = m.agents.CodexPanes[0].Path
	why := m.BranchSource(programs.CodexKey("a")).Why
	if why == "" || strings.Contains(why, "finishes a turn") {
		t.Error(why)
	}
}
