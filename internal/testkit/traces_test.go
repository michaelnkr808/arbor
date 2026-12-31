package testkit

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

func tmuxOn(t *testing.T, socket string, env []string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.Command("tmux", append([]string{"-L", socket, "-f", "/dev/null"}, args...)...)
	cmd.Env = append(append(os.Environ(), "TMUX=", "TMUX_PANE="), env...)
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func needTmux(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Fatal("tmux is not installed")
	}
}

func shortFolder(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "artt")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

func TestAnInteractiveShellWritesNoHistory(t *testing.T) {
	needTmux(t)
	for _, shell := range []string{"/bin/sh", "bash", "zsh"} {
		t.Run(filepath.Base(shell), func(t *testing.T) {
			path, err := exec.LookPath(shell)
			if err != nil {
				if shell == "zsh" && runtime.GOOS != "darwin" {
					t.Skip("zsh is not installed")
				}
				t.Fatal(shell + " is not installed")
			}
			home := t.TempDir()
			userRC := map[string]string{".zshrc": "HISTFILE=$HOME/.zsh_history\n"}
			for _, rc := range []string{".bashrc", ".profile", ".zshrc"} {
				if err := os.WriteFile(filepath.Join(home, rc), []byte(userRC[rc]), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			t.Setenv("TMUX_TMPDIR", shortFolder(t))
			socket := "arbor-traces-" + strconv.Itoa(os.Getpid())
			env := []string{"HOME=" + home}
			if out, err := tmuxOn(t, socket, env, "new-session", "-d", "-s", "s", path+" -i"); err != nil {
				t.Fatalf("new-session: %v: %s", err, out)
			}
			t.Cleanup(func() { _, _ = tmuxOn(t, socket, env, "kill-session", "-t", "=s") })
			for _, line := range []string{"echo typed-by-a-test", "exit"} {
				if out, err := tmuxOn(t, socket, env, "send-keys", "-t", "=s:", line, "Enter"); err != nil {
					t.Fatalf("send-keys: %v: %s", err, out)
				}
			}
			deadline := time.Now().Add(20 * time.Second)
			for {
				if _, err := tmuxOn(t, socket, env, "has-session", "-t", "=s"); err != nil {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("the shell never ended")
				}
				time.Sleep(20 * time.Millisecond)
			}
			for _, name := range []string{".bash_history", ".sh_history", ".zsh_history", ".bash_sessions", ".zsh_sessions"} {
				if _, err := os.Stat(filepath.Join(home, name)); !os.IsNotExist(err) {
					t.Errorf("%s wrote %s in the home folder (%v)", shell, name, err)
				}
			}
		})
	}
}

func TestATestPackagesSocketsLieInItsOwnFolder(t *testing.T) {
	needTmux(t)
	t.Setenv("TMUX_TMPDIR", "")
	unhide := HideFromPath()
	done := false
	defer func() {
		if !done {
			unhide()
		}
	}()
	dir := os.Getenv("TMUX_TMPDIR")
	if dir == "" {
		t.Fatal("TMUX_TMPDIR is empty: sockets would go to the shared folder")
	}
	socket := "arbor-traces-own-" + strconv.Itoa(os.Getpid())
	if out, err := tmuxOn(t, socket, nil, "new-session", "-d", "-s", "s", "sleep 60"); err != nil {
		t.Fatalf("new-session: %v: %s", err, out)
	}
	path, err := tmuxOn(t, socket, nil, "display-message", "-p", "#{socket_path}")
	if err != nil {
		t.Fatalf("display-message: %v: %s", err, path)
	}
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(path, resolved+string(os.PathSeparator)) {
		t.Fatalf("the socket is %s, not under %s", path, resolved)
	}
	pid, err := tmuxOn(t, socket, nil, "display-message", "-p", "#{pid}")
	if err != nil {
		t.Fatal(err)
	}
	unhide()
	done = true
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("the folder is still there: %v", err)
	}
	deadline := time.Now().Add(20 * time.Second)
	for exec.Command("kill", "-0", pid).Run() == nil {
		if time.Now().After(deadline) {
			t.Fatalf("the server %s still runs", pid)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestASocketFolderThatIsAlreadySetIsKept(t *testing.T) {
	given := t.TempDir()
	t.Setenv("TMUX_TMPDIR", given)
	unhide := HideFromPath()
	got := os.Getenv("TMUX_TMPDIR")
	unhide()
	if got != given || os.Getenv("TMUX_TMPDIR") != given {
		t.Fatalf("TMUX_TMPDIR became %q then %q, want %q", got, os.Getenv("TMUX_TMPDIR"), given)
	}
}
