package review

import (
	"strings"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/ui"
)

// Pane draws the right pane while a review is running or shown.
func (rv *State) Pane(h Host, width, height int) string {
	p := ui.ReviewPane{
		Role: rv.Role.Name, Model: rv.label(" · "), Branch: rv.Target.Branch, Base: rv.Target.Base,
		Findings: rv.Findings, Problem: rv.Problem, Scroll: rv.Scroll, Note: rv.Note,
		Keys: ui.Hints("j/k scroll", "p post to PR", "e editor", "Esc close"),
	}
	if rv.Asking != 0 {
		p.Question = "Post this review as a comment on " + PRLabel(rv.AskRepo, rv.Asking) + "? y/n"
	}
	if rv.Phase == Running {
		p.Running = strings.TrimSpace(h.Spinner()) + " Reviewing with " + common.CleanLine(rv.Role.Name, 30) + " (" + rv.label(", ") + ")..."
		p.Keys = ui.Hints("x cancels")
		p.Note = rv.Progress
	}
	if rv.Problem != "" {
		p.Keys = ui.Hints("Esc close")
	}
	return ui.RenderReviewPane(p, width, height)
}

// PickerView is the data for the picker overlay.
func (rv *State) PickerView() ui.ReviewPicker {
	view := ui.ReviewPicker{
		Cursor: rv.Cursor,
		Target: common.CleanLine(rv.Target.Branch, 40) + " against " + common.CleanLine(rv.Target.Base, 40),
		Reason: Refusal(rv.Roles[rv.Cursor]),
	}
	if rv.Cursor < len(rv.Switch) {
		c := rv.Switch[rv.Cursor]
		if view.Reason == "" {
			view.Reason = c.Problem
		}
		view.Info = switchedNotes(rv.Roles[rv.Cursor], c)
	}
	for i, r := range rv.Roles {
		row := ui.ReviewPickerRow{Name: common.CleanLine(r.Name, 30), Backend: common.ShortBackend(r.Backend), Bad: Refusal(r) != ""}
		if i < len(rv.Models) {
			m := rv.Models[i]
			row.Model, row.CanLeft, row.CanRight = common.CleanLine(ModelWord(m.Model()), 30), m.At > 0, m.At < len(m.Options)-1
			var c ProviderChoice
			if i < len(rv.Switch) {
				c = rv.Switch[i]
			}
			row.Note = modelNote(m, c)
			if c.Switched() {
				to := c.Backends[c.At]
				row.Backend = common.ShortBackend(r.Backend) + " → " + common.ShortBackend(to)
				row.BackendLong = common.BackendName(r.Backend) + " → " + common.BackendName(to)
			}
			row.Bad = row.Bad || c.Problem != ""
		}
		view.Rows = append(view.Rows, row)
	}
	return view
}

// Overlay draws the picker over the whole window.
func (rv *State) Overlay(width, height int) string {
	return ui.RenderReviewPicker(rv.PickerView(), width, height)
}
