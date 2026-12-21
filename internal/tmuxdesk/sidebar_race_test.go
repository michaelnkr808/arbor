//go:build race

package tmuxdesk

import (
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"

	"github.com/michaelnkr808/arbor/internal/testkit"
)

// Under the race detector every start of the test program costs about a
// second, and the fake tmux is started for every tmux call. So the fake is
// built once as an ordinary (not race) test program and that one is used.

var (
	fakeBuild     sync.Once
	fakeBuildPath string
	fakeBuildErr  error
)

// TestMain removes the folder of the built fake once the tests are over. (It
// exists only in race builds; other builds use the test program itself.)
func TestMain(m *testing.M) {
	unhide := testkit.HideFromPath("claude", "codex", "opencode", "grok", "agy", "muse")
	code := m.Run()
	unhide()
	if fakeBuildPath != "" {
		os.RemoveAll(filepath.Dir(fakeBuildPath))
	}
	os.Exit(code)
}

func fakeTmuxBinary(t *testing.T) string {
	t.Helper()
	fakeBuild.Do(func() {
		// A folder of its own per run (the operating system clears temp
		// folders), so two runs at once never replace each other's program.
		var dir string
		if dir, fakeBuildErr = os.MkdirTemp("", "arbor-tmuxdesk-fake-"); fakeBuildErr != nil {
			return
		}
		fakeBuildPath = filepath.Join(dir, "fake-tmux.test")
		cmd := exec.Command("go", "test", "-c", "-o", fakeBuildPath, ".")
		if out, err := cmd.CombinedOutput(); err != nil {
			fakeBuildErr = &buildError{err: err, out: string(out)}
		}
	})
	if fakeBuildErr != nil {
		t.Fatalf("could not build the fake tmux: %v", fakeBuildErr)
	}
	return fakeBuildPath
}

type buildError struct {
	err error
	out string
}

func (e *buildError) Error() string { return e.err.Error() + ": " + e.out }
