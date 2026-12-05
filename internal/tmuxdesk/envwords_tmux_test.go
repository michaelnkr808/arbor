package tmuxdesk

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Hostile environment settings through a real (private) tmux server, at the
// start and at the restart that respawns a pane: claude's environment holds
// every value as typed, its arguments hold none of them, and no tmux or shell
// command hidden in a value runs.

func hostileEnv(pwn string) []string {
	return []string{"A=hooks;", "B=#(touch " + pwn + "1)", "C=$(touch " + pwn + "2)", "D=x'y", "E=;", "F=#{pane_pid}",
		"G=a b", "H=run-shell touch " + pwn + "3 ;", CodeModeVar + "=0", "--chrome"}
}

// envRecorder is a stand-in claude that writes its environment, one line each.
func envRecorder(t *testing.T) (envFile, program string) {
	t.Helper()
	envFile = filepath.Join(t.TempDir(), "env")
	program = filepath.Join(t.TempDir(), "claude")
	script := "#!/bin/sh\nenv > '" + envFile + ".tmp'; printf '%s\\n' \"$@\" >> '" + envFile + ".tmp'; mv '" + envFile + ".tmp' '" + envFile + "'\nexec sleep 600\n"
	if err := os.WriteFile(program, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return envFile, program
}

func checkHostileEnv(t *testing.T, got string, words []string, pwn string, run func(...string) string) {
	t.Helper()
	lines := strings.Split(got, "\n")
	env, _ := SplitEnvWords(words)
	for _, w := range env {
		n := 0
		for _, l := range lines {
			if l == w {
				n++
			}
		}
		if n != 1 {
			t.Errorf("%q is in claude's environment %d times, want once:\n%s", w, n, got)
		}
	}
	if !strings.Contains(got, "\n--chrome\n") {
		t.Errorf("claude did not get --chrome:\n%s", got)
	}
	for _, s := range []string{"1", "2", "3"} {
		if _, err := os.Stat(pwn + s); err == nil {
			t.Errorf("a command hidden in a setting ran: %s exists", pwn+s)
		}
	}
	if !strings.Contains(run("list-sessions", "-F", "#{session_name}"), "keeper") {
		t.Error("the tmux server lost a session")
	}
}

func TestHostileEnvWordsAtStartAndRestartRunNoCommand(t *testing.T) {
	d, run := privateDesk(t)
	run("set-option", "-g", "default-shell", "/bin/sh")
	pwn := filepath.Join(t.TempDir(), "pwn")
	envFile, prog := envRecorder(t)
	d.ClaudeBin = prog
	words := hostileEnv(pwn)
	if err := CheckExtraFlags(words); err != nil {
		t.Fatal(err)
	}
	st, err := d.StartRecorded(context.Background(), StartOptions{Name: "ne", Dir: t.TempDir(), ExtraFlags: words, ProjectID: "p1"})
	if err != nil {
		t.Fatal(err)
	}
	got := readArgvFile(t, envFile)
	time.Sleep(300 * time.Millisecond)
	checkHostileEnv(t, got, words, pwn, run)
	v := strings.TrimSpace(run("display-message", "-p", "-t", st.Pane, "#{@arbor-flags}"))
	if got := DecodeFlagsOption(v, "ne"); got != JoinFlags(words) {
		t.Errorf("the session option gives %q", got)
	}

	// A restart that reuses a leftover shell (respawn-pane).
	if err := os.Remove(envFile); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	pane := bareShellSession(t, run, "re", dir)
	st, reused, err := d.RestoreRecorded(context.Background(), StartOptions{Name: "re", Dir: dir, Resume: "conv-1", ExtraFlags: words}, 0)
	if err != nil || !reused || st.Pane != pane {
		t.Fatalf("%+v %v %v", st, reused, err)
	}
	got = readArgvFile(t, envFile)
	time.Sleep(300 * time.Millisecond)
	checkHostileEnv(t, got, words, pwn, run)
}
