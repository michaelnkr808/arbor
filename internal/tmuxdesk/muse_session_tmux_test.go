package tmuxdesk

import (
	"context"
	"os"
	"strings"
	"testing"
)

func TestAMuseCodeAgentIsStartedAgainInItsOwnSessionWithItsModelAndEffort(t *testing.T) {
	r := newMuseRig(t)
	id := "01a286a5-e6bd-7522-90f9-08f98ffb5131"
	st, _, err := r.d.RestoreRecorded(context.Background(), StartOptions{Program: "muse", Name: "mu", Dir: r.work, Resume: id, Model: "muse-large", Effort: "high", SkipPermissions: true}, 0)
	if err != nil {
		t.Fatal(err)
	}
	r.idle(st.Pane)
	got := r.lines("args")
	if len(got) != 1 || !strings.HasPrefix(got[0], "resume "+id+" ") || !strings.Contains(got[0], "--model muse-large") || !strings.Contains(got[0], "--reasoning-effort high") || !strings.Contains(got[0], "--disable-approval") {
		t.Fatalf("args %q", got)
	}
	if _, _, err := r.d.RestoreRecorded(context.Background(), StartOptions{Program: "muse", Name: "mu2", Dir: r.work, Resume: "last"}, 0); err == nil || !strings.Contains(err.Error(), "is not a Muse Code conversation id") {
		t.Errorf("a resume of no session id: %v", err)
	}
}

func TestMuseCodesLastAnswerIsReadFromItsScreen(t *testing.T) {
	b, err := os.ReadFile("testdata/muse/answered-idle-120.txt")
	if err != nil {
		t.Fatal(err)
	}
	if got := MuseAnswer(string(b)); got != "echo: please work on this" {
		t.Errorf("answer %q", got)
	}
	rule := strings.Repeat("─", 60)
	screen := "❯ wrap up\n\n◆ Memory: NOTES.md\n  Git: abc1234\n  Open loops: none\n\n◆ Worked for 9s · 5:12 PM · 17/Dec\n\n── Voice input (⌥ + v to start) " + rule + "\n❯\n" + rule + "\n  echo · ~/w · Auto-review\n"
	if got := MuseAnswer(screen); got != "Memory: NOTES.md\nGit: abc1234\nOpen loops: none" {
		t.Errorf("answer %q", got)
	}
	if got := MuseAnswer("no box here\n"); got != "" {
		t.Errorf("no box: %q", got)
	}
}
