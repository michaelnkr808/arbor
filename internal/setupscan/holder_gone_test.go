package setupscan

import (
	"context"
	"errors"
	"strings"
	"syscall"
	"testing"
	"time"
)

// fakeKill makes kill 0 answer answers[pid] (nil, a live process, for any
// other pid) until the test ends, and counts the questions.
func fakeKill(t *testing.T, answers map[int]error) *int {
	t.Helper()
	was := killProc
	asked := 0
	killProc = func(pid int, sig syscall.Signal) error {
		asked++
		if sig != 0 {
			t.Errorf("kill %d with signal %d: the check may only ask", pid, sig)
		}
		return answers[pid]
	}
	t.Cleanup(func() { killProc = was })
	return &asked
}

// goneWorld is a process table with this window (50) and the given
// processes, no session cards, and folders that can't be read.
func goneWorld(t *testing.T, procs func(look int) []Proc) (System, *int) {
	t.Helper()
	wasGap, wasWait := HolderRetryGap, HolderWait
	HolderRetryGap, HolderWait = 0, 0
	t.Cleanup(func() { HolderRetryGap, HolderWait = wasGap, wasWait })
	looks := 0
	sys := System{ClaudeDir: t.TempDir(),
		Procs: func() ([]Proc, error) {
			looks++
			return append([]Proc{{PID: 50, PPID: 1, TTY: "ttys000", Start: goneStart, Command: "arbor"}}, procs(looks)...), nil
		},
		Argv: func(int) ([]string, error) { return nil, errors.New("no argv") },
		Cwd:  func(int) (string, error) { return "", errors.New("no such process") }}
	return sys, &looks
}

const (
	goneConv  = "6f1e2d3c-0000-4000-8000-000000000001"
	goneStart = "Sat Dec 5 10:00:00 2026"
)

func plainClaude(pid int) Proc {
	return Proc{PID: pid, PPID: 90, TTY: "ttys001", Start: goneStart, Command: "claude"}
}

// A claude that ended between the process table and the look at its folder
// (kill 0: ESRCH) runs no conversation: it is left out, and the resume goes
// ahead at the first look. Many such ends at once (a busy machine) change
// nothing.
func TestConversationHolderLeavesOutAnEndedProcess(t *testing.T) {
	asked := fakeKill(t, map[int]error{207: syscall.ESRCH, 208: syscall.ESRCH, 209: syscall.ESRCH})
	sys, looks := goneWorld(t, func(int) []Proc { return []Proc{plainClaude(207), plainClaude(208), plainClaude(209)} })
	if why, held := ConversationHolder(sys, 50, goneConv, "/work/repo"); why != "" || held || *looks != 1 {
		t.Errorf("got %q held %v after %d looks, want a start", why, held, *looks)
	}
	if *asked != 3 {
		t.Errorf("kill 0 asked %d times, want once per unreadable process", *asked)
	}
}

// A claude that still exists and whose folder can't be read is still a
// process Arbor can't rule out: the resume is refused. One gone process
// beside it does not hide it.
func TestConversationHolderStillRefusesALiveUnreadableProcess(t *testing.T) {
	fakeKill(t, map[int]error{207: syscall.ESRCH}) // 208: nil, it runs
	sys, _ := goneWorld(t, func(int) []Proc { return []Proc{plainClaude(207), plainClaude(208)} })
	why, held := ConversationHolder(sys, 50, goneConv, "/work/repo")
	if held || !strings.Contains(why, "Claude process 208 has no session file and Arbor can't read its folder") {
		t.Errorf("got %q held %v, want process 208 can't be ruled out", why, held)
	}
}

// A process kill 0 may not signal (EPERM: another user's) exists: it is not
// left out.
func TestConversationHolderCountsEPERMAsAlive(t *testing.T) {
	fakeKill(t, map[int]error{207: syscall.EPERM})
	sys, _ := goneWorld(t, func(int) []Proc { return []Proc{plainClaude(207)} })
	why, held := ConversationHolder(sys, 50, goneConv, "/work/repo")
	if held || !strings.Contains(why, "Claude process 207 has no session file") {
		t.Errorf("got %q held %v, want process 207 can't be ruled out", why, held)
	}
}

