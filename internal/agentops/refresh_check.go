package agentops

import "github.com/michaelnkr808/arbor/internal/common"

// RestartRefusal says why the stop :restart makes (StopLikeRestart) would
// refuse the listed agent with this row key right now, with :restart's own
// reason ("" when it would stop it). It changes nothing: :close
// (internal/app/close.go) asks it before its question, and the stop itself
// checks everything again when it runs.
func (m *State) RestartRefusal(key string) string {
	if !m.host.AgentsPolled() {
		return "Arbor hasn't read the agent list yet; try again in a moment"
	}
	var row *RestartRow
	for _, r := range m.host.RestartRows() {
		if r.Key == key {
			row = &r
			break
		}
	}
	if row == nil {
		return "that agent is not on the list any more"
	}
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
		run := m.planRestart([]RestartRow{r})
		if len(run.Items) != 1 {
			return false, "", false
		}
		return run.Items[0].Own, run.Items[0].Dir, true
	}
	return false, "", false
}
