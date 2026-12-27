package settingsview

import (
	"strings"
	"testing"
)

func TestTheMarksRowSaysArborTurnsPassthroughOnForItsOwnPane(t *testing.T) {
	logosReadyForTest(t)
	if got := RowProgramMarks.explanation(); !strings.Contains(got, "Arbor turns allow-passthrough on for its own pane") {
		t.Errorf("%q", got)
	}
}
