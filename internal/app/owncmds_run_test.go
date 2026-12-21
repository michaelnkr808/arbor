package app

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/hooks"
)

// ownJobIn is a job that runs script in a new folder.
func ownJobIn(t *testing.T, key, script string, timeout time.Duration) ownJob {
	t.Helper()
	return ownJob{Key: key, Script: script, Dir: t.TempDir(), Env: os.Environ(), Timeout: timeout}
}

// runClaimed claims a job's key and runs it.
func runClaimed(t *testing.T, r *ownRunner, j ownJob) ownResult {
	t.Helper()
	if !r.claim(j.Key) {
		t.Fatalf("%s could not be claimed", j.Key)
	}
	return r.run(j)
}

// gone reports whether the process pid has ended, waiting up to 3 s.
func gone(pid int) bool {
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if syscall.Kill(pid, 0) != nil {
			return true
		}
	}
	return false
}

// pidIn waits for a file holding a process id.
func pidIn(t *testing.T, path string) int {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if b, err := os.ReadFile(path); err == nil {
			if pid, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil {
				return pid
			}
		}
	}
	t.Fatalf("no pid in %s", path)
	return 0
}

// The variables a command gets: the AI key variables are gone (as for the
// hooks), Arbor's own value of an ARBOR_ variable is replaced, and each is
// there once.
func TestOwnCommandEnvironment(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "sk-must-not-reach")
	t.Setenv("ARBOR_ARG", "stale")
	t.Setenv("OWN_KEEP", "kept")
	tg := ownTarget{agent: "head", dir: "/w/head", branch: "arbor/x", session: "head", pane: "%3", conversation: "c-1",
		state: "needs you", project: "Arbor", projectDir: "/w"}
	env := ownEnv(hooks.CleanEnv(), ownVars(tg, "/home/arbor", "fresh words"))
	j := ownJobIn(t, "k", "env", 5*time.Second)
	j.Env = env
	res := runClaimed(t, &ownRunner{}, j)
	out := string(res.Out.Head)
	if res.Err != nil || res.ErrStart != nil {
		t.Fatalf("res = %+v", res)
	}
	for _, want := range []string{"ARBOR_AGENT_NAME=head", "ARBOR_AGENT_DIR=/w/head", "ARBOR_AGENT_BRANCH=arbor/x",
		"ARBOR_AGENT_TMUX_SESSION=head", "ARBOR_AGENT_TMUX_PANE=%3", "ARBOR_AGENT_CONVERSATION=c-1",
		"ARBOR_AGENT_STATE=needs you", "ARBOR_PROJECT=Arbor", "ARBOR_PROJECT_DIR=/w", "ARBOR_HOME=/home/arbor",
		"ARBOR_ARG=fresh words", "OWN_KEEP=kept"} {
		if strings.Count(out, "\n"+want+"\n") != 1 && !strings.HasPrefix(out, want+"\n") {
			t.Errorf("%q is not there once:\n%s", want, out)
		}
	}
	if strings.Contains(out, "ANTHROPIC_API_KEY") || strings.Contains(out, "stale") {
		t.Errorf("a key or Arbor's own ARBOR_ARG reached the command:\n%s", out)
	}
	// A command for a project has the agent's variables empty.
	p := ownVars(ownTarget{dir: "/w", project: "Arbor", projectDir: "/w"}, "/h", "")
	if p[0] != "" || p[1] != "" {
		t.Errorf("a project's command got an agent: %q", p)
	}
}

// It runs in its folder with nothing on its standard input.
func TestOwnCommandRunsInItsFolderWithNoInput(t *testing.T) {
	j := ownJobIn(t, "k", "pwd; cat; echo end", 5*time.Second)
	res := runClaimed(t, &ownRunner{}, j)
	real, _ := filepath.EvalSymlinks(j.Dir)
	if res.Err != nil || res.Out.firstLine() != real || res.Out.lastLine() != "end" {
		t.Errorf("res = %+v, output %q, want %s then end", res, res.Out.text(), real)
	}
}

