package agentops

import (
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
)

const agentListNotRead = "Arbor hasn't read the agent list yet; try again in a moment"

func (m *State) listNotReadFor(rows []RestartRow) bool {
	if m.host.AgentsPolled() {
		return false
	}
	unread := m.claudeListUnknown()
	for _, r := range rows {
		k := programs.ByRuntime(r.Runtime)
		if !k.Allows(programs.Restart) && !k.Allows(programs.Pause) {
			continue
		}
		if unread && !k.IsClaudeCode() {
			continue
		}
		return true
	}
	return len(rows) == 0
}

func (m *State) restartRowWith(key string) (RestartRow, bool) {
	for _, r := range m.host.RestartRows() {
		if r.Key == key {
			return r, true
		}
	}
	return RestartRow{}, false
}

// RestartRefusal says why the stop :restart makes (StopLikeRestart) would
// refuse the listed agent with this row key right now, with :restart's own
// reason ("" when it would stop it). It changes nothing: :close
// (internal/app/close.go) asks it before its question, and the stop itself
// checks everything again when it runs.
func (m *State) RestartRefusal(key string) string {
	found, ok := m.restartRowWith(key)
	var rows []RestartRow
	if ok {
		rows = []RestartRow{found}
	}
	if m.listNotReadFor(rows) {
		return agentListNotRead
	}
	if !ok {
		return "that agent is not on the list any more"
	}
	row := &found
	row.Ends = true
	run := m.planRestart([]RestartRow{*row})
	switch {
	case run.Workers > 0:
		return common.CleanLine(row.Name, common.MaxTitleRunes) + " is a crew worker, which belongs to its lead"
	case len(run.Skipped) > 0:
		return run.Skipped[0].Why
	case len(run.Items) != 1:
		return "Arbor can't stop " + common.CleanLine(row.Name, common.MaxTitleRunes) + " right now"
	}
	if m.host.Tree().Get(run.Items[0].NodeID) == nil {
		return "Arbor has no record of " + common.CleanLine(row.Name, common.MaxTitleRunes) + " in " + common.CleanLine(m.host.Project().Name, 30)
	}
	return m.paneOn(run.Items[0].NodeID)
}

// RestartOwn reports whether the listed agent with this row key is one Arbor
// started (its node holds the tmux record), as :restart's plan sees it, and
// the folder it would be started again in. ok is false when the plan refuses
// it.
func (m *State) RestartOwn(key string) (own bool, dir string, ok bool) {
	for _, r := range m.host.RestartRows() {
		if r.Key != key {
			continue
		}
		r.Ends = true
		run := m.planRestart([]RestartRow{r})
		if len(run.Items) != 1 {
			return false, "", false
		}
		return run.Items[0].Own, run.Items[0].Dir, true
	}
	return false, "", false
}

func (m *State) RestartRefusalOnceIdle(key string) string {
	r, ok := m.restartRowWith(key)
	if !ok {
		return "that agent is not on the list any more"
	}
	r.State, r.NotIdle, r.LiveWorkers, r.Ends = "idle", "", 0, true
	run := m.planRestart([]RestartRow{r}, true)
	switch {
	case run.Passing:
		return ""
	case len(run.Skipped) > 0:
		return run.Skipped[0].Why
	case len(run.Items) == 1:
		return m.paneOn(run.Items[0].NodeID)
	}
	return ""
}
