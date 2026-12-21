package tmuxdesk

import (
	"context"
	"errors"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestATargetOfAnotherProgramIsRefusedBeforeTmuxIsAsked(t *testing.T) {
	ctx := context.Background()
	for _, program := range []string{"", "zzz", "Claude", " claude"} {
		d, log := answerDesk(t, claudeIdle)
		if err := d.checkTarget(ctx, agTarget, programs.ByProgram(program)); !errors.Is(err, ErrNotAgent) {
			t.Errorf("%q: check %v", program, err)
		}
		if _, err := d.Reply(ctx, agTarget, program, "hi"); !errors.Is(err, ErrNotAgent) {
			t.Errorf("%q: reply %v", program, err)
		}
		if _, err := d.ReplyMessage(ctx, agTarget, program, "hi"); !errors.Is(err, ErrNotAgent) {
			t.Errorf("%q: message %v", program, err)
		}
		if got := calls(t, log); len(got) != 0 {
			t.Errorf("%q: tmux was asked: %v", program, got)
		}
	}
	d, _ := answerDesk(t, claudeIdle)
	if err := d.checkTarget(ctx, agTarget, programs.ByProgram(ProgramClaude)); err != nil {
		t.Errorf("a Claude agent: %v", err)
	}
}

func TestAnAnsweredPromptNamesItsProgram(t *testing.T) {
	for kind, want := range map[PromptKind]string{
		PromptClaudePermission: programs.IDClaudeCode, PromptClaudeStartup: programs.IDClaudeCode,
		PromptClaudeTrust: programs.IDClaudeCode, PromptClaudeChoice: programs.IDClaudeCode,
		PromptCodexApproval: programs.IDCodex, PromptNone: "", PromptRefused: "",
	} {
		if got := kind.program().ID; got != want {
			t.Errorf("prompt %d: %q, want %q", kind, got, want)
		}
	}
}
