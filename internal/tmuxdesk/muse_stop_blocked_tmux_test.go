package tmuxdesk

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestAStopOfAMuseCodeAgentIsBlockedWhileItWorksAndNotWhenItIsIdle(t *testing.T) {
	r := newMuseRig(t)
	ctx := context.Background()
	if _, err := r.d.Start(ctx, StartOptions{Program: "muse", Name: "mu", Dir: r.work}); err != nil {
		t.Fatal(err)
	}
	pane, pid := r.pane("mu")
	r.idle(pane)
	q := programs.ByID(programs.IDMuse).Quit()
	if why := r.d.QuitBlocked(ctx, "mu", pane, pid, q); why != "" {
		t.Fatalf("idle: %q", why)
	}
	if err := os.WriteFile(filepath.Join(r.state, "busy"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	r.screen(pane, func(s string) bool { st, _ := MuseScreen(s); return st == MuseWorking })
	if why := r.d.QuitBlocked(ctx, "mu", pane, pid, q); why != "it is working" {
		t.Fatalf("working: %q", why)
	}
	if _, err := r.tmux("send-keys", "-t", pane, "-l", "my draft"); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(r.state, "busy")); err != nil {
		t.Fatal(err)
	}
	r.screen(pane, func(s string) bool {
		typed, _ := MuseInputText(s)
		st, _ := MuseScreen(s)
		return typed == "mydraft" && st != MuseWorking
	})
	if why := r.d.QuitBlocked(ctx, "mu", pane, pid, q); why != "something is already typed in its input box" {
		t.Fatalf("a draft: %q", why)
	}
	if got := r.lines("quit"); len(got) != 0 {
		t.Fatalf("it quit: %q", got)
	}
}
