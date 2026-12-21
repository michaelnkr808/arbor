package claudecode

import (
	"runtime"
	"slices"
	"testing"
)

// On macOS a ps of a list of pids is asked with -x (the same answer for a
// twentieth of the CPU); elsewhere the arguments stay as they were.
func TestAListOfPidsIsAskedWithXOnMacOSOnly(t *testing.T) {
	args := psListArgs("pid=,lstart=", []string{"1", "2"})
	want := []string{"-o", "pid=,lstart=", "-p", "1,2"}
	if runtime.GOOS == "darwin" {
		want = append([]string{"-x"}, want...)
	}
	if !slices.Equal(args, want) {
		t.Errorf("ps arguments = %q, want %q", args, want)
	}
}