func TestOwnCommandExitAndLines(t *testing.T) {
	res := runClaimed(t, &ownRunner{}, ownJobIn(t, "k", "echo first; echo; echo last-words; exit 3", 5*time.Second))
	if res.Exit != 3 || res.Err == nil || res.TimedOut || res.Out.firstLine() != "first" || res.Out.lastLine() != "last-words" {
		t.Errorf("res = %+v", res)
	}
	j := ownJobIn(t, "k", "true", time.Second)
	j.Dir = filepath.Join(j.Dir, "gone")
	if res := runClaimed(t, &ownRunner{}, j); res.ErrStart == nil || !strings.Contains(res.ErrStart.Error(), "folder is gone") {
		t.Errorf("a gone folder: %+v", res)
	}
}

// A command that prints without end keeps only its start and its end.
func TestOwnCommandOutputIsCut(t *testing.T) {
	res := runClaimed(t, &ownRunner{}, ownJobIn(t, "k", "i=0; while [ $i -lt 3000 ]; do echo line-$i-xxxxxxxxxxxxxxxxxxxxxxxxxxxxxx; i=$((i+1)); done; echo LAST", 20*time.Second))
	if res.Err != nil || len(res.Out.Head) != ownHeadMax || len(res.Out.Tail) != ownTailMax || res.Out.Total < 100000 {
		t.Fatalf("head %d tail %d total %d err %v", len(res.Out.Head), len(res.Out.Tail), res.Out.Total, res.Err)
	}
	text := res.Out.text()
	if res.Out.firstLine() != "line-0-xxxxxxxxxxxxxxxxxxxxxxxxxxxxxx" || res.Out.lastLine() != "LAST" || !strings.Contains(text, " bytes left out …") {
		t.Errorf("first %q last %q", res.Out.firstLine(), res.Out.lastLine())
	}
}

// The time limit ends the whole process group, what the script started in
// the background too.
func TestOwnCommandTimeoutEndsItsProcessGroup(t *testing.T) {
	j := ownJobIn(t, "k", "", 500*time.Millisecond)
	pidFile := filepath.Join(j.Dir, "child")
	j.Script = "sleep 30 & echo $! > child; echo started; sleep 30"
	start := time.Now()
	res := runClaimed(t, &ownRunner{}, j)
	if !res.TimedOut || res.Out.firstLine() != "started" || time.Since(start) > 10*time.Second {
		t.Errorf("res = %+v after %v", res, time.Since(start))
	}
	if pid := pidIn(t, pidFile); !gone(pid) {
		_ = syscall.Kill(pid, syscall.SIGKILL)
		t.Errorf("the background child %d outlived the time limit", pid)
	}
}

// The same key never runs twice at once; once the run ends it may again.
func TestOwnCommandNeverRunsTwiceAtOnce(t *testing.T) {
	r := &ownRunner{}
	if !r.claim("lint\x00claude:a") || r.claim("lint\x00claude:a") || !r.busy("lint\x00claude:a") {
		t.Fatal("the second claim of a running key was taken")
	}
	if !r.claim("lint\x00claude:b") || !r.claim("test\x00claude:a") {
		t.Error("another agent or another command was refused")
	}
	j := ownJobIn(t, "lint\x00claude:a", "true", time.Second)
	r.run(j)
	if r.busy(j.Key) || !r.claim(j.Key) {
		t.Error("the key stayed taken after its run")
	}
}

// Quitting ends every run's whole process group and refuses new runs.
func TestOwnCommandsEndWhenArborQuits(t *testing.T) {
	r := &ownRunner{}
	j := ownJobIn(t, "k", "sleep 30 & echo $! > child; sleep 30", time.Minute)
	done := make(chan ownResult, 1)
	if !r.claim(j.Key) {
		t.Fatal("claim")
	}
	go func() { done <- r.run(j) }()
	child := pidIn(t, filepath.Join(j.Dir, "child"))
	start := time.Now()
	r.stop()
	select {
	case res := <-done:
		if !res.Quit {
			t.Errorf("res = %+v", res)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the run did not end on stop")
	}
	if time.Since(start) > ownStopWait {
		t.Errorf("stop took %v", time.Since(start))
	}
	if !gone(child) {
		_ = syscall.Kill(child, syscall.SIGKILL)
		t.Errorf("the background child %d outlived Arbor", child)
	}
	if r.claim("other") {
		t.Error("a run was taken after quitting")
	}
}