// A pid whose folder can't be read but that still runs (kill 0 answers: the
// claude itself, or a new process on its pid) is unclear at that look, never
// left out: the check looks again. The next look reads the table again and
// sees what runs on the pid now (here a shell, which is no claude), and only
// then does the resume go ahead.
func TestConversationHolderLooksAgainAtAPIDThatStillRuns(t *testing.T) {
	fakeKill(t, nil) // 207 exists: the new process on the old pid
	sys, looks := goneWorld(t, func(look int) []Proc {
		if look == 1 {
			return []Proc{plainClaude(207)}
		}
		return []Proc{{PID: 207, PPID: 90, TTY: "ttys001", Start: "Sat Dec 5 10:00:09 2026", Command: "-zsh"}}
	})
	HolderWait = 1 << 40 // looks again until a look finds nothing unclear
	if why, held := ConversationHolder(sys, 50, goneConv, "/work/repo"); why != "" || held || *looks != 2 {
		t.Errorf("got %q held %v after %d looks, want a start at the second look", why, held, *looks)
	}
}

// A process started on the conversation holds it, even when it has ended by
// the time Arbor could ask (kill 0: ESRCH): the gone check only ever clears
// a process Arbor can't tell about, never a holder. Whatever its kind.
func TestConversationHolderRefusesAHolderThatEndsRightAfter(t *testing.T) {
	for _, p := range []Proc{
		{PID: 204, PPID: 1, TTY: "??", Start: goneStart, Command: "claude -p --resume " + goneConv + " summarize"},
		{PID: 204, PPID: 90, TTY: "ttys001", Start: goneStart, Command: "claude --resume " + goneConv},
	} {
		fakeKill(t, map[int]error{204: syscall.ESRCH})
		sys, looks := goneWorld(t, func(int) []Proc { return []Proc{p} })
		why, held := ConversationHolder(sys, 50, goneConv, "/work/repo")
		if !held || !strings.Contains(why, "Claude process 204 was started on that conversation") || *looks != 1 {
			t.Errorf("%s: got %q held %v after %d looks, want a refusal", p.Command, why, held, *looks)
		}
	}
}

// A move's last look before its start (Mover.recheck) uses the same rule: a
// claude that ended before its folder could be read is left out, and the
// move starts at once instead of waiting UnclearWait and being dropped. One
// that still runs still makes it wait.
func TestMoverRecheckLeavesOutAnEndedProcess(t *testing.T) {
	for _, tc := range []struct {
		name   string
		answer error
		moved  bool
	}{
		{"ended (ESRCH)", syscall.ESRCH, true},
		{"still runs", nil, false},
		{"another user's (EPERM)", syscall.EPERM, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fakeKill(t, map[int]error{203: tc.answer})
			mw := newMoveWorld(t)
			mw.ask()
			mv := mw.mover()
			mw.end(100)
			mv.Pass(context.Background())
			mw.procs = append(mw.procs, Proc{PID: 203, PPID: 90, TTY: "ttys001", Start: startA, Command: "claude"}) // no card, its folder can't be read
			mw.clock = mw.clock.Add(DefaultSettle + time.Second)
			out := mv.Pass(context.Background())
			moved := len(out) == 1 && out[0].Kind == MoveMoved && mw.started() == 1
			if moved != tc.moved {
				t.Fatalf("moved %v, want %v: %+v, %d starts, moves %+v", moved, tc.moved, out, mw.started(), mw.moves())
			}
			if !tc.moved && (len(out) != 0 || mw.started() != 0 || len(mw.moves()) != 1) {
				t.Fatalf("a process that still runs did not make the move wait: %+v", out)
			}
		})
	}
}
