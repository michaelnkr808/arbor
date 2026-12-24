package tmuxdesk

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestACommandInTheBoxSaysWhatToDoAboutIt(t *testing.T) {
	read := func(name string) string {
		b, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	rule := strings.Repeat("─", 60)
	for name, c := range map[string]struct{ program, screen string }{
		"OpenCode exit":      {ProgramOpenCode, realOpenCode(t, "exit-typed-picked-120").plain()},
		"OpenCode commands":  {ProgramOpenCode, realOpenCode(t, "command-list-120").plain()},
		"Grok Build exit":    {"grok", read("grok/exit-picked.txt")},
		"Grok Build narrow":  {"grok", read("grok/exit-picked-80x24.txt")},
		"Antigravity exit":   {"agy", rule + "\n> /exit\n" + rule + "\n> /exit  Exit the CLI\n\n  ↑/↓ Navigate · enter Select · tab Complete\nesc to cancel        auto · model · high\n"},
		"Antigravity export": {"agy", rule + "\n> /ex\n" + rule + "\n> /export  Export the chat\n  /exit  Exit the CLI\n\n  ↑/↓ Navigate · enter Select\nesc to cancel        auto · model · high\n"},
	} {
		r, why := ReplyReadiness(c.screen, c.program)
		if r == Ready || !strings.Contains(why, "already holds text; open the agent and send or clear it") {
			t.Errorf("%s: %v %q", name, r, why)
		}
	}
	for _, name := range []string{"palette-120", "shell-mode-120", "leader-key-120", "home-empty-30"} {
		if _, why := ReplyReadiness(realOpenCode(t, name).plain(), ProgramOpenCode); why == BoxHeldWhy {
			t.Errorf("%s reads as a box with a command in it", name)
		}
	}
}
