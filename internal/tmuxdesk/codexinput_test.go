package tmuxdesk

import "testing"

func TestCodexInputTextTellsThePlaceholderFromTypedText(t *testing.T) {
	const dim, plain = "\x1b[2m", "\x1b[0m"
	head := "  >_ OpenAI Codex (v0.166.0)\n     /work/repo\n\n"
	foot := "\n  GPT-6-Luna low · /work/repo\n  ? for shortcuts\n"
	for name, c := range map[string]struct {
		screen string
		typed  string
		found  bool
	}{
		"placeholder":       {head + "› " + dim + "Ask Codex to do anything" + plain + foot, "", true},
		"typed":             {head + "› half a thought" + foot, "half a thought", true},
		"typed after a dim": {head + "› " + dim + "x" + plain + "yes" + foot, "yes", true},
		"empty line":        {head + "›" + foot, "", true},
		"a menu choice":     {head + "› 1. Yes, proceed\n  2. No" + foot, "", false},
		"no input line":     {head + "Working (3s · esc to interrupt)" + foot, "", false},
	} {
		t.Run(name, func(t *testing.T) {
			typed, found := CodexInputText(c.screen)
			if typed != c.typed || found != c.found {
				t.Errorf("got %q %v, want %q %v", typed, found, c.typed, c.found)
			}
		})
	}
}
