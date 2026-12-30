package agentsview

import (
	"strings"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
)

// A "starting" row (unlistedRows) stands for an agent Arbor started (c, w,
// :close, :restart, R) that no poll has listed yet. Keys that need the agent
// as it runs (r, d, :close, :restart) refuse it with a reason until the list
// shows it: in a moment, or, once the start has taken longer than a start
// takes (StartLate), the truth: it has not finished starting, and Enter shows
// its pane to see why.

// StartingState and StartLateState are the restart rows' states of a
// starting row (RestartRows), which :restart skips with StartingWhy's words.
const (
	StartingState  = "starting"
	StartLateState = "not finished starting"
)

// IsStartingRow reports whether row is the "starting" row of an agent Arbor
// started that no poll has listed yet (not one on the trust or Code Mode
// question: those have answers of their own).
func IsStartingRow(row Row) bool {
	return strings.HasPrefix(row.Key, "tmux:") && row.Session == nil && row.NodeID == "" && !row.Head &&
		row.Remote == nil && programs.ByRuntime(row.Runtime).IsClaudeCode() && row.State == StartingState
}

// StartingWhy is why the key what does nothing on a starting or an ended row,
// "" for any other row.
func (m *State) StartingWhy(row Row, what string) string {
	if why := LookingWhy(row, what); why != "" {
		return why
	}
	if why := m.EndedWhy(row, what); why != "" {
		return why
	}
	if !IsStartingRow(row) && !row.StartsAgain {
		return ""
	}
	return StartingWords(common.CleanLine(firstText(row.Name, row.TmuxName), 30), what, row.StartLate)
}

// StartingWords is the refusal of key what on a starting row of agent name.
func StartingWords(name, what string, late bool) string {
	if late {
		return name + " has not finished starting, so " + what + " did nothing; Enter opens it to see why"
	}
	return name + " is still starting, so " + what + " did nothing; try again in a moment"
}

const EndedState = "ended"

func IsEndedRow(row Row) bool {
	return strings.HasPrefix(row.Key, "tmux:") && row.Session == nil && row.NodeID == "" && !row.Head &&
		row.Remote == nil && programs.ByRuntime(row.Runtime).IsClaudeCode() && row.State == EndedState
}

func (m *State) EndedWhy(row Row, what string) string {
	if !IsEndedRow(row) {
		return ""
	}
	name := common.CleanLine(firstText(row.Name, row.TmuxName), 30)
	if m.agents.Started[row.TmuxName].PaneGone {
		return EndedGoneWords(name, what)
	}
	return EndedWords(name, what)
}

func (m *State) EndedPaneGone(row Row) bool {
	return IsEndedRow(row) && m.agents.Started[row.TmuxName].PaneGone
}

func (m *State) ForgetGoneStart(row Row) {
	if m.EndedPaneGone(row) {
		delete(m.agents.Started, row.TmuxName)
	}
}

func (m *State) ForgetEndedStart(name string) {
	if st, ok := m.agents.Started[name]; !ok || !st.Ended {
		return
	}
	if key := "tmux:" + name; m.agents.CursorKey == key {
		m.moveCursorOff(key)
	}
	delete(m.agents.Started, name)
}

func EndedGoneWords(name, what string) string {
	if what == ":close" {
		return name + " has ended and only a shell you opened is left in its session, so it has nothing to /close"
	}
	return name + " has ended and only a shell you opened is left in its session, so " + what + " did nothing"
}

func EndedWords(name, what string) string {
	if what == ":close" {
		return name + " has ended and its pane is still open (close it with :sweep or in tmux), so it has nothing to /close; R starts it again"
	}
	return name + " has ended and its pane is still open (close it with :sweep or in tmux), so " + what + " did nothing"
}
