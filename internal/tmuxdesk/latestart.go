package tmuxdesk

import "errors"

type lateStart struct {
	err  error
	pane MarkedPane
}

func (l *lateStart) Error() string {
	if l.pane.Session == "" {
		return "Arbor can't tell whether it started (" + l.err.Error() + "); if it runs, its row follows it in a moment"
	}
	return "it runs, in tmux session " + l.pane.Session + ", though tmux did not say so in time; its row follows it in a moment"
}

func (l *lateStart) Unwrap() error { return l.err }

func LateStart(err error, session string) error {
	return LateStartIn(err, MarkedPane{Session: session})
}

func LateStartIn(err error, p MarkedPane) error { return &lateStart{err: err, pane: p} }

func LatePane(err error) (MarkedPane, bool) {
	var l *lateStart
	if errors.As(err, &l) && l.pane.PID > 1 {
		return l.pane, true
	}
	return MarkedPane{}, false
}

func StartUnsure(err error) bool {
	var l *lateStart
	return errors.As(err, &l)
}

type alreadyRuns struct{ session, why string }

func (a *alreadyRuns) Error() string {
	return "it is running already, in tmux session " + a.session + ": " + a.why
}

func AlreadyRuns(session, why string) error {
	return NothingStarted(&alreadyRuns{session: session, why: why})
}

func RunsIn(err error) (session string, runs bool) {
	var l *lateStart
	if errors.As(err, &l) && l.pane.Session != "" {
		return l.pane.Session, true
	}
	var a *alreadyRuns
	if errors.As(err, &a) {
		return a.session, true
	}
	return "", false
}
