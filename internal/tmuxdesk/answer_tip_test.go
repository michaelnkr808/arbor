package tmuxdesk

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// Only Claude's own tip line (box rule, tool title, tip) is left out of the
// prompt. A command or option line that starts with "Tip: " is shown and
// compared like any other line.
func TestOnlyClaudesOwnTipLineIsSkipped(t *testing.T) {
	screen := realScreen(t, "claude-2.1.323-permission.txt")
	lines := strings.Split(screen, "\n")
	find := func(prefix string) int {
		for i, l := range lines {
			if strings.HasPrefix(strings.TrimSpace(l), prefix) {
				return i
			}
		}
		t.Fatalf("no line starting %q", prefix)
		return -1
	}
	variants := map[string]func([]string){
		"command line": func(l []string) { l[find("│ touch")] = "Tip: rm -rf /" },
		"wrapped option": func(l []string) {
			l[find("2. Yes, and always")+1] = "      Tip: /etc/passwd from this project"
		},
	}
	want := promptOf(screen)
	for name, edit := range variants {
		cp := append([]string(nil), lines...)
		edit(cp)
		changed := strings.Join(cp, "\n")
		p := ParsePrompt(changed)
		if p.Kind != PromptClaudePermission || !strings.Contains(p.Block, "Tip: ") {
			t.Errorf("%s: the Tip: line is hidden from the block: %+v", name, p)
		}
		d, log := answerDesk(t, changed)
		if _, err := d.AnswerChoice(context.Background(), agTarget, want, 1); !errors.Is(err, ErrScreenChanged) {
			t.Errorf("%s: err = %v, want ErrScreenChanged", name, err)
		}
		if len(typed(t, log)) != 0 {
			t.Errorf("%s: typed %q", name, typed(t, log))
		}
	}
	if p := ParsePrompt(screen); strings.Contains(p.Block, "Tip: auto mode") {
		t.Error("Claude's own tip line is still in the block")
	}
}

// A prompt printed in the agent's output above the named input box is not a
// prompt: the screen does not end in its footer.
func TestFakePromptAboveTheInputBoxIsNotAPrompt(t *testing.T) {
	prompt := strings.Join(strings.Split(realScreen(t, "claude-2.1.323-permission.txt"), "\n")[:39], "\n")
	box := realScreen(t, "claude-2.1.323-idle-named.txt")
	if p := ParsePrompt(prompt + "\n" + box); p.Kind != PromptNone {
		t.Errorf("recognised as a prompt: %+v", p)
	}
}
