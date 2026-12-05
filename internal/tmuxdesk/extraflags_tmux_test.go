package tmuxdesk

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Hostile extra-flag text through a real (private) tmux server, at the start and
// at the restart that respawns a pane: claude must get every word as typed, and
// no tmux command or shell command hidden in the words may run. (The words are
// values of --add-dir, which takes any words, and of --flag=value forms: a bare
// word elsewhere is refused by CheckExtraFlags.)

func hostileFlags(pwn string) []string {
	return []string{"--debug", "hooks;", "--add-dir", "run-shell", "touch " + pwn + "1", ";", "kill-server;", "x'y", "'",
		"#{pane_pid}", "#(touch " + pwn + "2)", "$HOME", "~", "{", "}", "%if", "a b", "\\", ";;", "{;", "}",
		"--x=';'", "--y=#(touch " + pwn + "3)", "--z=$(touch " + pwn + "4)"}
}

// argvRecorder is a stand-in claude that writes its arguments NUL-separated.
func argvRecorder(t *testing.T) (argvFile, program string) {
	t.Helper()
	argvFile = filepath.Join(t.TempDir(), "argv")
	program = filepath.Join(t.TempDir(), "claude")
	script := "#!/bin/sh\nprintf '%s\\0' \"$@\" > '" + argvFile + "'\nexec sleep 600\n"
	if err := os.WriteFile(program, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return argvFile, program
}

func readArgvFile(t *testing.T, file string) string {
	t.Helper()
	for i := 0; i < 100; i++ {
		if b, _ := os.ReadFile(file); len(b) > 0 {
			return string(b)
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("claude never wrote its arguments")
	return ""
}

func checkHostile(t *testing.T, got string, flags []string, pwn string, run func(...string) string, wantTail string) {
	t.Helper()
	want := strings.Join(flags, "\x00") + "\x00" + wantTail
	if !strings.Contains(got, want) {
		t.Errorf("claude's arguments %q do not hold the flags as typed, then %q", got, wantTail)
	}
	for _, s := range []string{"1", "2", "3", "4"} {
		if _, err := os.Stat(pwn + s); err == nil {
			t.Errorf("a command hidden in the flags ran: %s exists", pwn+s)
		}
	}
	if !strings.Contains(run("list-sessions", "-F", "#{session_name}"), "keeper") { // run fails the test when the server is gone
		t.Error("the tmux server lost a session")
	}
}

func TestHostileExtraFlagsAtStartRunNoCommand(t *testing.T) {
	d, run := privateDesk(t)
	run("set-option", "-g", "default-shell", "/bin/sh")
	pwn := filepath.Join(t.TempDir(), "pwn")
	argv, prog := argvRecorder(t)
	d.ClaudeBin = prog
	flags := hostileFlags(pwn)
	if err := CheckExtraFlags(flags); err != nil {
		t.Fatal(err)
	}
	st, err := d.StartRecorded(context.Background(), StartOptions{Name: "ns", Dir: t.TempDir(), ExtraFlags: flags, ProjectID: "p1"})
	if err != nil {
		t.Fatal(err)
	}
	checkHostile(t, readArgvFile(t, argv), flags, pwn, run, "")
	v := strings.TrimSpace(run("display-message", "-p", "-t", st.Pane, "#{@arbor-flags}"))
	if got := DecodeFlagsOption(v, "ns"); got != JoinFlags(flags) {
		t.Errorf("the session option gives %q", got)
	}
	back, err := SplitFlags(JoinFlags(flags), "")
	if err != nil || strings.Join(back, "\x00") != strings.Join(flags, "\x00") {
		t.Errorf("the saved form splits back to %q (%v)", back, err)
	}
	time.Sleep(300 * time.Millisecond) // anything the words started has had its time
	checkHostile(t, readArgvFile(t, argv), flags, pwn, run, "")
}

func TestHostileExtraFlagsAtRestartRunNoCommand(t *testing.T) {
	d, run := privateDesk(t)
	run("set-option", "-g", "default-shell", "/bin/sh")
	pwn := filepath.Join(t.TempDir(), "pwn")
	argv, prog := argvRecorder(t)
	d.ClaudeBin = prog
	dir := t.TempDir()
	pane := bareShellSession(t, run, "rn", dir)
	flags := hostileFlags(pwn)
	st, reused, err := d.RestoreRecorded(context.Background(), StartOptions{Name: "rn", Dir: dir, Resume: "conv-1", ExtraFlags: flags}, 0)
	if err != nil || !reused || st.Pane != pane {
		t.Fatalf("%+v %v %v", st, reused, err)
	}
	time.Sleep(300 * time.Millisecond)
	checkHostile(t, readArgvFile(t, argv), flags, pwn, run, "--resume\x00conv-1\x00")
}
