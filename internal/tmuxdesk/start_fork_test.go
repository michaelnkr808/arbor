package tmuxdesk

import (
	"slices"
	"strings"
	"testing"
)

func TestForkArgsPerRuntime(t *testing.T) {
	t.Setenv("CLAUDECODE", "1")
	t.Setenv("CLAUDE_CODE_SESSION_ID", "abc")
	t.Setenv("CODEX_COMPANION_X", "1")
	t.Setenv("CLAUDE_CODE_MAX_OUTPUT_TOKENS", "99")
	dir := t.TempDir() + "/Application Support/wt"
	fork := &ForkOptions{From: "parent-id-1", Instruction: "try the other way"}

	claude := startArgs("c1", "/bin/claude", StartOptions{Dir: dir, Model: "haiku", Fork: fork})
	tail := claude[slices.Index(claude, "/bin/claude"):]
	want := []string{"/bin/claude", "--model", "haiku", "--resume", "parent-id-1", "--fork-session", "try the other way"}
	if !slices.Equal(tail, want) {
		t.Errorf("claude tail = %q", tail)
	}
	if claude[5] != dir {
		t.Errorf("the folder was altered: %q", claude[5])
	}

	codex := startArgs("c1", "/bin/codex", StartOptions{Program: ProgramCodex, Dir: dir, Model: "m1", Fork: fork})
	tail = codex[slices.Index(codex, "/bin/codex"):]
	want = []string{"/bin/codex", "fork", "parent-id-1", "-C", dir, "--no-daemon", "-m", "m1", "try the other way"}
	if !slices.Equal(tail, want) {
		t.Errorf("codex tail = %q", tail)
	}

	for _, args := range [][]string{claude, codex} {
		joined := " " + strings.Join(args, " ") + " "
		for _, name := range []string{"CLAUDECODE", "CLAUDE_CODE_SESSION_ID", "CODEX_COMPANION_X", "ANTHROPIC_API_KEY"} {
			if !strings.Contains(joined, " -u "+name+" ") {
				t.Errorf("%s is not stripped", name)
			}
		}
		if strings.Contains(joined, " -u CLAUDE_CODE_MAX_OUTPUT_TOKENS ") {
			t.Error("a documented user setting was stripped")
		}
	}
	// Without a fork nothing child-specific is added.
	plain := strings.Join(startArgs("c1", "/bin/claude", StartOptions{Dir: dir}), " ")
	if strings.Contains(plain, "CLAUDE_CODE_SESSION_ID") {
		t.Error("a plain start strips the child list")
	}
}

func TestForkRefusals(t *testing.T) {
	dir := t.TempDir()
	for name, f := range map[string]*ForkOptions{
		"no instruction": {From: "abc", Instruction: " "},
		"dash":           {From: "abc", Instruction: "--help"},
		"bad id":         {From: "a b", Instruction: "x"},
		"flag id":        {From: "--x", Instruction: "x"},
		"too long":       {From: "abc", Instruction: strings.Repeat("x", maxInstruction+1)},
	} {
		o := StartOptions{Dir: dir, Name: "n1", Fork: f}
		if _, err := checkStartOptions(&o); err == nil {
			t.Errorf("%s: no refusal", name)
		}
	}
	o := StartOptions{Dir: dir, Name: "n1", Fork: &ForkOptions{From: "abc", Instruction: "go"}}
	if _, err := checkStartOptions(&o); err != nil {
		t.Errorf("good fork refused: %v", err)
	}
}
