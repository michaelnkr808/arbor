package app

import (
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/logview"
	"github.com/michaelnkr808/arbor/internal/ui"
)

// maxLogLine is the longest event text written to the log, in characters.
const maxLogLine = 300

// logEvent appends one line to today's log under the open project's name: for
// a line about no agent (a line about an agent goes under the agent's own
// project, logEventIn). If the write fails it sets a
// lasting notice (shown until a write works again), returns the error and
// otherwise carries on: callers decide what to tell the user, and nothing
// else is blocked. Nothing in Arbor reads the log back: it is a plain file
// for the owner.
func (m *Model) logEvent(text string) error { return m.logEventIn(m.project.Name, text) }

// projectLine is a daily-log line about an agent, with the id of the
// project it is filed under (the agent's own; "" files it under the open
// project's name, for a line about no project).
type projectLine struct{ project, text string }

// logLine writes a projectLine under its project's name.
func (m *Model) logLine(l projectLine) error { return m.logEventIn(m.nameOfProject(l.project), l.text) }

// logEventIn is logEvent under the name of a project (a line about an agent
// is filed under the agent's own project, open or not).
func (m *Model) logEventIn(project, text string) error {
	line := common.CleanLine(logview.MaskSecrets(ui.OneLine(text)), maxLogLine)
	if err := m.ws.Append(common.CleanLine(project, common.MaxTitleRunes), line); err != nil {
		m.logNotice = "Could not write the daily log: " + err.Error()
		return err
	}
	m.logNotice = ""
	return nil
}
