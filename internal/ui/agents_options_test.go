package ui

import (
	"strings"
	"testing"
)

// A short right pane (80x24 gives it about 18 rows) still shows the numbered
// options of a waiting question: other lines give way first.
func TestOptionsStayVisibleInAShortPane(t *testing.T) {
	d := ClaudeDetail{
		Name: "plucky-oak", Project: "proj", State: "needs you", Reason: "a permission", Started: "2 minutes ago",
		Worktree: "/some/long/path/to/the/worktree", Title: "a title", Hint: "Enter shows it.",
		Answer: []string{
			"Bash command", "Tip: auto mode handles these prompts", "Create empty file zz.txt in scratchpad repo directory",
			"│ touch /private/tmp/claude-501/-Users-x/scratchpad/repo/zz.txt", "Do you want to proceed?",
			"", "Options (A answers):",
			"  1  Yes", "  2  Yes, and always allow access to /private/tmp/claude-501/-Users-x/scratchpad/repo from this project",
			"  3  Yes, and switch to auto mode · auto mode handles these prompts for you", "  4  No",
		},
		AnswerOptions: 5,
	}
	for _, h := range []int{18, 14, 12} {
		out := RenderClaudeDetail(d, 38, h)
		if n := len(strings.Split(out, "\n")); n > h {
			t.Errorf("height %d: %d lines", h, n)
		}
		for _, want := range []string{"Options (A answers)", "1  Yes", "4  No"} {
			if !strings.Contains(out, want) {
				t.Errorf("height %d: %q is cut off:\n%s", h, want, out)
			}
		}
	}
}
