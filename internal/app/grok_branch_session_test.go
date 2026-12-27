package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tokens"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func gkMadeWorktree(t *testing.T, repo, home, name string) string {
	t.Helper()
	at := filepath.Join(home, "worktrees", "part", name)
	for _, args := range [][]string{
		{"init", "-q", "-b", "main"},
		{"-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false", "commit", "-q", "--allow-empty", "-m", "start"},
		{"worktree", "add", "-q", "-b", "arbor/" + name, at, "main"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	return at
}

func TestAGrokBuildBranchKeepsItsOwnFolderAndSessionThroughThePolls(t *testing.T) {
	c := newGKCloseEnv(t)
	home := realPathOf(t, t.TempDir())
	t.Setenv("GROK_HOME", home)
	const name, id, pid = "other-way", "019b1a2c-0000-7000-8000-00000000000a", 73101
	k, parent := programs.ByID(programs.IDGrok), agentNamed(c.m.tree, c.name)
	at := gkMadeWorktree(t, c.a.Path, home, name)
	c.m.Update(agentsview.AgentStartedMsg{Name: name, Requested: name, Runtime: k.Runtime, Program: k.Program, ProjectID: c.a.ID, Conv: id,
		Wt: &agentsview.WorktreeMade{Path: at, Branch: "arbor/" + name, Base: "main", Title: "branch: " + name, Kind: tree.BranchAgent, ParentNodeID: parent.ID,
			Pane: "%21", PID: pid, Start: listedStart, Server: c.name}})
	c.m.agents.Inner().Polling = false
	c.setSessions(c.name, name)
	line := func(name, pane, dir, words string) string {
		return name + "\t" + pane + "\tgrok\t" + dir + "\t1700000000\t/opt/bin/grok " + words + "\n"
	}
	c.setPanes(line(c.name, "%1", c.wt, "--session-id "+gkOldID) + line(name, "%21", c.wt, "--worktree="+name+" --worktree-ref=abc --resume "+gkOldID) +
		"%1 130x42 " + strconv.Itoa(parent.Process.TmuxPID) + "\n%21 130x42 " + strconv.Itoa(pid))
	rows := `[{"session_id":"` + gkOldID + `","pid":` + strconv.Itoa(parent.Process.TmuxPID) + `,"cwd":"` + c.wt + `"},{"session_id":"` + id + `","pid":` + strconv.Itoa(pid) + `,"cwd":"` + at + `"}]`
	if err := os.WriteFile(tokens.GrokOpenFile(c.m.userHome), []byte(rows), 0o600); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		c.poll(t)
	}
	n := agentNamed(c.m.tree, name)
	if n == nil || n.ResumeID != id || n.WorktreePath != at || n.WorktreeBranch != "arbor/"+name || n.ParentAgentID != parent.ID {
		t.Fatalf("the branch's record: %+v", n)
	}
	if parent.ResumeID != gkOldID || parent.WorktreePath != c.wt {
		t.Errorf("the parent's record: %+v", parent)
	}
	seen := 0
	for _, r := range c.m.agents.AgentRows() {
		if r.Name != name {
			continue
		}
		seen++
		if r.ProjectID != c.a.ID || r.PaneDir != at {
			t.Errorf("its row is in project %q, folder %q", r.ProjectID, r.PaneDir)
		}
	}
	if seen != 1 {
		t.Errorf("%d rows of it", seen)
	}
}
