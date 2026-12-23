package tmuxdesk

import (
	"context"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
)

type foundShell struct {
	t      *testing.T
	d      *Desk
	socket string
	pane   string
	pid    int
}

func newFoundShell(t *testing.T, env ...string) *foundShell {
	t.Helper()
	path, err := exec.LookPath("tmux")
	if err != nil {
		t.Skip("tmux is not installed")
	}
	f := &foundShell{t: t, socket: fmt.Sprintf("arbor-below-%d", rand.Intn(1_000_000))}
	f.d = New()
	f.d.Socket, f.d.TmuxBin = f.socket, path
	f.d.Getenv = func(string) string { return "" }
	f.d.PollEvery, f.d.quitShow, f.d.quitEnd = 50*time.Millisecond, 2*time.Second, 2*time.Second
	t.Cleanup(func() {
		out, _ := exec.Command(path, "-L", f.socket, "list-sessions", "-F", "#{session_name}").Output()
		for _, name := range strings.Fields(string(out)) {
			_ = exec.Command(path, "-L", f.socket, "kill-session", "-t", "="+name).Run()
		}
	})
	f.run("new-session", "-d", "-s", "base", "sleep", "300")
	shell := []string{"/bin/sh", "-i"}
	if zsh, err := exec.LookPath("zsh"); err == nil {
		shell = []string{zsh, "-f"}
	} else if bash, err := exec.LookPath("bash"); err == nil {
		shell = []string{bash, "--norc", "--noprofile", "-i"}
	}
	args := []string{"new-session", "-d", "-s", "keen", "-x", "120", "-y", "40", "-P", "-F", "#{pane_id} #{pane_pid}"}
	for _, e := range env {
		args = append(args, "-e", e)
	}
	pane, pid, _ := strings.Cut(f.run(append(args, shell...)...), " ")
	f.pane = pane
	f.pid, _ = strconv.Atoi(pid)
	time.Sleep(300 * time.Millisecond)
	return f
}

