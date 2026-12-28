package agentsview

import (
	"slices"

	"github.com/michaelnkr808/arbor/internal/programs"
)

const (
	resizeReads = 3
	notDrawnYet = "its pane has a new size and Arbor can't read its screen as idle there yet; try again in a moment"
)

func (m *State) ShownPaneResized() { m.paneResized(m.ShownPaneID()) }

func (m *State) paneResized(pane string) {
	if pane == "" {
		return
	}
	a := &m.agents
	for _, panes := range []*[]CodexPane{&a.autoCodex, &a.autoOpenCode, &a.autoBasic} {
		at := slices.IndexFunc(*panes, func(p CodexPane) bool { return p.PaneID == pane })
		if at >= 0 {
			*panes = slices.Clone(*panes)
			(*panes)[at].unsettled = resizeReads
		}
	}
	for _, track := range a.Quiet {
		if track.Pane.ID == pane {
			track.Redrawn = true
		}
	}
}

func (m *State) noteMovedPanes() {
	s, ok := m.sidebar.(interface{ TakeMoved() []string })
	if !ok {
		return
	}
	for _, pane := range s.TakeMoved() {
		m.paneResized(pane)
	}
}

func steadyThroughResize(was, now []CodexPane) {
	for i := range now {
		p := &now[i]
		at := slices.IndexFunc(was, func(q CodexPane) bool {
			return q.PaneID == p.PaneID && programs.ByRuntime(q.Runtime).ID == programs.ByRuntime(p.Runtime).ID
		})
		if at < 0 {
			continue
		}
		last := was[at]
		if p.Size == "" {
			p.Size = last.Size
		}
		left := last.unsettled
		if last.Size != "" && p.Size != last.Size {
			left = resizeReads
		}
		if left == 0 && !(last.kept && p.Unread) {
			continue
		}
		p.unsettled = max(left-1, 0)
		if !cutRead(last, *p) {
			continue
		}
		p.State, p.Asks, p.Unread, p.kept = last.State, last.Asks, true, true
		if p.NotIdle == "" {
			p.NotIdle = last.NotIdle
		}
		if p.NotIdle == "" && p.State == CodexIdle {
			p.NotIdle = notDrawnYet
		}
		if p.Model == "" {
			p.Model = last.Model
		}
	}
}

func cutRead(last, p CodexPane) bool {
	if p.told {
		return false
	}
	switch p.State {
	case CodexStarting:
		return last.State != ""
	case CodexIdle:
		return !p.Failed && (last.State == CodexWorking || last.State == CodexNeedsYou)
	case CodexWorking, CodexNeedsYou:
	}
	return false
}
