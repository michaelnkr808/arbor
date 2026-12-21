package scenario

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Undo of a turn on the real screen (internal/agentsview/turns_undo.go): the
// stand-in agent works while a file appears in its folder, the turn is
// captured when it rests, and in the turns view of its diff u shows the
// preview, y undoes it, and n declines the one-line message to the agent.
func TestUndoATurnOnTheRealScreen(t *testing.T) {
	d, pane := open(t)
	name := startAgent(d, pane)
	a, _, ok := agentIn(d, name)
	if !ok {
		t.Fatalf("no agent in %s\n%s", name, d.Dump())
	}
	turns := filepath.Join(d.ArborHome, "turns")
	if err := os.WriteFile(filepath.Join(a.Cwd, "there-before.txt"), []byte("in the folder before the turn, "+name+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, release := keepBusy(d, pane, name)
	d.Wait("the snapshot at the start of the turn", Timeout, func() bool {
		return storeTreeLists(turns, "there-before.txt")
	})
	made := filepath.Join(a.Cwd, "made-in-the-turn.txt")
	if err := os.WriteFile(made, []byte("the agent wrote this\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	release()
	waitRow(d, pane, name, "idle")
	d.Wait("the turn in the timeline", Timeout, func() bool {
		tls, _ := filepath.Glob(filepath.Join(turns, "*", "timeline.json"))
		for _, tl := range tls {
			if b, err := os.ReadFile(tl); err == nil && strings.Contains(string(b), "\"record\"") {
				return true
			}
		}
		return false
	})
	view := ""
	for i := 0; i < 3 && !strings.Contains(view, "turn 1 of 1"); i++ {
		prev := view
		s := act(d, pane, name, "D", "the next view of the diff", func(s string) bool {
			for _, w := range []string{"turn 1 of 1", "against the fork point", "against the base branch"} {
				if strings.Contains(s, w) && w != prev {
					return true
				}
			}
			return false
		})
		for _, w := range []string{"turn 1 of 1", "against the fork point", "against the base branch"} {
			if strings.Contains(s, w) {
				view = w
			}
		}
	}
	if view != "turn 1 of 1" {
		t.Fatalf("D never showed the turn\n%s", d.Dump())
	}
	d.WaitText(pane, "made-in-the-turn.txt")
	d.Keys(pane, "Tab")
	d.WaitText(pane, "Esc")
	d.Keys(pane, "u")
	s := d.WaitText(pane, "preview: undo of", "1 deleted", "y: undo now")
	if !strings.Contains(s, "-the agent wrote this") {
		t.Fatalf("the preview does not show the file going:\n%s", s)
	}
	if _, err := os.Stat(made); err != nil {
		t.Fatal("the preview touched the folder")
	}
	d.Keys(pane, "y")
	d.WaitText(pane, "Undone: 1 file", "Tell "+name)
	if _, err := os.Stat(made); !os.IsNotExist(err) {
		t.Fatalf("the file the turn made is still there: %v", err)
	}
	d.Keys(pane, "n")
	d.WaitText(pane, "Nothing sent")
	for _, m := range userMessages(d) {
		if strings.Contains(m, "undid") {
			t.Fatalf("the agent was told although n was pressed: %q", m)
		}
	}
}

func storeTreeLists(turns, name string) bool {
	stores, _ := filepath.Glob(filepath.Join(turns, "*.git"))
	for _, s := range stores {
		out, err := exec.Command("git", "--git-dir", s, "cat-file", "--batch-all-objects", "--batch-check=%(objectname) %(objecttype)").Output()
		if err != nil {
			continue
		}
		for _, l := range strings.Split(string(out), "\n") {
			id, typ, ok := strings.Cut(l, " ")
			if !ok || typ != "tree" {
				continue
			}
			names, err := exec.Command("git", "--git-dir", s, "ls-tree", "-r", "--name-only", id).Output()
			if err != nil {
				continue
			}
			for _, n := range strings.Split(string(names), "\n") {
				if n == name {
					return true
				}
			}
		}
	}
	return false
}
