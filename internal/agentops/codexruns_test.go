package agentops

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func TestTheAlreadyRunningCheckFindsArborsOwnCodexStartLine(t *testing.T) {
	t.Setenv("COLUMNS", "40")
	dir := filepath.Join(t.TempDir(), strings.Repeat("a long folder name ", 6))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	node := filepath.Join(dir, "node")
	if err := os.Symlink("/bin/sh", node); err != nil {
		t.Fatal(err)
	}
	codex := filepath.Join(dir, "codex")
	if err := os.WriteFile(codex, []byte("sleep 600\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	id := "019b2c3d-4e5f-7a8b-9c0d-1e2f3a4b5c70"
	argv := resumeArgs(id)
	cmd := exec.Command(node, append([]string{codex}, argv[2:]...)...)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	k := programs.ByProgram(tmuxdesk.ProgramCodex)
	for i := 0; i < 100; i++ {
		if got, err := tmuxdesk.ProcessArgv(cmd.Process.Pid); err == nil && k.Resumes(got, id) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if got := CodexConversationRuns(context.Background(), id); len(got) != 1 || got[0].PID != cmd.Process.Pid || !got[0].Exact {
		t.Errorf("found %v, want %d", got, cmd.Process.Pid)
	}
	if got := CodexConversationRuns(context.Background(), "019b2c3d-4e5f-7a8b-9c0d-1e2f3a4b5c71"); len(got) != 0 {
		t.Errorf("another conversation found %v", got)
	}
	was := processArgv
	processArgv = func(int) ([]string, error) { return nil, errors.New("unreadable") }
	t.Cleanup(func() { processArgv = was })
	if got := CodexConversationRuns(context.Background(), id); len(got) != 1 || got[0].PID != cmd.Process.Pid || got[0].Exact {
		t.Errorf("with its argument list unreadable: found %v, want %d", got, cmd.Process.Pid)
	}
	if !slices.Contains(psEnv(), "LC_ALL=C") || slices.ContainsFunc(psEnv(), func(kv string) bool { return strings.HasPrefix(kv, "COLUMNS=") }) {
		t.Errorf("ps runs with %q", psEnv())
	}
}

func TestTheAlreadyRunningCheckCountsAnNpmLauncherAndItsNativeCodexOnce(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "main.go")
	if err := os.WriteFile(src, []byte("package main\n\nimport \"time\"\n\nfunc main() { time.Sleep(10 * time.Minute) }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	native := filepath.Join(dir, "vendor", "aarch64-apple-darwin", "bin", "codex")
	build := exec.Command(filepath.Join(runtime.GOROOT(), "bin", "go"), "build", "-o", native, src)
	build.Dir = dir
	build.Env = append(os.Environ(), "GO111MODULE=off", "GOFLAGS=")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("building the stand-in native codex: %v\n%s", err, out)
	}
	node := filepath.Join(dir, "node")
	if err := os.Symlink("/bin/sh", node); err != nil {
		t.Fatal(err)
	}
	launcher := filepath.Join(dir, "bin", "codex")
	if err := os.MkdirAll(filepath.Dir(launcher), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(launcher, []byte("\""+native+"\" \"$@\" &\nwait\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	id := "019b2c3d-4e5f-7a8b-9c0d-1e2f3a4b5c72"
	argv := resumeArgs(id)
	cmd := exec.Command(node, append([]string{launcher}, argv[2:]...)...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL); _ = cmd.Wait() })
	for i := 0; i < 150 && !childRuns(t, cmd.Process.Pid, id); i++ {
		time.Sleep(20 * time.Millisecond)
	}
	if !childRuns(t, cmd.Process.Pid, id) {
		t.Fatal("the native codex never started under its launcher")
	}
	got := CodexConversationRuns(context.Background(), id)
	if len(got) != 1 || got[0].PID != cmd.Process.Pid || !got[0].Exact {
		t.Errorf("found %+v, want the launcher %d once", got, cmd.Process.Pid)
	}
}

func childRuns(t *testing.T, parent int, id string) bool {
	t.Helper()
	out, err := exec.Command("ps", "-A", "-o", "pid=,ppid=").Output()
	if err != nil {
		t.Fatal(err)
	}
	k := programs.ByProgram(tmuxdesk.ProgramCodex)
	for _, l := range strings.Split(string(out), "\n") {
		f := strings.Fields(l)
		if len(f) != 2 || f[1] != strconv.Itoa(parent) {
			continue
		}
		pid, _ := strconv.Atoi(f[0])
		if argv, err := tmuxdesk.ProcessArgv(pid); err == nil && k.Resumes(argv, id) && filepath.Base(argv[0]) == "codex" {
			return true
		}
	}
	return false
}
