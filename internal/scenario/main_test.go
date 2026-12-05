package scenario

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// bins are the programs every scenario runs, built once by TestMain.
var bins Bins

// TestMain builds Arbor and the stand-in claude once for all scenarios. A
// machine without tmux skips the whole suite and says so, except on CI
// (CI set), where a missing tmux fails it.
func TestMain(m *testing.M) {
	repo, err := filepath.Abs("../..")
	if err != nil {
		panic(err)
	}
	if _, err := exec.LookPath("tmux"); err != nil && os.Getenv("CI") == "" {
		fmt.Fprintln(os.Stderr, "scenario suite skipped: tmux is not installed")
		os.Exit(0)
	}
	b, done, err := Build(repo)
	if err != nil {
		fmt.Fprintln(os.Stderr, "scenario suite not run:", err)
		os.Exit(1)
	}
	bins = b
	code := m.Run()
	done()
	os.Exit(code)
}
