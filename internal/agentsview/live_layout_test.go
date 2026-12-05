package agentsview

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func layoutProblem() error {
	return &tmuxdesk.LayoutError{Err: errors.New("can't find window")}
}

// A put-back whose only problem is the window's layout is still a put-back:
// the notice says the agent is back and what went wrong, not "couldn't show".
func TestLivePutBackTellsAboutALayoutFailure(t *testing.T) {
	r, fs := liveRig(t)
	fs.outcome = tmuxdesk.PutBack
	fs.err = layoutProblem()
	r.s.agentsEnter()
	if !strings.Contains(r.h.notice, "back") || !strings.Contains(r.h.notice, "layout") || strings.Contains(r.h.notice, "Couldn't") {
		t.Errorf("notice = %q", r.h.notice)
	}
	if len(r.h.logs) != 1 || !strings.HasPrefix(r.h.logs[0], "live view: put back ") {
		t.Errorf("logs = %q", r.h.logs)
	}
}

// Esc (HideShown) on an agent whose put-back only failed to restore the layout:
// the agent is back, so the notice says so, the put-back is logged, and the
// layout problem is added.
func TestEscPutBackWithALayoutWarningIsStillAPutBack(t *testing.T) {
	r, fs := liveRig(t)
	fs.origins = map[string]string{"%7": "ag"}
	fs.hideErr = layoutProblem()
	if _, handled := r.s.HideShown(); !handled {
		t.Fatal("Esc was not handled while an agent is shown")
	}
	if !strings.Contains(r.h.notice, "back where it came from") || !strings.Contains(r.h.notice, "layout") || strings.Contains(r.h.notice, "Couldn't") {
		t.Errorf("notice = %q", r.h.notice)
	}
	if len(r.h.logs) != 1 || !strings.HasPrefix(r.h.logs[0], "live view: put back ") {
		t.Errorf("logs = %q", r.h.logs)
	}
}

// A real failure to put back still shows as a failure.
func TestEscPutBackFailureIsStillAFailure(t *testing.T) {
	r, fs := liveRig(t)
	fs.origins = map[string]string{"%7": "ag"}
	fs.hideErr = errors.New("tmux said no")
	r.s.HideShown()
	if !strings.Contains(r.h.notice, "Couldn't") || len(r.h.logs) != 0 {
		t.Errorf("notice %q, logs %q", r.h.notice, r.h.logs)
	}
}

// The pause path (PutBackPane) hands the layout warning on as it is, so the
// agent actions can tell a warning (carry on and stop the agent) from a failure.
func TestPutBackPaneHandsOnTheLayoutWarning(t *testing.T) {
	r, fs := liveRig(t)
	fs.origins = map[string]string{"%7": "ag"}
	fs.hideErr = layoutProblem()
	err := r.s.PutBackPane(context.Background(), "%7")
	var w interface{ IsWarning() bool }
	if !errors.As(err, &w) || !w.IsWarning() {
		t.Fatalf("err = %v, want a warning", err)
	}
	fs.hideErr = errors.New("tmux said no")
	err = r.s.PutBackPane(context.Background(), "%7")
	if err == nil || errors.As(err, &w) {
		t.Fatalf("err = %v, want a plain failure", err)
	}
}

// Showing an agent in place of another one whose layout
// could not be restored still shows it, and the notice carries the warning.
func TestShowingInPlaceOfAnotherCarriesTheLayoutWarning(t *testing.T) {
	r, fs := liveRig(t)
	fs.outcome = tmuxdesk.Switched
	fs.err = layoutProblem()
	r.s.agentsEnter()
	if strings.Contains(r.h.notice, "Couldn't") || !strings.Contains(r.h.notice, "layout") || fs.focuses != 1 {
		t.Errorf("notice %q, focuses %d", r.h.notice, fs.focuses)
	}
	if len(r.h.logs) != 1 || !strings.HasPrefix(r.h.logs[0], "live view: showed ") {
		t.Errorf("logs = %q", r.h.logs)
	}

}
