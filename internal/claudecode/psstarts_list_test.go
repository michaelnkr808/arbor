package claudecode

import (
	"os"
	"testing"
)

// The start times one ps reads for a list of pids are the ones a ps of each
// pid alone prints, for processes with a terminal and without one, of this
// user and of others, and a pid that is not running is left out.
func TestPSStartsOfAListMatchEachPidAlone(t *testing.T) {
	pids := []int{os.Getpid(), os.Getppid(), 1, 99998}
	got := PSStarts(pids)
	for _, pid := range pids {
		alone, err := PSStart(pid)
		if err != nil {
			if _, listed := got[pid]; listed {
				t.Errorf("pid %d: listed %q, but alone it is not running", pid, got[pid])
			}
			continue
		}
		if got[pid] != alone {
			t.Errorf("pid %d: listed %q, alone %q", pid, got[pid], alone)
		}
	}
	if _, ok := got[os.Getpid()]; !ok {
		t.Fatalf("this process is missing from %v", got)
	}
	if len(got) < 2 {
		t.Errorf("only %d of %v read: %v", len(got), pids, got)
	}
}