func (f *foundShell) run(args ...string) string {
	f.t.Helper()
	cmd := exec.Command(f.d.TmuxBin, append([]string{"-L", f.socket, "-f", "/dev/null"}, args...)...)
	cmd.Env = append(cleanEnv(), "TMUX=", "TMUX_PANE=")
	out, err := cmd.CombinedOutput()
	if err != nil {
		f.t.Fatalf("tmux %v: %v %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (f *foundShell) typed(line string) {
	f.t.Helper()
	f.run("send-keys", "-t", f.pane, "-l", line)
	f.run("send-keys", "-t", f.pane, "Enter")
}

func (f *foundShell) find(k programs.Kind, want string) FoundAgent {
	f.t.Helper()
	var found FoundAgent
	var why string
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		var err error
		if found, why, err = f.d.FindAgent(context.Background(), "keen", f.pane, k); err != nil {
			f.t.Fatal(err)
		}
		if why == want {
			return found
		}
	}
	f.t.Fatalf("found %+v, why %q, want %q; screen:\n%s", found, why, want, f.run("capture-pane", "-p", "-t", f.pane))
	return found
}

func (f *foundShell) shellStays() {
	f.t.Helper()
	if syscall.Kill(f.pid, 0) != nil || f.run("display-message", "-p", "-t", f.pane, "#{session_name} #{pane_pid}") != "keen "+strconv.Itoa(f.pid) {
		f.t.Fatal("the shell or its pane was ended")
	}
}

func TestAnAgentIsFoundBelowItsShellAndBelowItsWrapper(t *testing.T) {
	k := programs.ByID(programs.IDCodex)
	native := namedSleep(t, "codex")
	script := filepath.Join(t.TempDir(), "codex")
	if err := os.WriteFile(script, []byte("#!/bin/sh\n"+native+" 300\ntrue\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	f := newFoundShell(t)
	f.find(k, "no Codex process runs in its pane now")
	f.typed(script)
	found := f.find(k, "")
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		argv, _ := readArgv(found.PID)
		if len(argv) == 2 && argv[0] == native {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("found %+v running %q, want the program below its wrapper", found, argv)
		}
		found = f.find(k, "")
	}
	if !found.Shell || found.PanePID != f.pid || found.PID == f.pid {
		t.Fatalf("found %+v below shell %d", found, f.pid)
	}
	if _, err := f.d.EndFound(context.Background(), "keen", f.pane, found, k); err != nil {
		t.Fatal(err)
	}
	if syscall.Kill(found.PID, 0) == nil {
		t.Error("the agent still runs")
	}
	f.shellStays()
	f.find(k, "no Codex process runs in its pane now")
	if _, err := f.d.EndFound(context.Background(), "keen", f.pane, found, k); err == nil {
		t.Error("an agent that is gone was ended again")
	}
	if _, err := f.d.EndFound(context.Background(), "keen", f.pane, FoundAgent{PanePID: f.pid, PID: f.pid}, k); err == nil {
		t.Error("a shell was ended as if it were the agent")
	}
	f.shellStays()
}

func TestAnAgentThatCantBeToldApartIsNotFound(t *testing.T) {
	k := programs.ByID(programs.IDCodex)
	native := namedSleep(t, "codex")
	for line, why := range map[string]string{
		native + " 300 &":                    "no Codex process runs in its pane now",
		native + " 300 | " + native + " 300": "more than one Codex process runs in its pane",
	} {
		f := newFoundShell(t)
		f.typed(line)
		for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(50 * time.Millisecond) {
			parents, err := f.d.ParentTable(context.Background())
			if err == nil && hasChild(parents, f.pid) {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("nothing started below the shell")
			}
		}
		time.Sleep(300 * time.Millisecond)
		f.find(k, why)
	}
}

func TestAnAgentTypedInAShellQuitsItsOwnWayAndTheShellStays(t *testing.T) {
	screens, err := filepath.Abs(filepath.Join("testdata", "opencode"))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		id, source string
		stays      bool
		env        []string
	}{
		{programs.IDOpenCode, "fakeopencode", false, []string{"STANDIN_SCREENS=" + screens, "STANDIN_START=home-empty-120"}},
		{programs.IDOpenCode, "fakeopencode", true, []string{"STANDIN_SCREENS=" + screens, "STANDIN_START=home-empty-120", "STANDIN_STAY=1"}},
		{programs.IDMuse, "fakemuse", false, nil},
	} {
		t.Run(fmt.Sprintf("%s stays %v", c.id, c.stays), func(t *testing.T) {
			k := programs.ByID(c.id)
			bin := filepath.Join(t.TempDir(), k.Process())
			if out, err := exec.Command("go", "build", "-o", bin, "./testdata/"+c.source).CombinedOutput(); err != nil {
				t.Fatalf("building the stand-in: %v %s", err, out)
			}
			f := newFoundShell(t, append(c.env, "STANDIN_DIR="+t.TempDir(), "STANDIN_LOG="+filepath.Join(t.TempDir(), "keys.log"))...)
			f.typed(bin)
			found := f.find(k, "")
			ready := ""
			for deadline := time.Now().Add(15 * time.Second); ; time.Sleep(100 * time.Millisecond) {
				why, ok := f.d.quitCheck(context.Background(), f.pane, k.Quit())
				if ready = why; ok && why == "" {
					break
				}
				if time.Now().After(deadline) {
					t.Fatalf("the stand-in is not idle: %q\n%s", ready, f.run("capture-pane", "-p", "-t", f.pane))
				}
			}
			try, err := f.d.EndFound(context.Background(), "keen", f.pane, found, k)
			if err != nil || !try.Entered || try.Quit == c.stays {
				t.Errorf("try %+v, err %v", try, err)
			}
			if syscall.Kill(found.PID, 0) == nil {
				t.Error("the agent still runs")
			}
			f.shellStays()
		})
	}
}
