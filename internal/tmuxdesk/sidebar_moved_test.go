package tmuxdesk

import (
	"context"
	"slices"
	"testing"
)

func TestSidebarSaysWhichPanesItMoved(t *testing.T) {
	sc := newScene(t)
	sc.start(sc.arbor)
	want := func(when string, panes ...string) {
		t.Helper()
		got := sc.sb.TakeMoved()
		for _, p := range panes {
			if !slices.Contains(got, p) {
				t.Errorf("%s: moved %v, want %v", when, got, panes)
			}
		}
		if len(panes) == 0 && len(got) != 0 {
			t.Errorf("%s: moved %v, want none", when, got)
		}
	}
	want("at the start")
	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, Shown)
	want("shown", sc.claude)
	want("asked twice")
	if _, err := sc.toggle(Target{PaneID: sc.shell, Session: "plain", PID: 501}, ProgramClaude); err == nil {
		t.Fatal("a shell was shown")
	}
	want("refused")
	mustToggle(t, sc, sc.codexTarget(), ProgramCodex, Switched)
	want("switched", sc.claude, sc.codex)
	mustToggle(t, sc, sc.codexTarget(), ProgramCodex, PutBack)
	want("put back", sc.codex)
	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, Shown)
	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, PutBack)
	want("there and back", sc.claude)
	if err := sc.sb.Hide(context.Background()); err != nil {
		t.Fatal(err)
	}
	want("nothing to hide")
}
