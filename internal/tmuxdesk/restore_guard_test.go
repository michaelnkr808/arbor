package tmuxdesk

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The leftover check and the respawn are one step in tmux: when the owner
// starts something in the shell after the checks passed and before the
// respawn, the respawn is refused inside tmux, the shell keeps running, and
// the agent starts as name-2 (real tmux, private server).
func TestRestoreRecordedLeavesAShellTakenAfterTheCheck(t *testing.T) {
	d, run := privateDesk(t)
	run("set-option", "-g", "default-shell", "/bin/sh")
	run("set-environment", "-g", "ENV", "")
	ctx := context.Background()
	dir := t.TempDir()
	pane := bareShellSession(t, run, "tk", dir)
	restoreBeforeRespawn = func() {
		run("send-keys", "-t", pane, "sleep 600", "Enter")
		for i := 0; i < 50 && !strings.Contains(run("display-message", "-p", "-t", pane, "#{pane_current_command}"), "sleep"); i++ {
			time.Sleep(50 * time.Millisecond)
		}
	}
	t.Cleanup(func() { restoreBeforeRespawn = nil })
	st, reused, err := d.RestoreRecorded(ctx, StartOptions{Name: "tk", Dir: dir, Resume: "conv-9"}, 0)
	if err != nil || reused || st.Name != "tk-2" {
		t.Fatalf("restore = %+v reused %v err %v", st, reused, err)
	}
	if got := strings.TrimSpace(run("list-panes", "-t", "=tk", "-F", "#{pane_id} #{pane_current_command}")); got != pane+" sleep" {
		t.Errorf("the shell the owner took was touched: %q", got)
	}
}

// Someone else respawning the pane after the checks also changes it: the
// guarded respawn does not run, and the other process (same pane id, new pid)
// is never taken for the restored agent.
func TestRestoreRecordedDoesNotClaimSomeoneElsesRespawn(t *testing.T) {
	d, run := privateDesk(t)
	run("set-option", "-g", "default-shell", "/bin/sh")
	run("set-environment", "-g", "ENV", "")
	ctx := context.Background()
	dir := t.TempDir()
	pane := bareShellSession(t, run, "rs", dir)
	restoreBeforeRespawn = func() { run("respawn-pane", "-k", "-t", pane, "sleep", "600") }
	t.Cleanup(func() { restoreBeforeRespawn = nil })
	st, reused, err := d.RestoreRecorded(ctx, StartOptions{Name: "rs", Dir: dir, Resume: "conv-8"}, 0)
	if err != nil || reused || st.Name != "rs-2" {
		t.Fatalf("restore = %+v reused %v err %v", st, reused, err)
	}
	if got := strings.TrimSpace(run("list-panes", "-t", "=rs", "-F", "#{pane_id} #{pane_current_command}")); got != pane+" sleep" {
		t.Errorf("the other respawn was touched: %q", got)
	}
}

// A respawn by someone else right after Arbor's own (between the guarded
// step and its read-back) leaves Arbor's tag on the pane, but with Arbor's
// pid, not the pane's new one: the other process is not taken for the agent.
func TestRestoreRecordedDoesNotClaimARespawnAfterItsOwn(t *testing.T) {
	d, run := privateDesk(t)
	run("set-option", "-g", "default-shell", "/bin/sh")
	run("set-environment", "-g", "ENV", "")
	ctx := context.Background()
	dir := t.TempDir()
	pane := bareShellSession(t, run, "ra", dir)
	var tag string
	restoreAfterRespawn = func() {
		tag = strings.TrimSpace(run("display-message", "-p", "-t", pane, "#{@arbor-respawn}"))
		run("respawn-pane", "-k", "-t", pane, "sleep", "600")
	}
	t.Cleanup(func() { restoreAfterRespawn = nil })
	st, reused, err := d.RestoreRecorded(ctx, StartOptions{Name: "ra", Dir: dir, Resume: "conv-7"}, 0)
	if tag == "" || !strings.Contains(tag, ":") {
		t.Fatalf("Arbor's respawn did not tag the pane (%q): the test did not reach the read-back check", tag)
	}
	if err != nil || reused || st.Name != "ra-2" {
		t.Fatalf("restore = %+v reused %v err %v", st, reused, err)
	}
	if got := strings.TrimSpace(run("list-panes", "-t", "=ra", "-F", "#{pane_id} #{pane_current_command} #{@arbor-respawn}")); got != pane+" sleep" {
		t.Errorf("the other respawn was touched or the tag stayed: %q", got)
	}
}

// The whole start command of a restore, the status-line --settings JSON
// included, reaches the program word for word through tmux's parser.
func TestRestoreRecordedPassesTheFullCommandThroughTmux(t *testing.T) {
	d, run := privateDesk(t)
	run("set-option", "-g", "default-shell", "/bin/sh")
	run("set-environment", "-g", "ENV", "")
	StatusLineExe, StatusLineConfigDir = "/opt/my tools/it's arbor", "/tmp/arbor home;"
	t.Cleanup(func() { StatusLineExe, StatusLineConfigDir = "", "" })
	argv := filepath.Join(t.TempDir(), "argv")
	prog := filepath.Join(t.TempDir(), "claude")
	if err := os.WriteFile(prog, []byte("#!/bin/sh\nprintf '%s\\0' \"$@\" > '"+argv+"'\nexec sleep 600\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	d.ClaudeBin = prog
	ctx := context.Background()
	dir := t.TempDir()
	pane := bareShellSession(t, run, "fc", dir)
	o := StartOptions{Name: "fc", Dir: dir, Resume: "conv-6", ExtraEnv: map[string]string{"ARBOR_NOTE": "a 'quoted' $HOME #{x};"}}
	st, reused, err := d.RestoreRecorded(ctx, o, 0)
	if err != nil || !reused || st.Pane != pane {
		t.Fatalf("restore = %+v reused %v err %v", st, reused, err)
	}
	if !strings.Contains(strings.Join(startArgs("fc", prog, o), " "), "--settings") {
		t.Fatal("the start command has no --settings: the test would not cover it")
	}
	args := startArgs("fc", prog, o)
	want := strings.Join(args[indexOf(args, prog)+1:], "\x00") + "\x00"
	var got []byte
	for i := 0; i < 100; i++ {
		if got, _ = os.ReadFile(argv); len(got) > 0 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if string(got) != want {
		t.Errorf("the program got\n%q\nwant\n%q", got, want)
	}
}

// tmuxCommand's words come back from tmux's parser exactly as they were:
// spaces, quotes, "#", "$", "~" and a trailing ";" (written "\;" by tmuxSafe).
func TestTmuxCommandRoundTripsThroughTmux(t *testing.T) {
	_, run := privateDesk(t)
	pane := strings.TrimSpace(run("new-session", "-d", "-P", "-F", "#{pane_id}", "-s", "rt", "sleep", "600"))
	value := "it's a \"test\" #{x} $HOME ~ ; done;"
	cmd := tmuxCommand([]string{"set-option", "-p", "-t", pane, "@arbor-rt", tmuxSafe(value)})
	run("if-shell", "-F", "-t", pane, "1", cmd)
	if got := strings.TrimSuffix(run("show-options", "-p", "-t", pane, "-qv", "@arbor-rt"), "\n"); got != value {
		t.Errorf("tmux read %q, want %q", got, value)
	}
}
