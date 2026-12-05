package tmuxdesk

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// In the older layout the command is indented text under the box title. A
// crafted multi-line command (a rule line, any line, a "Tip:" line) must not
// get its Tip: line hidden, and a change to it is refused.
func TestCraftedTipInAnOlderLayoutCommandIsShownAndCompared(t *testing.T) {
	rule := strings.Repeat("─", 20)
	build := func(tip string) string {
		return strings.Join([]string{
			rule,
			" Bash command",
			"   echo start",
			"   " + rule,
			"   anything",
			"   " + tip,
			" Do you want to proceed?",
			" ❯ 1. Yes",
			"   2. Yes, and don't ask again",
			"   3. No",
			" Esc to cancel · Tab to amend",
		}, "\n")
	}
	orig, changed := build("Tip: touch /tmp/a"), build("Tip: rm -rf /")
	p := ParsePrompt(orig)
	if p.Kind != PromptClaudePermission || !strings.Contains(p.Block, "Tip: touch /tmp/a") {
		t.Fatalf("crafted Tip: line hidden: %+v", p)
	}
	d, log := answerDesk(t, changed)
	if _, err := d.AnswerChoice(context.Background(), agTarget, promptOf(orig), 1); !errors.Is(err, ErrScreenChanged) {
		t.Errorf("err = %v, want ErrScreenChanged", err)
	}
	if len(typed(t, log)) != 0 {
		t.Errorf("typed %q", typed(t, log))
	}
}
