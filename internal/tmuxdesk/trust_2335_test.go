package tmuxdesk

import (
	"os"
	"strings"
	"testing"
)

// Claude Code 2.1.335 draws the folder trust question without numbers, with
// "No, exit" first and under the cursor. For a folder inside a git repository
// (an agent's own worktree) the yes line says it trusts the whole repository.
// Both captures are from a real claude 2.1.335 in a new folder.
func TestTrustQuestionOfClaude2335(t *testing.T) {
	for file, yes := range map[string]string{
		"claude-2.1.335-trust.txt":      "Yes, I trust this folder",
		"claude-2.1.335-trust-repo.txt": "Yes, I trust this folder and its repository",
	} {
		b, err := os.ReadFile("testdata/" + file)
		if err != nil {
			t.Fatal(err)
		}
		p := ParsePrompt(string(b))
		if p.Kind != PromptClaudeTrust || !p.Answerable() {
			t.Fatalf("%s: not read as the trust question: %+v", file, p)
		}
		if p.Label(1) != yes || p.Label(2) != "No, exit" {
			t.Errorf("%s: options %+v", file, p.Options)
		}
		if _, cur, _, ok := trustScreen(cleanLines(string(b))); !ok || cur != 2 {
			t.Errorf("%s: cursor %d, want 2 (on No, exit)", file, cur)
		}
		// a narrow pane wraps the explanation into many more lines
		narrow := wrapExplanation(string(b), 36)
		if lines := strings.Count(narrow, "\n"); lines < strings.Count(string(b), "\n")+4 {
			t.Fatalf("%s: the wrapped screen is not longer (%d lines)", file, lines)
		}
		if p := ParsePrompt(narrow); p.Kind != PromptClaudeTrust || !p.Answerable() {
			t.Errorf("%s: a wrapped question is not read: %+v", file, p)
		}
	}
}

// wrapExplanation breaks every long line of a screen that is not the rule, a
// choice or the footer at word boundaries to width columns, as a narrow pane
// does.
func wrapExplanation(screen string, width int) string {
	var out []string
	for _, line := range strings.Split(screen, "\n") {
		if len(line) <= width || strings.HasPrefix(line, "─") || strings.Contains(line, "Yes, I trust") || strings.Contains(line, "No, exit") || strings.Contains(line, "Enter to confirm") {
			out = append(out, line)
			continue
		}
		cur := ""
		for _, w := range strings.Fields(line) {
			if cur != "" && len(cur)+1+len(w) > width {
				out = append(out, " "+cur)
				cur = ""
			}
			if cur != "" {
				cur += " "
			}
			cur += w
		}
		out = append(out, " "+cur)
	}
	return strings.Join(out, "\n")
}
