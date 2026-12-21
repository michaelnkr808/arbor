package review

import (
	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/ui"
)

// HandleKey takes every key while a review is open. The picker, the running
// review and the findings pane are all modal: Esc leaves them (x and q
// also cancel a running review). The bool is true when the review wants to go away; the
// shell then forgets the State.
func (rv *State) HandleKey(h Host, msg tea.KeyMsg) (tea.Cmd, bool) {
	switch rv.Phase {
	case Picking:
		return rv.pickerKey(h, msg)
	case Running:
		if k := msg.String(); k == "x" || k == "esc" || k == "q" {
			rv.Close()
			h.Notice("Review cancelled")
			return nil, true
		}
		return nil, false
	case Shown:
		// the findings phase takes the key below
	}
	return rv.findingsKey(h, msg)
}

// pickerKey moves in the role list, steps the model of the role under the
// cursor (h/l or the arrows, stopping at the ends), switches its provider (Tab),
// runs the chosen role, or
// closes.
func (rv *State) pickerKey(h Host, msg tea.KeyMsg) (tea.Cmd, bool) {
	switch msg.String() {
	case "esc", "q":
		return nil, true
	case "j", "down":
		rv.Cursor = min(rv.Cursor+1, len(rv.Roles)-1)
		rv.refreshProblem(h)
		return rv.readCodexModels(h), false
	case "k", "up":
		rv.Cursor = max(rv.Cursor-1, 0)
		rv.refreshProblem(h)
		return rv.readCodexModels(h), false
	case "h", "left":
		if rv.Cursor < len(rv.Models) {
			rv.Models[rv.Cursor].Step(-1)
		}
	case "l", "right":
		if rv.Cursor < len(rv.Models) {
			rv.Models[rv.Cursor].Step(1)
		}
	case "tab":
		rv.cycleProvider(h)
		return rv.readCodexModels(h), false
	case "enter":
		var reason string                                             // a refusal stays on the row, not only in the status bar
		cmd := rv.start(h, rv.Roles[rv.Cursor], rv.choice(), &reason) // nil choice: the role's own, the same start as without a choice
		if reason != "" && rv.Cursor < len(rv.Switch) && len(rv.Switch[rv.Cursor].Backends) > 1 {
			rv.Switch[rv.Cursor].Problem = common.CleanLine(reason, 160)
		}
		return cmd, false
	}
	return nil, false
}

// findingsKey handles a key while the findings (or a failure) are shown.
func (rv *State) findingsKey(h Host, msg tea.KeyMsg) (tea.Cmd, bool) {
	if rv.Asking != 0 { // the y/n question takes the key first; only y posts
		number := rv.Asking
		rv.Asking = 0
		if msg.String() == "y" {
			return rv.post(h, number), false
		}
		rv.Note = "Not posted"
		return nil, false
	}
	switch msg.String() {
	case "esc", "q":
		rv.Close()
		return nil, true
	case "j", "down":
		rv.ScrollBy(h, 1)
	case "k", "up":
		rv.ScrollBy(h, -1)
	case "ctrl+d", "pgdown", " ":
		rv.ScrollBy(h, rv.page(h))
	case "ctrl+u", "pgup":
		rv.ScrollBy(h, -rv.page(h))
	case "g":
		rv.Scroll = 0
	case "G":
		rv.ScrollBy(h, 1<<20)
	case "p":
		return rv.askForPR(h), false
	case "e":
		return rv.editFindings(h), false
	}
	return nil, false
}

// page is how many lines a page-down moves.
func (rv *State) page(h Host) int {
	_, paneH := h.PaneSize()
	return max(1, ui.ReviewViewport(paneH)-1)
}

// ScrollBy moves the findings by delta lines, staying inside them.
func (rv *State) ScrollBy(h Host, delta int) {
	if rv == nil || rv.Phase != Shown {
		return
	}
	width, paneH := h.PaneSize()
	last := len(ui.ReviewBodyLines(rv.Findings, width)) - ui.ReviewViewport(paneH)
	rv.Scroll = min(max(rv.Scroll+delta, 0), max(last, 0))
}
