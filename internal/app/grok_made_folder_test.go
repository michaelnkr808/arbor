package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tokens"
)

func gkGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	if out, err := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false", "-C", dir}, args...)...).CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
}

type gkMade struct {
	*gkCloseEnv
	at, id string
}

func (g *gkMade) runsIn(t *testing.T, pane, id string, pid int) {
	t.Helper()
	g.setPanes(g.name + "\t" + pane + "\tgrok\t" + g.at + "\t1700000000\t/opt/bin/grok --resume " + id + "\n" + pane + " 130x42 " + strconv.Itoa(pid))
	row := `[{"session_id":"` + id + `","pid":` + strconv.Itoa(pid) + `,"cwd":"` + g.at + `"}]`
	if err := os.WriteFile(tokens.GrokOpenFile(g.m.userHome), []byte(row), 0o600); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 4; i++ {
		g.poll(t)
	}
}

func (g *gkMade) inItsProject(t *testing.T) {
	t.Helper()
	n := agentNamed(g.m.tree, g.name)
	if n == nil || n.StoppedByRestart || n.Paused || n.WorktreePath != g.at {
		t.Fatalf("the record: %+v", n)
	}
	seen := 0
	for _, r := range g.m.agents.AgentRows() {
		if r.TmuxName != g.name {
			continue
		}
		if seen++; r.ProjectID != g.a.ID || r.NodeID != "" && r.NodeID != n.ID {
			t.Errorf("its row is in project %q, not %q", r.ProjectID, g.a.ID)
		}
	}
	if seen != 1 {
		t.Errorf("%d rows of it", seen)
	}
}

func eachSharedRepo(t *testing.T, run func(t *testing.T, g *gkMade)) {
	for what, share := range map[string]func(t *testing.T, c *gkCloseEnv){
		"one project": func(t *testing.T, c *gkCloseEnv) {
			gkGit(t, c.a.Path, "init", "-q", "-b", "main")
			gkGit(t, c.a.Path, "commit", "-q", "--allow-empty", "-m", "start")
		},
		"the main clone is a project too": func(t *testing.T, c *gkCloseEnv) {
			clone := realPathOf(t, t.TempDir())
			gkGit(t, clone, "init", "-q", "-b", "main")
			gkGit(t, clone, "commit", "-q", "--allow-empty", "-m", "start")
			aside := filepath.Join(t.TempDir(), "aside")
			gkGit(t, clone, "worktree", "add", "-q", "-b", "second", aside, "main")
			if err := os.Rename(filepath.Join(aside, ".git"), filepath.Join(c.a.Path, ".git")); err != nil {
				t.Fatal(err)
			}
			gkGit(t, clone, "worktree", "repair", c.a.Path)
			if _, err := c.ws.AddProject(clone); err != nil {
				t.Fatal(err)
			}
		},
		"two subfolders are projects": func(t *testing.T, c *gkCloseEnv) {
			top := filepath.Dir(c.a.Path)
			gkGit(t, top, "init", "-q", "-b", "main")
			gkGit(t, top, "commit", "-q", "--allow-empty", "-m", "start")
			other := filepath.Join(top, "another-part")
			if err := os.MkdirAll(other, 0o755); err != nil {
				t.Fatal(err)
			}
			if _, err := c.ws.AddProject(other); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(what, func(t *testing.T) {
			c := newGKCloseEnv(t)
			home := realPathOf(t, t.TempDir())
			t.Setenv("GROK_HOME", home)
			if err := os.RemoveAll(filepath.Join(c.a.Path, ".git")); err != nil {
				t.Fatal(err)
			}
			share(t, c)
			g := &gkMade{gkCloseEnv: c, at: filepath.Join(home, "worktrees", "part", "other-way"), id: gkOldID}
			gkGit(t, c.a.Path, "worktree", "add", "-q", "-b", "arbor/other-way", g.at, "main")
			n := agentNamed(c.m.tree, c.name)
			n.WorktreePath, n.WorktreeBranch = g.at, "arbor/other-way"
			c.m.persist()
			c.wt = g.at
			run(t, g)
		})
	}
}

func TestAResumedAgentInAMadeWorktreeStaysInItsOwnProject(t *testing.T) {
	eachSharedRepo(t, func(t *testing.T, g *gkMade) {
		g.runsIn(t, "%1", g.id, agentNamed(g.m.tree, g.name).Process.TmuxPID)
		g.inItsProject(t)
	})
}

func TestCloseStartsTheAgentAgainInItsMadeWorktreeAndProject(t *testing.T) {
	eachSharedRepo(t, func(t *testing.T, g *gkMade) {
		g.runsIn(t, "%1", g.id, agentNamed(g.m.tree, g.name).Process.TmuxPID)
		g.ask(t)
		done := gkScreen(t, "turn-wrapup-answer")
		g.show(t, gkScreen(t, "turn-thinking"))
		g.show(t, done)
		g.show(t, done)
		g.show(t, done)
		if g.stops != 1 || len(g.starts) != 1 {
			t.Fatalf("stops %d, starts %v, notice %q", g.stops, g.starts, g.m.notice)
		}
		parts := strings.Fields(g.starts[0])
		if len(parts) != 3 || parts[0] != g.at || !tmuxdesk.NamedSessionID(programs.ByID(programs.IDGrok), parts[2]) || parts[2] == g.id {
			t.Fatalf("start %q", g.starts[0])
		}
		g.runsIn(t, gkNewPane, parts[2], gkNewPID)
		g.inItsProject(t)
	})
}

func TestCloseStopsItsAgentOnlyOnceAStartUnderWayIsThrough(t *testing.T) {
	c := newGKCloseEnv(t)
	c.ask(t)
	done := gkScreen(t, "turn-wrapup-answer")
	c.show(t, gkScreen(t, "turn-thinking"))
	c.m.agents.Inner().StartingAgent = true
	for i := 0; i < 3; i++ {
		c.show(t, done)
	}
	if c.stops != 0 || len(c.starts) != 0 || c.m.closing.phase != closeWaiting || !strings.Contains(c.m.notice, "it is stopped once the agent that is starting now has started") {
		t.Fatalf("stops %d, starts %v, phase %v, notice %q", c.stops, c.starts, c.m.closing.phase, c.m.notice)
	}
	c.m.agents.Inner().StartingAgent = false
	c.show(t, done)
	c.show(t, done)
	if c.stops != 1 || len(c.starts) != 1 || c.m.closing.phase != closeNone {
		t.Errorf("stops %d, starts %v, phase %v, notice %q", c.stops, c.starts, c.m.closing.phase, c.m.notice)
	}
}
