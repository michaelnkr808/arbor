package agentsview

import (
	"errors"
	"fmt"
	"unicode/utf8"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

const copyLogWidth = 290

type badCopy struct {
	short string
	err   error
}

func (e badCopy) Error() string { return e.err.Error() }

func (e badCopy) Unwrap() error { return e.err }

func badCopyf(short, format string, args ...any) error {
	return badCopy{short: short, err: fmt.Errorf(format, args...)}
}

func shortOf(err error) string {
	var bad badCopy
	if errors.As(err, &bad) {
		return common.CleanLine(bad.short, 90)
	}
	return common.CleanLine(err.Error(), 90)
}

type copyRefused struct {
	err         error
	slug, text  string
	left        string
	runs, clean bool
	token       string
}

func (r *copyRefused) Error() string {
	if r.runs {
		return r.err.Error() + ". " + r.left
	}
	return r.err.Error() + ". Arbor stopped it, typed nothing, and left the agent it was branched from as it was. " + r.left
}

func (r *copyRefused) Unwrap() error { return r.err }

func copyRefusedIn(err error) *copyRefused {
	var r *copyRefused
	if errors.As(err, &r) {
		return r
	}
	return nil
}

func (r *copyRefused) notice(k programs.Kind) string {
	switch {
	case r.runs && tmuxdesk.StartMayHaveRun(r.err):
		return r.slug + " may run without its message: " + shortOf(r.err) + "; Arbor could not stop it, so end it yourself if it does" + moreAt
	case r.runs:
		return r.slug + " runs without its message: " + shortOf(r.err) + "; Arbor could not stop it, so end it yourself" + moreAt
	case r.clean:
		return "Not branched: " + shortOf(r.err)
	}
	return "Not branched: " + shortOf(r.err) + "; " + removesCopy(k, r.slug) + moreAt
}

const moreAt = " (where: see the daily log)"

func (m *State) tellRefused(msg AgentStartedMsg, r *copyRefused) {
	m.host.SetNotice(r.notice(programs.ByRuntime(msg.Runtime)))
	m.logWhole(msg.ProjectID, r.slug, "not branched: "+r.err.Error())
	m.logWhole(msg.ProjectID, r.slug, r.left)
	m.logUnsent(msg.ProjectID, r.slug, r.text)
	if r.token != "" {
		m.dropStart(workspace.StartNote{Token: r.token})
	}
}

func (m *State) logUnsent(project, name, text string) {
	if text != "" {
		m.logWhole(project, name, "the message it did not get: "+text)
	}
}

func (m *State) logWhole(project, name, text string) {
	lead := "Agent " + common.Quoted(common.CleanLine(name, noticeNameRunes)) + ": "
	for _, line := range ui.WrapText(ui.OneLine(text), copyLogWidth-utf8.RuneCountInString(lead)) {
		m.host.LogEventIn(project, lead+line)
	}
}
