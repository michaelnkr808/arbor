package agentsview

import (
	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
)

// This file is the flip key (the backtick): back to the agent that was shown
// beside Arbor before the one shown now, like tmux's last-window.
//
// The idea in plain words: when you go back and forth between two agents,
// you should not have to remember their letters. Arbor remembers the last two
// agents it showed beside itself; the flip key shows the other one, and
// pressed again it flips back. With nothing shown it shows the last agent you
// had beside Arbor.

// FlipState is the two agents shown last, by identity (Row.ident, which
// stays the same across /clear for an agent Arbor did not start), with their
// names for the notice when one is gone. Memory only.
type FlipState struct {
	Cur, Prev         string
	CurName, PrevName string
}

// rememberShown notes that a row's agent was just shown beside Arbor.
func (m *State) rememberShown(row Row) {
	f := &m.agents.Flip
	id := row.ident()
	if id == "" || id == f.Cur {
		return
	}
	f.Prev, f.PrevName = f.Cur, f.CurName
	f.Cur, f.CurName = id, common.CleanLine(row.Name, common.MaxTitleRunes)
}

// FlipBack shows the agent that was beside Arbor before the one there now (or,
// with nothing shown, the last one that was), with the cursor on its row. It
// says so in the notice when there is no such agent or it is gone.
func (m *State) FlipBack() tea.Cmd { return m.flipBack(true) }

func (m *State) ShowPutBackAgain() tea.Cmd { return m.flipBack(false) }

func (m *State) flipBack(keys bool) tea.Cmd {
	f := &m.agents.Flip
	target, name := f.Cur, f.CurName
	if shown, ok := m.shownRow(); ok && shown.ident() == f.Cur {
		target, name = f.Prev, f.PrevName
	}
	if target == "" {
		m.host.SetNotice("No agent was shown before this one, so there is nothing to flip back to")
		return nil
	}
	for _, r := range m.treeRows() {
		if r.Key == "" || r.Head || r.Header || r.ident() != target {
			continue
		}
		if keys {
			m.PointAtAgent(r.Key)
		} else {
			m.PointAgentsAt(r.Key)
		}
		return m.showLabelledKeys(r, keys)
	}
	m.host.SetNotice(name + ", the agent shown before, is gone, so there is nothing to flip back to")
	return nil
}
