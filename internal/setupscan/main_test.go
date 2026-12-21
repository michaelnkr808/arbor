package setupscan

import (
	"os"
	"syscall"
	"testing"

	"github.com/michaelnkr808/arbor/internal/testkit"
)

// The processes of the tests' fake tables are running: kill 0 answers for
// them as for a live process (the real kill would ask this machine about
// made-up pids). A test that has a process end sets killProc itself
// (fakeKill).
func TestMain(m *testing.M) {
	unhide := testkit.HideFromPath("claude", "codex", "opencode", "grok", "agy", "muse")
	killProc = func(int, syscall.Signal) error { return nil }
	code := m.Run()
	unhide()
	os.Exit(code)
}
