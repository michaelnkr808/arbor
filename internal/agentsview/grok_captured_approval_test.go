package agentsview

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestAGrokAgentAtACapturedCardNeedsYou(t *testing.T) {
	for name, whole := range map[string]bool{
		"approval-command-captured-130x42":         true,
		"approval-command-captured-100x30":         true,
		"approval-command-captured-80x24":          true,
		"approval-command-captured-45x24":          false,
		"approval-command-widened-captured-130x42": true,
		"approval-edit-captured-130x42":            true,
		"approval-edit-captured-80x24":             false,
	} {
		screen := grokRealScreen(t, name)
		if state, _ := GrokScreen(screen); state != CodexNeedsYou {
			t.Errorf("%s: state %q", name, state)
		}
		note := screenLook(programs.ByID(programs.IDGrok).Program)(screen)
		if note.State != string(CodexNeedsYou) || note.Rests || note.Question.Read() != whole || !strings.Contains(note.Asks, "A permission rule asks before this action.") {
			t.Errorf("%s: note %+v", name, note)
		}
	}
}
