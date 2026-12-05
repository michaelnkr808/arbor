package tmuxdesk

import (
	"context"
	"os"
	"strings"
	"testing"
)

// Screens captured from a real Claude Code 2.1.323 (haiku, started with
// --name, not in auto mode). The real prompt does not end with its
// footer: the last line of the pane is the input box's bottom rule with the
// session name drawn in it.

func realScreen(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestRealClaudePermissionPromptIsRecognised(t *testing.T) {
	p := ParsePrompt(realScreen(t, "claude-2.1.323-permission.txt"))
	if p.Kind != PromptClaudePermission || len(p.Options) != 4 || p.Label(4) != "No" {
		t.Fatalf("real permission prompt not recognised: %+v", p)
	}
}

func TestRealClaudePermissionAnswerGoesThrough(t *testing.T) {
	screen := realScreen(t, "claude-2.1.323-permission.txt")
	d, log := answerDesk(t, screen)
	if _, err := d.AnswerChoice(context.Background(), agTarget, promptOf(screen), 1); err != nil {
		t.Fatalf("A+1 on a real prompt: %v", err)
	}
	if got := typed(t, log); len(got) != 1 {
		t.Errorf("typed %q", got)
	}
}

func TestRealClaudePermissionStillRefusesAChangedPrompt(t *testing.T) {
	screen := realScreen(t, "claude-2.1.323-permission.txt")
	changed := strings.ReplaceAll(screen, "touch /tmp", "rm -rf /tmp") // in the box too
	d, log := answerDesk(t, changed)
	if _, err := d.AnswerChoice(context.Background(), agTarget, promptOf(screen), 1); err == nil {
		t.Fatal("a changed command was accepted")
	}
	if len(typed(t, log)) != 0 {
		t.Errorf("typed %q", typed(t, log))
	}
}

func TestRealClaudeNamedInputBoxIsReady(t *testing.T) {
	for _, f := range []string{"claude-2.1.323-idle-named.txt", "claude-2.1.323-resumed.txt"} {
		if ok, why := ReplyReady(realScreen(t, f), ProgramClaude); !ok {
			t.Errorf("%s: not ready: %s", f, why)
		}
	}
}

func TestRealClaudePromptIsNotAReplyTarget(t *testing.T) {
	if ok, _ := ReplyReady(realScreen(t, "claude-2.1.323-permission.txt"), ProgramClaude); ok {
		t.Error("a permission prompt counted as an input line")
	}
}
