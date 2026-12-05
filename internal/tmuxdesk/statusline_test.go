package tmuxdesk

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestClaudeAgentsGetTheStatusLineHook(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	StatusLineExe, StatusLineConfigDir = "/opt/my tools/arbor", "/tmp/arbor home"
	t.Cleanup(func() { StatusLineExe, StatusLineConfigDir = "", "" })
	dir := t.TempDir()

	for name, o := range map[string]StartOptions{
		"plain":  {Dir: dir},
		"resume": {Dir: dir, Resume: "abc"},
		"fork":   {Dir: dir, Fork: &ForkOptions{From: "abc", Instruction: "go"}},
	} {
		args := startArgs("c1", "/bin/claude", o)
		i := slices.Index(args, "--settings")
		if i < 0 || i+1 >= len(args) {
			t.Fatalf("%s: no --settings in %v", name, args)
		}
		if !strings.Contains(args[i+1], `'/opt/my tools/arbor' statusline --config-dir '/tmp/arbor home'`) {
			t.Errorf("%s: settings = %s", name, args[i+1])
		}
	}

	codex := startArgs("c1", "/bin/codex", StartOptions{Program: ProgramCodex, Dir: dir})
	if slices.Contains(codex, "--settings") {
		t.Errorf("codex got --settings: %v", codex)
	}

	// The owner's own status line wins.
	if err := os.MkdirAll(filepath.Join(home, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".claude", "settings.json"), []byte(`{"statusLine":{"type":"command","command":"x"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if args := startArgs("c1", "/bin/claude", StartOptions{Dir: dir}); slices.Contains(args, "--settings") {
		t.Errorf("injected over the owner's status line: %v", args)
	}
}

func TestNoStatusLineHookUntilArborSetsIt(t *testing.T) {
	if args := startArgs("c1", "/bin/claude", StartOptions{Dir: t.TempDir()}); slices.Contains(args, "--settings") {
		t.Errorf("--settings without a hook: %v", args)
	}
}
