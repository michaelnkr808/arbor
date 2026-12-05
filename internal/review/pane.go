package review

import (
	"strings"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/ui"
)

// Pane draws the right pane while a review is running or shown.
func (rv *State) Pane(h Host, width, height int) string {
	p := ui.ReviewPane{
		Role: rv.Role.Name, Branch: rv.Target.Branch, Base: rv.Target.Base,
		Findings: rv.Findings, Problem: rv.Problem, Scroll: rv.Scroll, Note: rv.Note,
		Keys: ui.Hints("j/k scroll", "p post to PR", "e editor", "Esc close"),
	}
	if rv.Asking != 0 {
		p.Question = "Post this review as a comment on " + PRLabel(rv.AskRepo, rv.Asking) + "? y/n"
	}
	if rv.Phase == Running {
		p.Running = strings.TrimSpace(h.Spinner()) + " Reviewing with " + common.CleanLine(rv.Role.Name, 30) + "..."
		p.Keys = ui.Hints("x cancels")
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
	for _, r := range rv.Roles {
		detail := common.ShortBackend(r.Backend)
		if r.Model != "" {
			detail += " " + common.CleanLine(r.Model, 20)
		}
		view.Rows = append(view.Rows, ui.ReviewPickerRow{Name: common.CleanLine(r.Name, 30), Detail: detail, Bad: Refusal(r) != ""})
	}
	return view
}

// Overlay draws the picker over the whole window.
func (rv *State) Overlay(width, height int) string {
	return ui.RenderReviewPicker(rv.PickerView(), width, height)
}
