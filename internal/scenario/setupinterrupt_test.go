package scenario

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Ctrl-C while "arbor setup" scans ends the programs the scan started, with
// their children: a claude whose --version hangs (and has a child) is not
// left running once setup has quit. (They run in process groups of their
// own, which the terminal's Ctrl-C does not reach.)
func TestSetupCtrlCEndsAHangingVersionCheck(t *testing.T) {
	t.Parallel()
	d := New(t, bins)
	bin := filepath.Join(d.Root, "hangbin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	self, child := filepath.Join(bin, "self.pid"), filepath.Join(bin, "child.pid")
	script := "#!/bin/sh\necho $$ > " + self + "\nsleep 300 &\necho $! > " + child + "\nwait\n"
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	line := "trap : INT; PATH=" + bin + ":$PATH /usr/bin/env ARBOR_SCENARIO_SETUP_NO_PROCS=1 " + filepath.Join(d.bins.Dir, "arbor") +
		" --config-dir " + d.ArborHome + " setup; echo setup-exit=$?; exec sleep 3600"
	pane := d.Tmux("new-session", "-d", "-s", "hang", "-x", "200", "-y", "60", "-P", "-F", "#{pane_id}", "-c", d.Project,
		"--", "/bin/sh", "-c", line)
	pid := func(path string) int {
		t.Helper()
		var n int
		d.Wait(path, Budget(20*time.Second), func() bool {
			data, err := os.ReadFile(path)
			if err != nil || !strings.HasSuffix(string(data), "\n") {
				return false
			}
			n, err = strconv.Atoi(strings.TrimSpace(string(data)))
			return err == nil
		})
		return n
	}
	selfPid, childPid := pid(self), pid(child)
	d.Keys(pane, "C-c")
	d.WaitText(pane, "setup-exit=130")
	for _, p := range []struct {
		pid  int
		what string
	}{{selfPid, "the hanging claude --version"}, {childPid, "its child"}} {
		gone := false
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
			if syscall.Kill(p.pid, 0) != nil {
				gone = true
				break
			}
		}
		if !gone {
			_ = syscall.Kill(p.pid, syscall.SIGKILL)
			t.Errorf("%s (%d) is still running after Ctrl-C", p.what, p.pid)
		}
	}
}
