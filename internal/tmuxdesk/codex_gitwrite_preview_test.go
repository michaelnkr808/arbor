package tmuxdesk

import (
	"slices"
	"testing"
)

func TestWorktreeProgramWordsMatchTheRealStart(t *testing.T) {
	_, worktree, _ := gitRepoWithWorktree(t, "p")
	o := StartOptions{Program: "codex", Name: "c1", Dir: worktree, Model: "m", Sandbox: "workspace-write"}
	shown := WorktreeProgramWords(o)
	real := codexWords(t, o)
	if len(shown) != len(real)+1 || shown[0] != "codex" {
		t.Fatalf("shown %q\nreal %q", shown, real)
	}
	if !slices.Equal(shown[1:len(shown)-1], real[:len(real)-1]) {
		t.Errorf("shown %q\nreal %q", shown, real)
	}
	if shown[len(shown)-1] != codexFilesystemKey+"={…}" {
		t.Errorf("last word %q", shown[len(shown)-1])
	}
	for _, o := range []StartOptions{
		{Program: "codex", SkipPermissions: true},
		{Program: "codex", Sandbox: "read-only"},
		{Program: "agy", Model: "m"},
	} {
		if got, want := WorktreeProgramWords(o), ProgramWords(o); !slices.Equal(got, want) {
			t.Errorf("%+v: %q, want %q", o, got, want)
		}
	}
}
