package agentsview

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/crew"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// These tests are the programs a poll no longer starts: git for worker
// folders nothing shows, and one ps per adopted agent. Each counts the real
// program through a stand-in of the same name first on PATH that logs its
// call and runs the real one.

// countCalls puts a stand-in for program first on PATH that logs each call
// and runs the real program, and returns the log.
func countCalls(t *testing.T, program string) string {
	t.Helper()
	real, err := exec.LookPath(program)
	if err != nil {
		t.Skip(program + " is not installed")
	}
	dir := t.TempDir()
	log := filepath.Join(dir, program+".log")
	script := "#!/bin/sh\necho \"$*\" >> " + log + "\nexec " + real + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(dir, program), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return log
}

// workerFolders makes the project a repository with a worker folder for each
// name (<project>/.claude/worktrees/agent-<name>), each with one changed file.
func makeWorkerFolders(t *testing.T, project string, names ...string) []string {
	t.Helper()
	gitIn(t, project, "init", "-q")
	if err := os.WriteFile(filepath.Join(project, "f.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, project, "add", "f.txt")
	gitIn(t, project, "commit", "-q", "-m", "start")
	var dirs []string
	for _, name := range names {
		dir := filepath.Join(project, ".claude", "worktrees", "agent-"+name)
		gitIn(t, project, "worktree", "add", "-q", "-b", "worktree-agent-"+name, dir)
		if err := os.WriteFile(filepath.Join(dir, "f.txt"), []byte("changed\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		dirs = append(dirs, dir)
	}
	return dirs
}

func folderOf(t *testing.T, s *State, projectID, dir string) WorkerWorktree {
	t.Helper()
	for _, w := range s.agents.Worktrees[projectID] {
		if w.Dir == dir {
			return w
		}
	}
	t.Fatalf("no folder %s in %+v", dir, s.agents.Worktrees[projectID])
	return WorkerWorktree{}
}

// A worker folder no row shows is listed (its row comes back with
// :worktrees, and a worker that claims it is matched to it) without starting
// git; :worktrees brings back the count at the next read.
func TestAFolderNothingShowsStartsNoGit(t *testing.T) {
	r := newPollRig(t)
	dirs := makeWorkerFolders(t, r.web.Path, "old1", "old2")
	log := countCalls(t, "git")
	r.poll(t)
	if n := lineCount(t, log); n != 0 {
		t.Fatalf("a poll ran git %d times for folders nothing shows", n)
	}
	for _, dir := range dirs {
		if w := folderOf(t, r.s, r.web.ID, dir); w.Known || w.Branch != "worktree-agent-"+filepath.Base(dir)[len("agent-"):] {
			t.Errorf("folder %s = %+v, want its branch and no count", dir, w)
		}
	}
	r.s.agents.ShowWorktrees = true
	r.poll(t)
	r.poll(t)
	if lineCount(t, log) == 0 {
		t.Fatal("with :worktrees on, the read ran no git")
	}
	for _, dir := range dirs {
		if w := folderOf(t, r.s, r.web.ID, dir); !w.Known || w.Changed != 1 {
			t.Errorf("with :worktrees on, folder %s = %+v, want 1 changed file", dir, w)
		}
	}
}

// The folder of a listed worker is counted at every read, so its row's count
// follows the worker's commits and edits; the others are not.
func TestAWorkersFolderIsCountedAtEveryRead(t *testing.T) {
	r := newPollRig(t)
	dirs := makeWorkerFolders(t, r.web.Path, "w1", "old")
	r.s.agents.Crews = map[string]crew.Lead{"lead": {Workers: []crew.Worker{{ID: "w1", Description: "a task"}}}}
	log := countCalls(t, "git")
	r.poll(t)
	if w := folderOf(t, r.s, r.web.ID, dirs[0]); !w.Known || w.Changed != 1 {
		t.Fatalf("the worker's folder = %+v, want 1 changed file", w)
	}
	if w := folderOf(t, r.s, r.web.ID, dirs[1]); w.Known {
		t.Errorf("the leftover folder was counted: %+v", w)
	}
	calls, _ := os.ReadFile(log)
	if strings.Contains(string(calls), "agent-old") {
		t.Errorf("git ran in the leftover folder:\n%s", calls)
	}
	if err := os.WriteFile(filepath.Join(dirs[0], "g.txt"), []byte("new\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dirs[0], "add", "g.txt")
	gitIn(t, dirs[0], "commit", "-q", "-m", "more")
	r.poll(t)
	r.poll(t)
	if w := folderOf(t, r.s, r.web.ID, dirs[0]); !w.Known || w.Changed != 2 {
		t.Errorf("after the worker's commit its folder = %+v, want 2 changed files", w)
	}
}

// The adoption check reads the start time of every outside agent's process in
// one ps, after every launch was read, not one ps per agent.
func TestTheAdoptionCheckAsksPsOnce(t *testing.T) {
	cards := t.TempDir()
	ws := workspace.Open(t.TempDir())
	outside := map[string]OutsideSession{}
	tm := tmuxResult{Ok: true, Names: map[string]string{}, Panes: map[string]string{}, Own: "arbor"}
	for i := 0; i < 3; i++ {
		cmd := exec.Command("sleep", "60")
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
		pid := cmd.Process.Pid
		start, err := claudecode.PSStart(pid)
		if err != nil {
			t.Fatal(err)
		}
		id, session, pane := "term-"+strconv.Itoa(i), "web-"+strconv.Itoa(i), "%"+strconv.Itoa(40+i)
		text := `{"pid":` + strconv.Itoa(pid) + `,"sessionId":"conv-` + id + `","cwd":"/","procStart":"` + start +
			`","kind":"interactive","tmux":"` + session + `:@1.` + pane + `","status":"idle"}`
		if err := os.WriteFile(filepath.Join(cards, strconv.Itoa(pid)+".json"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		outside[id] = OutsideSession{PID: pid, ProcStart: start, SessionID: "conv-" + id, Cwd: "/", TmuxSession: session, Pane: pane}
		tm.Names[id], tm.Panes[id] = session, pane
	}
	in := recogniseInput{ws: ws, cardsDir: cards, argv: func(int) ([]string, error) { return []string{"claude"}, nil }}
	log := countCalls(t, "ps")
	got := recogniseOwn(in, outside, nil, tm, map[string]workspace.Project{})
	if len(got) != 3 {
		t.Fatalf("recognised %d of 3 outside agents: %+v", len(got), got)
	}
	if n := lineCount(t, log); n != 1 {
		t.Errorf("the check ran ps %d times for 3 agents, want 1", n)
	}
}
