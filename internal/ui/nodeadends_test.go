package ui

import (
	"strings"
	"testing"
)

// SplitPrompt keeps a question that fits as it is, never splits a text box
// (escape codes), and wraps a long question at a space.
func TestSplitPromptWrapsAtASpace(t *testing.T) {
	if first, rest := ui80("Pause a1? y/n"); first != "Pause a1? y/n" || rest != "" {
		t.Errorf("short: %q %q", first, rest)
	}
	if first, rest := ui80("name: \x1b[7m \x1b[0m" + strings.Repeat("x", 100)); rest != "" || !strings.Contains(first, "xxxx") {
		t.Errorf("a text box was split: %q %q", first, rest)
	}
	long := "Branch a1 into a new worktree? y/n (from a snapshot taken 14:28:49: uncommitted work included)"
	first, rest := ui80(long)
	if !strings.HasPrefix(first, "Branch a1") || !strings.Contains(first, "y/n") || rest == "" || strings.Join([]string{first, rest}, " ") != long {
		t.Errorf("long: %q | %q", first, rest)
	}
}

func ui80(s string) (string, string) { return SplitPrompt(s, 80) }
