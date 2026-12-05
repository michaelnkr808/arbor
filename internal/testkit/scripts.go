package testkit

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

// The fake claude, codex and tmux programs are small shell scripts. They stay
// in the testdata folder of the package they imitate (internal/claudecode,
// internal/codexcli, internal/tmuxdesk), because that package's own tests use
// them too. This file only knows where they are, and how to put a copy on disk
// ready to run.

// internalDir is the internal/ folder of the repository, found from the place
// this source file lives, so it works from any package's test.
func internalDir() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Dir(filepath.Dir(file))
}

// FakeClaudeScript is the path of the fake claude program.
func FakeClaudeScript() string {
	return filepath.Join(internalDir(), "claudecode", "testdata", "fake-claude.sh")
}

// FakeTmuxScript is the path of the fake tmux program.
func FakeTmuxScript() string {
	return filepath.Join(internalDir(), "tmuxdesk", "testdata", "fake-tmux.sh")
}

// InstallFake copies a fake script into dir under name, makes it
// executable, and runs it once so the system's first-run check is done now.
// (macOS checks a program the first time it runs a file it has not seen, and
// under load that check can take minutes; see TestMain in internal/app.)
// It returns the path of the copy.
func InstallFake(dir, name, source string) string {
	script, err := os.ReadFile(source)
	if err != nil {
		panic(err)
	}
	bin := filepath.Join(dir, name)
	if err := os.WriteFile(bin, script, 0o755); err != nil {
		panic(err)
	}
	warm := exec.Command(bin, "--warm-up")
	warm.Env = append(os.Environ(), "FAKE_CLAUDE_DIR="+dir)
	_ = warm.Run() // the answer does not matter, only that it ran once
	return bin
}
