package agentsview

import (
	"context"
	"errors"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/ui"
)

// This file is Esc in the Agents view.
//
// The idea in plain words: while an agent sits beside Arbor, Esc puts it back
// where it came from, the same as pressing Enter on it again. The hint line
// says so ("Esc hides") only while one is shown, so the key is never
// advertised when it would do nothing.

// shownRow is the row of the agent shown beside Arbor, if it has one.
func (m *State) shownRow() (Row, bool) {
	if !m.anyShown() {
		return Row{}, false
	}
	for _, r := range m.treeRows() {
		if r.Key == "" || r.Head || r.Header {
			continue
		}
		if t, why := m.answerTargetFor(r); why == "" && m.shownBeside(t.Pane.PaneID) {
			return r, true
		}
	}
	return Row{}, false
}

// ShownHint is the hint for Esc while an agent is shown beside Arbor ("Esc
// hides"), and the zero Hint when nothing is shown.
func (m *State) ShownHint() ui.Hint {
	if !m.anyShown() {
		return ui.Hint{}
	}
	return ui.ShownHint()
}

// PutBackPane puts the agent in this pane back where it came from when it is
// the one shown beside Arbor, and does nothing when it is not shown. A pause
// needs this first: a shown pane sits in Arbor's session, where the stop's
// session check rightly refuses it. A layout warning from the put-back (see
// tmuxdesk.LayoutError) comes back as the error: the agent is back, and
// the caller decides how to tell the user.
func (m *State) PutBackPane(ctx context.Context, pane string) error {
	if !m.shownBeside(pane) {
		return nil
	}
	return m.sidebar.Hide(ctx)
}

// HideShown is Esc: put the agent shown beside Arbor back. The bool is false
// when nothing is shown, so Esc keeps whatever other meaning it has.
func (m *State) HideShown() (tea.Cmd, bool) { return m.hideShown("") }

// PutBackRequestMsg asks Arbor to put the agent in Pane back where it came
// from, because another computer opened it (arbor attach left a request,
// app/putback_request.go). It does what Esc does, and only when Pane is the
// pane shown beside Arbor right now; otherwise nothing.
type PutBackRequestMsg struct{ Pane string }

// handlePutBackRequest is PutBackRequestMsg.
func (m *State) handlePutBackRequest(msg PutBackRequestMsg) tea.Cmd {
	if !m.shownBeside(msg.Pane) {
		return nil // put back meanwhile, or another agent is shown now
	}
	cmd, _ := m.hideShown(" (another computer opened it)")
	return cmd
}

// hideShown is HideShown; why goes into the notice after "back where it came
// from".
func (m *State) hideShown(why string) (tea.Cmd, bool) {
	if !m.anyShown() {
		return nil, false
	}
	name, project := "the agent", ""
	ov, viewer := m.shownViewer() // another machine's agent (agents_viewer.go)
	if r, ok := m.shownRow(); ok {
		name, project = common.CleanLine(r.Name, common.MaxTitleRunes), r.ProjectID
	}
	ctx, cancel := context.WithTimeout(context.Background(), liveTimeout)
	defer cancel()
	// A layout warning is not a failure: the agent is back.
	warn, err := layoutWarning(m.sidebar.Hide(ctx))
	if err != nil {
		m.host.SetNotice(liveFailure(err))
		return nil, true
	}
	note := "Put " + name + " back where it came from" + why + warn
	if viewer {
		name, note = ov.Name, "Closed "+ov.Name+warn
	}
	if problem := m.closeHiddenViewers(); problem != "" {
		note = problem
	}
	m.host.SetNotice(note)
	m.logLive(tmuxdesk.PutBack, name, project)
	return nil, true
}

// layoutWarning splits a *tmuxdesk.LayoutError off an error from the live
// view. The warning comes back as text to append to a notice (", but tmux
// would not ..."), and the rest is the real failure, nil when there was none.
// A layout warning means the pane was put back all the same.
func layoutWarning(err error) (warn string, failure error) {
	var le *tmuxdesk.LayoutError
	if errors.As(err, &le) {
		return ", but " + common.CleanLine(le.Error(), 120), nil
	}
	return "", err
}
