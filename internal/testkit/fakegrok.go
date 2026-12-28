package testkit

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

func InstallFakeGrok(dir, home string) error {
	pkg := filepath.Join(internalDir(), "testkit", "fakegrok")
	build := exec.Command("go", "build", "-o", filepath.Join(dir, "grok"), ".")
	build.Dir = pkg
	if out, err := build.CombinedOutput(); err != nil {
		return fmt.Errorf("building the stand-in grok: %w: %s", err, out)
	}
	page, err := os.ReadFile(filepath.Join(internalDir(), "tmuxdesk", "testdata", "grok", "turn-finished.txt"))
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(home, "screen"), page, 0o600)
}

func FakeGrokDoes(home, mode string) error {
	return os.WriteFile(filepath.Join(home, "mode"), []byte(mode), 0o600)
}
