package codexcli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTheVersionReadGetsNoKeyVariables(t *testing.T) {
	dir := t.TempDir()
	program, seen := filepath.Join(dir, "codex"), filepath.Join(dir, "seen")
	script := "#!/bin/sh\nenv > '" + seen + "'\necho 'codex-cli 0.166.0'\n"
	if err := os.WriteFile(program, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OPENAI_API_KEY", "sk-arbor-test-secret")
	t.Setenv("ANTHROPIC_API_KEY", "sk-ant-arbor-test-secret")
	if got := NotifyWayOf(program); got != NotifyPlain {
		t.Fatalf("way %v", got)
	}
	b, err := os.ReadFile(seen)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "arbor-test-secret") {
		t.Errorf("the version read saw a key variable:\n%s", b)
	}
	if !strings.Contains(string(b), "PATH=") {
		t.Errorf("the version read lost the rest of the environment:\n%s", b)
	}
}
