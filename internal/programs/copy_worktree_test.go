package programs

import (
	"path/filepath"
	"slices"
	"testing"
)

func TestOnlyGrokBuildMakesTheWorktreeOfACopyItself(t *testing.T) {
	t.Setenv("GROK_HOME", "")
	for _, k := range All() {
		if k.MakesCopyWorktree() != (k.ID == IDGrok) {
			t.Errorf("%s: %v", k.Name, k.MakesCopyWorktree())
		}
		if !k.MakesCopyWorktree() && (k.CopyRoot("/h") != "" || len(k.CopyWords("a", "b", "c")) != 0 || len(k.RemoveWords("a")) != 0) {
			t.Errorf("%s has words for it", k.Name)
		}
	}
	g := ByID(IDGrok)
	if got := g.CopyWords("try-it", "abc", "OLD"); !slices.Equal(got, []string{"--worktree=try-it", "--worktree-ref=abc", "--resume", "OLD"}) {
		t.Errorf("start %q", got)
	}
	if got := g.RemoveWords("try-it"); !slices.Equal(got, []string{"worktree", "rm", "try-it"}) {
		t.Errorf("remove %q", got)
	}
	if l := g.Launch(); len(l.Fork) != 0 {
		t.Errorf("fork words %q", l.Fork)
	}
	if !g.Allows(Branch) || g.Allows(Fold) || g.Rule(Branch).Ref == "" {
		t.Errorf("branch %+v, fold %+v", g.Rule(Branch), g.Rule(Fold))
	}
}

func TestTheWorktreesFolderFollowsTheProgramsOwnSettingsFolder(t *testing.T) {
	g := ByID(IDGrok)
	for set, want := range map[string]string{
		"": "/h/.grok/worktrees", "/other/grok": "/other/grok/worktrees", "~/mine": "/h/mine/worktrees", "not/absolute": "/h/.grok/worktrees",
	} {
		t.Setenv("GROK_HOME", set)
		if got := g.CopyRoot("/h"); got != filepath.FromSlash(want) {
			t.Errorf("%q: %q, want %q", set, got, want)
		}
	}
}

func TestACopysCommandLineIsNotTheParentsResume(t *testing.T) {
	g := ByID(IDGrok)
	copied := append([]string{"/opt/bin/grok"}, g.CopyWords("try-it", "abc", "OLD")...)
	if !g.StartsACopy(copied) || g.Resumes(copied, "OLD") {
		t.Errorf("a copy: %v, the parent's own: %v", g.StartsACopy(copied), g.Resumes(copied, "OLD"))
	}
	again := []string{"/opt/bin/grok", "--resume", "OLD"}
	if g.StartsACopy(again) || !g.Resumes(again, "OLD") {
		t.Error("a plain resume is read as a copy")
	}
}

func TestTheProgramsArborCannotBranchYetSayTheProgramItselfCan(t *testing.T) {
	for id, want := range map[string]string{
		IDAntigravity: "Arbor can't branch Antigravity agents yet: Antigravity can copy a conversation, but Arbor hasn't built that yet",
		IDMuse:        "Arbor can't branch Muse Code agents yet: Muse Code can copy a session (its own /fork makes one), but Arbor hasn't built that yet",
	} {
		if ok, why := ByID(id).May(Branch); ok || why != want {
			t.Errorf("%s: %v %q", id, ok, why)
		}
	}
}
