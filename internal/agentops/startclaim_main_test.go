package agentops

import (
	"os"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/testkit"
)

// TestMain turns off the watch of a resumed process (ResumeSettle, the
// gap between its looks): the tests' processes are stand-ins, and a test
// about it sets its own. A stand-in pid the fake Identifier does not list
// is gone (ProcessGone), as a real one would be.
func TestMain(m *testing.M) {
	unhide := testkit.HideFromPath("claude", "codex", "opencode", "grok", "agy", "muse")
	ResumeSettle, EndedLookGap = 0, 0
	EndedRowStep, EndedRowWait = time.Millisecond, 3*time.Millisecond
	ProcessGone = func(int) bool { return true }
	code := m.Run()
	unhide()
	os.Exit(code)
}
