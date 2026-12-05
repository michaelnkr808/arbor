package workspace

import (
	"fmt"
	"path/filepath"
	"strings"
)

// maxLogText is the longest event text kept on a log line, in characters.
const maxLogText = 300

// DayLayout is Go's way of writing a date format: it is the reference date
// "2006-01-02", not a placeholder.
const DayLayout = "2006-01-02"

func (w *Workspace) logDir() string { return filepath.Join(w.home, "log") }

// Append adds one line to today's log, like
//
//   - 10:42 · Arbor · Worker "run tests" finished
//
// Newlines in the text become spaces and long text is cut to about 300
// characters. Callers pass short event text only, never file contents or keys.
// The line is added with one append, so another Arbor window writing the same
// day can't lose it.
func (w *Workspace) Append(projectName, text string) error {
	now := w.now()
	line := fmt.Sprintf("- %s · %s · %s\n", now.Format("15:04"), oneLine(projectName), oneLine(text))
	return appendLine(filepath.Join(w.logDir(), now.Format(DayLayout)+".md"), line)
}

// oneLine turns any whitespace run (including newlines) into one space and
// cuts the result to maxLogText characters.
func oneLine(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	runes := []rune(text) // count characters, not bytes
	if len(runes) > maxLogText {
		return string(runes[:maxLogText]) + "…"
	}
	return text
}
