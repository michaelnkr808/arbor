package agentsview

import (
	"os"
	"strings"
	"testing"
)

// Claude Code 2.1.335's folder trust question, captured from a real claude
// started in a new folder (internal/tmuxdesk/testdata/claude-2.1.335-trust.txt):
// the choices carry no numbers, "No, exit" is listed first and the cursor
// starts on it, so Enter alone would end the agent. A then 1 must move the
// cursor down to "Yes" and only then press Enter.
func TestTrustQuestionOfClaude2335IsAnsweredWithA(t *testing.T) {
	for file, yes := range map[string]string{
		"claude-2.1.335-trust.txt":      "Yes, I trust this folder",
		"claude-2.1.335-trust-repo.txt": "Yes, I trust this folder and its repository", // an agent's own worktree: a user's case
	} {
		t.Run(file, func(t *testing.T) { trust2335(t, file, yes) })
	}
}

func trust2335(t *testing.T, file, yes string) {
	b, err := os.ReadFile("../tmuxdesk/testdata/" + file)
	if err != nil {
		t.Fatal(err)
	}
	onNo := string(b)
	onYes := strings.Replace(onNo, " ❯ No, exit\n   "+yes, "   No, exit\n ❯ "+yes, 1)
	if onYes == onNo {
		t.Fatal("the capture does not have the cursor on No")
	}
	r := newAnswerRig(t, onNo)
	r.seePrompt(onNo)
	pane := r.s.agentsDetail(100, 40)
	for _, want := range []string{"trust this folder", "Options (A answers)", "1  " + yes, "2  No, exit"} {
		if !strings.Contains(pane, want) {
			t.Errorf("right pane lacks %q:\n%s", want, pane)
		}
	}
	r.setScreens(t, "_7", onNo, onYes)
	cmd, used := r.choose("1")
	if !used || strings.Contains(r.h.notice, "No numbered options") {
		t.Fatalf("A then 1 was not taken: notice %q", r.h.notice)
	}
	r.run(t, cmd)
	got := r.typed()
	if len(got) != 2 || got[0] != "send-keys -t %7 Down" || got[1] != "send-keys -t %7 Enter" {
		t.Errorf("typed %q", got)
	}
}
