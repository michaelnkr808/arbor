package tmuxdesk

import (
	"strings"
	"testing"
)

func TestPromptShapeSurvivesTipsOptionCountsAndNames(t *testing.T) {
	screen := realScreen(t, "claude-2.1.323-permission.txt")
	noTip := strings.Replace(screen, " Tip: auto mode handles these prompts for you — choose \"switch to auto mode\" below\n", "", 1)
	if noTip == screen {
		t.Fatal("fixture has no tip line")
	}
	if p, q := ParsePrompt(screen), ParsePrompt(noTip); q.Kind != PromptClaudePermission || p.Block != q.Block {
		t.Errorf("a tip changes the prompt: %+v", q)
	}
	three := strings.Replace(screen, "   3. Yes, and switch to auto mode · auto mode handles these prompts for you\n   4. No", "   3. No", 1)
	if p := ParsePrompt(three); p.Kind != PromptClaudePermission || len(p.Options) != 3 {
		t.Errorf("three options: %+v", p)
	}
	for _, name := range []string{"x", "a-much-longer-session-name"} {
		lines := strings.Split(strings.TrimRight(screen, "\n"), "\n")
		last := len([]rune(lines[len(lines)-1]))
		lines[len(lines)-1] = strings.Repeat("─", last-len(name)-3) + " " + name + " ─"
		if p := ParsePrompt(strings.Join(lines, "\n")); p.Kind != PromptClaudePermission {
			t.Errorf("name %q in the rule: %+v", name, p)
		}
	}
}
