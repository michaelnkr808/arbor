package claudecode

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/michaelnkr808/arbor/internal/testkit"
)

// The fake claude script is written ONCE per test run, here, and every test
// shares it. Each test still has its own answer files and call log, found
// through FAKE_CLAUDE_DIR, so sharing the script itself changes nothing.
//
// Why not one copy per test: macOS checks a program the first time it runs a
// file it has not seen before, and under heavy load that check can be very
// slow. A file that has already been run once is not checked again, so we
// write it once and run it once here, before any test starts. (internal/app
// does the same, see its main_test.go.)
var sharedFakeClaude string

// TestMain installs the shared fake before the tests run and removes it after.
func TestMain(m *testing.M) {
	unhide := testkit.HideFromPath("claude", "codex", "opencode", "grok", "agy", "muse")
	dir, err := os.MkdirTemp("", "claudecode-fake")
	if err != nil {
		panic(err)
	}
	script, err := os.ReadFile(filepath.Join("testdata", "fake-claude.sh"))
	if err != nil {
		panic(err)
	}
	sharedFakeClaude = filepath.Join(dir, "claude")
	if err := os.WriteFile(sharedFakeClaude, script, 0o755); err != nil {
		panic(err)
	}
	// Run it once so the system's first-run check is done now. It writes its
	// call log into FAKE_CLAUDE_DIR, so give it a folder of its own.
	warm := exec.Command(sharedFakeClaude, "--warm-up")
	warm.Env = append(os.Environ(), "FAKE_CLAUDE_DIR="+filepath.Join(dir, "warm"))
	_ = os.Mkdir(filepath.Join(dir, "warm"), 0o755)
	_ = warm.Run() // the answer does not matter, only that it ran once
	code := m.Run()
	unhide()
	os.RemoveAll(dir)
	os.Exit(code)
}
