package agentsview

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

// A running agent counts as the one Arbor started for a project only when it
// is of that project by Arbor's own record or marks and also runs in that
// project's folder (or worktree).

func TestOwnedByNeedsTheNameTheProjectAndTheFolder(t *testing.T) {
	listed := []ownedAgent{
		{names: []string{"lit", "Literature"}, project: "alpha", folder: "alpha"},
		{names: []string{"far"}, project: "alpha", folder: "beta"},     // its record says alpha, it runs in beta's folder
		{names: []string{"strayed"}, project: "beta", folder: "alpha"}, // runs here, but Arbor started it for beta
	}
	for _, c := range []struct {
		project, name string
		want          bool
	}{
		{"alpha", "lit", true},
		{"alpha", "Literature", true},
		{"beta", "lit", false},      // another project's lit
		{"alpha", "far", false},     // folder is not this project's
		{"alpha", "strayed", false}, // started for another project
		{"alpha", "nobody", false},
	} {
		if got := ownedBy(listed, c.project, c.name); got != c.want {
			t.Errorf("ownedBy(%s, %s) = %v, want %v", c.project, c.name, got, c.want)
		}
	}
}

func TestPaneStartedHereNeedsTheMarkAndTheFolder(t *testing.T) {
	folder := func(dir string) string {
		if dir == "/work/alpha" || dir == "/home/worktrees/alpha/wt" {
			return "alpha"
		}
		return ""
	}
	owners := map[int]tmuxdesk.PaneOwner{
		10: {Session: "lit", Project: "alpha", StartPath: "/work/alpha"},
		11: {Session: "wt-agent", Project: "alpha", StartPath: "/home/worktrees/alpha/wt"},
		12: {Session: "unmarked", StartPath: "/work/alpha"},                // Arbor set no project mark
		13: {Session: "elsewhere", Project: "alpha", StartPath: "/other"},  // marked, but in no project's folder
		14: {Session: "theirs", Project: "beta", StartPath: "/work/alpha"}, // another project's mark
		15: {Session: "nopath", Project: "alpha"},
		16: {Session: "deadpane", Project: "alpha", StartPath: "/work/alpha"}, // the pane's process is gone
	}
	alive := func(pid int) bool { return pid != 16 }
	for name, want := range map[string]bool{"lit": true, "wt-agent": true, "unmarked": false, "elsewhere": false, "theirs": false, "nopath": false, "absent": false, "deadpane": false} {
		if got := paneStartedHere(owners, "alpha", name, folder, alive); got != want {
			t.Errorf("paneStartedHere(%s) = %v, want %v", name, got, want)
		}
	}
}
