package tmuxdesk

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The live test talks to the real tmux and the real claude. It runs only when
// ARBOR_LIVE_TMUX=1. It uses two private tmux servers (their own sockets, named
// arbor-live-*), so it never sees or touches the owner's tmux sessions:
// "inner" holds the agents; "outer" stands in for the terminal window that an
// Arbor outside tmux would run in. claude is only started, never given a
// prompt, so it uses no subscription quota. Both servers are killed at the end.

func liveTmux(t *testing.T, socket string, args ...string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "tmux", append([]string{"-L", socket}, args...)...)
	cmd.Env = append(cleanEnv(), "TMUX=") // never inherit the owner's tmux
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("tmux %v: %v\n%s", args, err, out)
	}
	return string(out)
}

// liveSetup returns a Desk on a private socket and registers the cleanup.
func liveSetup(t *testing.T) (*Desk, string) {
	t.Helper()
	if os.Getenv("ARBOR_LIVE_TMUX") != "1" {
		t.Skip("set ARBOR_LIVE_TMUX=1 to run the live tmux test")
	}
	socket := fmt.Sprintf("arbor-live-%d", rand.Intn(1_000_000))
	d := New()
	d.Socket = socket
	d.Getenv = func(string) string { return "" } // behave like Arbor outside tmux
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = exec.CommandContext(ctx, "tmux", "-L", socket, "kill-server").Run()
		_ = exec.CommandContext(ctx, "tmux", "-L", socket+"-out", "kill-server").Run()
	})
	return d, socket
}

func waitFor(t *testing.T, what string, within time.Duration, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(within)
	for time.Now().Before(deadline) {
		if ok() {
			return
		}
		time.Sleep(300 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

// TestLiveStandIns checks Start's environment handling and the ancestry walk
// with a `sleep` stand-in, including a program running under a shell.
func TestLiveStandIns(t *testing.T) {
	d, socket := liveSetup(t)
	ctx := context.Background()
	dir := t.TempDir()

	// A tmux server that already has key variables in its own environment
	// (like one started from a shell that exported them).
	keeper := exec.Command("tmux", "-L", socket, "-f", "/dev/null", "new-session", "-d", "-s", "keeper", "sleep", "900")
	keeper.Env = append(os.Environ(), "TMUX=", "ANTHROPIC_API_KEY=not-real", "OPENAI_API_KEY=not-real")
	if out, err := keeper.CombinedOutput(); err != nil {
		t.Fatalf("keeper: %v %s", err, out)
	}

	// Stand-in "claude" 1: writes its environment NAMES, then becomes sleep.
	envFile := filepath.Join(dir, "env.txt")
	direct := filepath.Join(dir, "direct.sh")
	script := "#!/bin/sh\nenv | cut -d= -f1 > " + envFile + "\nexec sleep 900\n"
	if err := os.WriteFile(direct, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	d.ClaudeBin = direct
	if _, err := d.Start(ctx, StartOptions{Name: "arbor-live-direct", Dir: dir}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "env file", 10*time.Second, func() bool { _, err := os.Stat(envFile); return err == nil })
	data, _ := os.ReadFile(envFile)
	for _, k := range []string{"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "OPENAI_API_KEY", "GEMINI_API_KEY", "GOOGLE_API_KEY", "CODEX_API_KEY", "CLAUDE_CODE_USE_BEDROCK", "CLAUDE_CODE_USE_VERTEX", "CLAUDE_CODE_USE_FOUNDRY"} {
		if strings.Contains(string(data)+"\n", "\n"+k+"\n") {
			t.Errorf("the new session's program has %s", k)
		}
	}

	// Name clash: starting the same name again gives -2.
	again, err := d.Start(ctx, StartOptions{Name: "arbor-live.direct", Dir: dir})
	if err != nil || again != "arbor-live-direct-2" {
		t.Errorf("second Start = %q %v, want arbor-live-direct-2", again, err)
	}

	// Stand-in 2: a shell that runs sleep as a child (a program under a shell).
	pidFile := filepath.Join(dir, "child.pid")
	shelled := filepath.Join(dir, "shelled.sh")
	script = "#!/bin/sh\nsleep 900 &\necho $! > " + pidFile + "\nwait\n"
	if err := os.WriteFile(shelled, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	d.ClaudeBin = shelled
	shName, err := d.Start(ctx, StartOptions{Name: "arbor-live-shell", Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "child pid file", 10*time.Second, func() bool {
		b, err := os.ReadFile(pidFile)
		return err == nil && strings.TrimSpace(string(b)) != ""
	})
	b, _ := os.ReadFile(pidFile)
	childPID, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	if got, ok := d.Resolve(ctx, childPID); !ok || got != shName {
		t.Errorf("Resolve(child under a shell) = %q %v, want %q", got, ok, shName)
	}
	// A process outside tmux (this test) must not match.
	if got, ok := d.Resolve(ctx, os.Getpid()); ok {
		t.Errorf("the test process resolved to %q", got)
	}

	sessions, err := d.Sessions(ctx)
	if err != nil || len(sessions) != 4 { // keeper, direct, direct-2, shell
		t.Errorf("Sessions = %+v %v, want 4 sessions", sessions, err)
	}
}

// claudeAgent is the part of `claude agents --json` that the test reads.
type claudeAgent struct {
	PID  int    `json:"pid"`
	Cwd  string `json:"cwd"`
	Kind string `json:"kind"`
}

// TestLiveClaude starts a real interactive claude in a tmux session, maps its
// pid back to the session, jumps in and back out, and quits claude from inside.
func TestLiveClaude(t *testing.T) {
	d, socket := liveSetup(t)
	ctx := context.Background()
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	prompt := filepath.Join(t.TempDir(), "prompt.md")
	if err := os.WriteFile(prompt, []byte("You are a throwaway test agent.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := exec.LookPath("claude"); err != nil {
		t.Skip("claude is not installed")
	}

	name, err := d.Start(ctx, StartOptions{Name: "arbor-live-claude", Dir: repo, PromptFile: prompt})
	if err != nil {
		t.Fatal(err)
	}

	// Find the claude process of that session in `claude agents --json`.
	var agentPID int
	waitFor(t, "claude in the agents list", 60*time.Second, func() bool {
		cmd := exec.Command("claude", "agents", "--json", "--all")
		cmd.Env = cleanEnv()
		out, err := cmd.Output()
		if err != nil {
			return false
		}
		var agents []claudeAgent
		if json.Unmarshal(out, &agents) != nil {
			return false
		}
		// One pane list and one process snapshot per round, however many agents.
		owners, err := d.PaneOwners(ctx)
		if err != nil {
			return false
		}
		parents, err := d.ParentTable(ctx)
		if err != nil {
			return false
		}
		for _, a := range agents {
			if a.Kind != "interactive" || a.PID == 0 {
				continue
			}
			if session, ok := ResolveIn(owners, parents, a.PID); ok && session == name {
				agentPID = a.PID
				return true
			}
		}
		return false
	})
	t.Logf("claude pid %d resolved to session %s", agentPID, name)

	// Quit claude from inside its session.
	liveTmux(t, socket, "send-keys", "-t", name, "/exit", "Enter")
	waitFor(t, "session to end", 30*time.Second, func() bool {
		sessions, _ := d.Sessions(ctx)
		for _, s := range sessions {
			if s.Name == name {
				return false
			}
		}
		return true
	})
}
