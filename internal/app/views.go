package app

import (
	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
)

// showView switches the left pane to a view, reading its data from disk first
// so it is current.
func (m *Model) showView(v common.ViewKind) {
	// There are no numbered views: Settings opens as a panel
	// (onescreen_overlay.go), and going to Agents (what Esc on the Settings
	// page asks for) closes the panel.
	switch v {
	case common.ViewSettings:
		m.openOverlay(ovSettings)
		return
	case common.ViewAgents:
		if m.one.overlay != ovNone {
			m.closeOverlay()
			return
		}
	default:
		// no other view is shown from here
	}
	m.showViewRaw(v)
}

// showViewRaw is showView without the one screen's panels.
func (m *Model) showViewRaw(v common.ViewKind) {
	arriving := m.view != v
	if arriving {
		m.agents.EndAnswerMode() // A in one view must not arm a digit in another
	}
	m.view = v
	switch v {
	case common.ViewSettings:
		m.settingsOnShow(arriving)
	default:
		// the Agents view needs nothing loaded on arrival
	}
}

// handleLeftViewKey gives a key to the view that is showing. The bool is true
// when the view used it.
func (m *Model) handleLeftViewKey(msg tea.KeyMsg) (tea.Cmd, bool) {
	switch m.view {
	case common.ViewAgents:
		return m.agentsKey(msg)
	case common.ViewSettings:
		return m.settingsKey(msg)
	default:
		// the one screen's keys are handled elsewhere
	}
	return nil, false
}

// rightPane draws the right-hand pane of the Settings panel.
func (m *Model) rightPane(width, height int) string {
	if pane, ok := m.reviewRightPane(width, height); ok {
		return pane // a review is running or its findings are shown
	}
	return m.settingsRightPane(width, height)
}

// leftBody draws the left side of the Settings panel.
func (m *Model) leftBody(width, height int) string {
	return m.settingsLeftBody(width, height)
}
