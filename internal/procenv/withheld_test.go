package procenv

import (
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"
)

func withholdsSystemEnvironments(t *testing.T) bool {
	t.Helper()
	out, err := exec.Command("/usr/bin/csrutil", "status").Output()
	if err != nil {
		t.Fatalf("csrutil status: %v", err)
	}
	return !strings.Contains(string(out), "status: disabled")
}

func TestASystemProgramReadsAsTheMachineAllows(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("only macOS withholds a system program's environment")
	}
	withheld := withholdsSystemEnvironments(t)
	cmd := exec.Command("/usr/bin/env", "-i", "ARBOR_START_ATTEMPT=t", "/bin/sleep", "60")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	deadline := time.Now().Add(10 * time.Second)
	if withheld {
		deadline = time.Now().Add(time.Second)
	}
	for time.Now().Before(deadline) {
		p, err := Read(cmd.Process.Pid)
		if withheld && err == nil {
			t.Fatalf("System Integrity Protection is on, but %q was read with %d variables", p.Argv, len(p.Env))
		}
		if err == nil && len(p.Argv) == 2 && p.Argv[0] == "/bin/sleep" {
			if v, got := p.Lookup("ARBOR_START_ATTEMPT"); got != Present || v != "t" || len(p.Env) != 1 {
				t.Errorf("token %q %v among %d variables, want t alone", v, got, len(p.Env))
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !withheld {
		t.Error("System Integrity Protection is off, but the environment was never read")
	}
}
