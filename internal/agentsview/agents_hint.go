package agentsview

import (
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/ui"
)

// This file is the Agents view's hint line.
//
// The idea in plain words: the line at the bottom of the screen tells you the
// few keys that work on the row you are standing on, and changes as you move.
// This file only decides which kind of row the cursor is on; the words come
// from the one key table (ui.KeyTable), so a hint can never name a key that
// no longer works.

// hintContext names the kind of row under the cursor, for the key table.
func (m *State) hintContext() string {
	row, ok := m.CursorRow()
	switch {
	case !ok:
		return ui.HintAgentsNone
	case row.Remote != nil && row.Head:
		return ui.HintRemoteHead
	case isRemoteFoldLine(row):
		return ui.HintRemoteFold
	case row.Remote != nil:
		return ui.HintRemote
	case row.Head && row.ProjectID == RecentKey:
		return ui.HintAgentsRecent
	case row.Head && row.ProjectID == "":
		return ui.HintAgentsOther
	case row.Head && m.headingIsEmpty(m.agentRowsWith(false), row):
		return ui.HintAgentsNone
	case row.Head:
		return ui.HintAgentsHead
	case row.ProjectID == RecentKey:
		return ui.HintAgentsRecord
	case row.WorkersGroup || row.FinishedGroup:
		return ui.HintAgentsFold
	case row.NodeID != "":
		return ui.HintAgentsNode
	case row.Worker || row.Worktree != "" && row.Session == nil && row.TmuxName == "":
		return ui.HintAgentsWorker
	case row.ProjectID == "":
		return ui.HintAgentsOtherAg
	case row.Session == nil && row.TmuxName != "" && !row.Dim && !programs.ByRuntime(row.Runtime).Allows(programs.Reply):
		return ui.HintAgentsWatch
	case row.Session == nil && row.TmuxName != "" && !row.Dim && !programs.ByRuntime(row.Runtime).Allows(programs.Branch):
		return ui.HintAgentsTalk
	case row.Session == nil && row.TmuxName != "" && !row.Dim && !programs.ByRuntime(row.Runtime).Allows(programs.Fold):
		return ui.HintAgentsBranch
	case row.Session != nil || row.TmuxName != "":
		if row.Dim {
			return ui.HintAgentsDim
		}
		return ui.HintAgentsSession
	}
	return ui.HintAgentsDefault
}
