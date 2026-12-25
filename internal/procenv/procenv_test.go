package procenv

import (
	"encoding/binary"
	"os"
	"os/exec"
	"runtime"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/testkit"
)

func TestMain(m *testing.M) {
	if os.Getenv("PROCENV_NAP") == "1" {
		time.Sleep(time.Minute)
		os.Exit(0)
	}
	unhide := testkit.HideFromPath("claude", "codex", "opencode", "grok", "agy", "muse")
	code := m.Run()
	unhide()
	os.Exit(code)
}

func startChild(t *testing.T, env ...string) int {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	args := append(append([]string{"-i", "PROCENV_NAP=1"}, env...), self, "-test.run=^$", "nap")
	cmd := exec.Command("/usr/bin/env", args...)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	pid := cmd.Process.Pid
	for i := 0; i < 100; i++ {
		if p, err := Read(pid); err == nil && len(p.Argv) == 3 && p.Argv[0] == self && p.Argv[2] == "nap" {
			return pid
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("the child never became the napper")
	return 0
}

func TestATokenGivenToAChildIsReadBack(t *testing.T) {
	pid := startChild(t, "ARBOR_START_ATTEMPT=0123abcd", "OTHER=x")
	p, err := Read(pid)
	if err != nil {
		t.Fatal(err)
	}
	if v, got := p.Lookup("ARBOR_START_ATTEMPT"); got != Present || v != "0123abcd" {
		t.Errorf("token %q %v, want 0123abcd present; env %q", v, got, p.Env)
	}
	if len(p.Argv) != 3 || p.Argv[1] != "-test.run=^$" {
		t.Errorf("argv %q", p.Argv)
	}
}

func TestAChildWithoutTheTokenReadsAbsent(t *testing.T) {
	pid := startChild(t, "OTHER=x")
	p, err := Read(pid)
	if err != nil {
		t.Fatal(err)
	}
	if _, got := p.Lookup("ARBOR_START_ATTEMPT"); got != Absent {
		t.Errorf("got %v, want absent", got)
	}
}

func TestATokenListedTwiceIsUnclear(t *testing.T) {
	p := Process{Env: []string{"ARBOR_START_ATTEMPT=a", "X=1", "ARBOR_START_ATTEMPT=b"}}
	if v, got := p.Lookup("ARBOR_START_ATTEMPT"); got != Unclear || v != "" {
		t.Errorf("got %q %v, want unclear", v, got)
	}
}

func TestAProcessThatCantBeReadCantTell(t *testing.T) {
	for _, pid := range []int{0, 1, -4} {
		if _, err := Read(pid); err != ErrCannotTell {
			t.Errorf("pid %d: err %v", pid, err)
		}
	}
	cmd := exec.Command("/bin/sleep", "0")
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	if _, err := Read(cmd.Process.Pid); err != ErrCannotTell {
		t.Errorf("an ended process: err %v", err)
	}
	if os.Geteuid() != 0 {
		if p, err := Read(1); err == nil {
			t.Errorf("pid 1 read as %q", p.Env)
		}
	}
}

func TestAProcessWhoseEnvironmentIsWithheldCantTell(t *testing.T) {
	if runtime.GOOS != "darwin" {
		return
	}
	if !withholdsSystemEnvironments(t) {
		t.Skip("System Integrity Protection is off, so this Mac withholds nothing; TestASystemProgramReadsAsTheMachineAllows covers it")
	}
	cmd := exec.Command("/usr/bin/env", "-i", "ARBOR_START_ATTEMPT=t", "/bin/sleep", "60")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	for i := 0; i < 100; i++ {
		raw, err := Read(cmd.Process.Pid)
		if err == nil {
			t.Fatalf("a system program's withheld environment read as %+v", raw)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func procargs(argc int, body string) []byte {
	b := make([]byte, 4)
	binary.LittleEndian.PutUint32(b, uint32(argc))
	return append(b, body...)
}

func TestProcargs2(t *testing.T) {
	whole := procargs(2, "/bin/sleep\x00\x00\x00sleep\x0060\x00A=1\x00ARBOR_START_ATTEMPT=t\x00\x00ptr_munge=\x00")
	p, err := parseProcargs2(whole)
	if err != nil || len(p.Argv) != 2 || len(p.Env) != 2 {
		t.Fatalf("whole: %+v %v", p, err)
	}
	if v, got := p.Lookup("ARBOR_START_ATTEMPT"); got != Present || v != "t" {
		t.Errorf("whole: %q %v", v, got)
	}
	for name, raw := range map[string][]byte{
		"empty":                    nil,
		"short":                    {1, 0},
		"no path end":              procargs(1, "/bin/sleep"),
		"no argument":              procargs(0, "/bin/sleep\x00\x00"),
		"arguments cut off":        procargs(3, "/bin/sleep\x00sleep\x0060\x00"),
		"argument without its end": procargs(2, "/bin/sleep\x00sleep\x0060"),
		"environment cut off":      procargs(2, "/bin/sleep\x00sleep\x0060\x00A=1\x00ARBOR_START_AT"),
		"environment without end":  procargs(2, "/bin/sleep\x00sleep\x0060\x00A=1\x00"),
	} {
		if p, err := parseProcargs2(raw); err != ErrCannotTell {
			t.Errorf("%s: %+v %v, want cannot tell", name, p, err)
		}
	}
}

func TestProcFiles(t *testing.T) {
	p, err := parseProc([]byte("sleep\x0060\x00"), []byte("A=1\x00ARBOR_START_ATTEMPT=t\x00"))
	if err != nil || len(p.Argv) != 2 || len(p.Env) != 2 {
		t.Fatalf("%+v %v", p, err)
	}
	if p, err := parseProc([]byte("sleep\x00"), nil); err != nil || len(p.Env) != 0 {
		t.Errorf("no environment: %+v %v", p, err)
	}
	for name, files := range map[string][2]string{
		"no arguments":        {"", "A=1\x00"},
		"arguments cut off":   {"sleep\x0060", "A=1\x00"},
		"environment cut off": {"sleep\x00", "A=1\x00ARBOR_START_AT"},
	} {
		if p, err := parseProc([]byte(files[0]), []byte(files[1])); err != ErrCannotTell {
			t.Errorf("%s: %+v %v", name, p, err)
		}
	}
}
