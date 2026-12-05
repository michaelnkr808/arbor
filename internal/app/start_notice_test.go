package app

import (
	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/common"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// The bar is one line and is cut at 80 columns, so the notice must be short
// enough to show whole there, and the long form must be in the detail pane.
func TestStartNoticeFitsTheBarAt80ColumnsAndTheDetailHasTheLongForm(t *testing.T) {
	e := newDeskEnv(t)
	e.agentRoles(t)
	send(e.m, tea.WindowSizeMsg{Width: 80, Height: 24})
	pickAgent(t, e.m, "Lead (skip permissions)")
	started := only[agentsview.AgentStartedMsg](t, nameAndStart(t, e.m, "arbor-live-new"))
	_, next := e.m.Update(started)
	e.setSessions("arbor-live-new")
	feed(e.m, next)
	goView(e.m, common.ViewAgents)
	selectAgent(t, e.m, "arbor-live-new")
	e.m.notice = agentsview.StartedNotice(started)
	bar := lastLine(e.m)
	if !strings.Contains(bar, "Started arbor-live-new; stuck? Enter shows it") {
		t.Errorf("the notice is cut at 80 columns: %q", bar)
	}
	row, _ := e.m.agents.CursorRow()
	reason := e.m.agents.UnlistedDetail(row).Reason
	for _, want := range []string{"permission prompts skipped", "trust or permissions prompt", "press Enter on it"} {
		if !strings.Contains(reason, want) {
			t.Errorf("detail %q lacks %q", reason, want)
		}
	}
}
