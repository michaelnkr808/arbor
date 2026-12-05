package tmuxdesk

import (
	"context"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A fork started in a real (private) tmux server keeps a trailing ";" in its
// instruction and does not inherit Claude Code's variables from the server's
// own environment, even though Arbor's environment is clean.
func TestForkInARealTmuxKeepsTheInstructionAndStripsServerEnv(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux is not installed")
	}
	socket := fmt.Sprintf("arbor-forktest-%d", rand.Intn(1_000_000))
	dir := t.TempDir()
	stub := filepath.Join(dir, "claude-stub.sh")
	args, envf := filepath.Join(dir, "args"), filepath.Join(dir, "env")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > '" + args + "'\nenv > '" + envf + ".tmp'\nmv '" + envf + ".tmp' '" + envf + "'\nsleep 20\n"
	if err := os.WriteFile(stub, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = exec.Command("tmux", "-L", socket, "kill-server").Run() })

	// The server is started with Claude Code's variables in its environment.
	base := exec.Command("tmux", "-L", socket, "-f", "/dev/null", "new-session", "-d", "-s", "base", "sleep", "60")
	base.Env = append(cleanEnv(), "TMUX=", "CLAUDE_PID=4242", "CLAUDE_EFFORT=medium", "CLAUDE_CODE_SESSION_ID=abc", "AI_AGENT=x", "KEEP_ME=1")
	if out, err := base.CombinedOutput(); err != nil {
		t.Fatalf("starting the server: %v %s", err, out)
	}

	d := New()
	d.Socket, d.ClaudeBin = socket, stub
	d.Getenv = func(string) string { return "" }
	d.Timeout, d.StartTimeout = 10*time.Second, 10*time.Second
	for _, instr := range []string{"do the thing;", `ends with a backslash-semicolon \;`, "plain"} {
		if _, err := d.Start(context.Background(), StartOptions{Name: "fk", Dir: dir, Fork: &ForkOptions{From: "parent-1", Instruction: instr}}); err != nil {
			t.Fatalf("%q: %v", instr, err)
		}
		var got []string
		waitFor(t, "the stand-in to run", 10*time.Second, func() bool {
			b, err := os.ReadFile(args)
			got = strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
			_, envErr := os.Stat(envf)
			return err == nil && envErr == nil
		})
		if last := got[len(got)-1]; last != instr {
			t.Errorf("instruction %q arrived as %q (args %q)", instr, last, got)
		}
		env, _ := os.ReadFile(envf)
		for _, bad := range []string{"CLAUDE_PID=", "CLAUDE_EFFORT=", "CLAUDE_CODE_SESSION_ID=", "AI_AGENT="} {
			if strings.Contains("\n"+string(env), "\n"+bad) {
				t.Errorf("%s reached the child from the server's environment", bad)
			}
		}
		if !strings.Contains(string(env), "KEEP_ME=1") {
			t.Error("an ordinary variable was stripped")
		}
		_ = os.Remove(args)
		_ = os.Remove(envf)
		_ = exec.Command("tmux", "-L", socket, "kill-session", "-t", "=fk").Run()
	}
}
