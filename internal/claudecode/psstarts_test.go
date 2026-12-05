package claudecode

import (
	"os"
	"testing"
)

func TestPSStartsDropsBadPidsBeforeTheCall(t *testing.T) {
	var calls [][]string
	run := func(list []string) string {
		calls = append(calls, list)
		return "  500 Fri Nov  6 04:21:51 2026\n"
	}
	// With macOS's cap: 100000 is never asked about.
	got, asked := psStartsAsked([]int{500, 1, 0, -3, 100000, 99999, 500}, run, maxPSPid)
	if len(calls) != 1 || len(calls[0]) != 2 || calls[0][0] != "500" || calls[0][1] != "99999" {
		t.Fatalf("ps was called with %v, want one call for 500 and 99999", calls)
	}
	if got[500] != "Fri Nov 6 04:21:51 2026" {
		t.Fatalf("got %v", got)
	}
	// A pid that was not asked about is unknown, not "not running".
	if asked[100000] || !asked[500] || !asked[99999] {
		t.Fatalf("asked = %v", asked)
	}
	calls = nil
	if got, _ := psStartsAsked([]int{1, 100000}, run, maxPSPid); len(got) != 0 || len(calls) != 0 {
		t.Fatalf("only bad pids must not call ps; got %v, calls %v", got, calls)
	}
}

// Without a cap (every system but macOS) a big pid is asked about like any.
func TestPSStartsAsksAboutBigPidsWhereThereIsNoCap(t *testing.T) {
	var calls [][]string
	run := func(list []string) string {
		calls = append(calls, list)
		return "123456 Fri Nov  6 04:21:51 2026\n"
	}
	got, asked := psStartsAsked([]int{123456}, run, 0)
	if len(calls) != 1 || !asked[123456] || got[123456] == "" {
		t.Fatalf("calls %v asked %v got %v", calls, asked, got)
	}
}

// The real call: Arbor's own pid is always asked about and found (the check
// the restore relies on), whatever its size on this system.
func TestPSStartsAskedFindsArborItself(t *testing.T) {
	self := os.Getpid()
	got, asked := PSStartsAsked([]int{self})
	if !asked[self] || got[self] == "" {
		t.Fatalf("own pid %d: asked %v got %v", self, asked, got)
	}
}

func TestPSStartsFallsBackToOnePidAtATime(t *testing.T) {
	var calls [][]string
	run := func(list []string) string {
		calls = append(calls, list)
		switch {
		case len(list) > 1:
			return "" // the whole batch fails
		case list[0] == "700":
			return "700 Fri Nov  6 05:00:00 2026\n"
		}
		return "" // 800 is not running
	}
	got, _ := psStartsAsked([]int{700, 800}, run, 0)
	if len(calls) != 3 {
		t.Fatalf("calls = %v, want the batch then one per pid", calls)
	}
	if len(got) != 1 || got[700] != "Fri Nov 6 05:00:00 2026" {
		t.Fatalf("got %v, want only 700", got)
	}
}
