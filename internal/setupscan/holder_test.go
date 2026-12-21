package setupscan

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// ConversationHolder, the look an Arbor resume makes before it starts: every
// claude that carries the conversation counts, whatever its kind or parent;
// a table it can't read, or a process it can't tell about, refuses too.
func TestConversationHolder(t *testing.T) {
	const conv, self = "6f1e2d3c-0000-4000-8000-000000000001", 50
	wasGap, wasWait := HolderRetryGap, HolderWait
	HolderRetryGap, HolderWait = 0, 0
	t.Cleanup(func() { HolderRetryGap, HolderWait = wasGap, wasWait })
	start := "Sat Dec 5 10:00:00 2026"
	base := []Proc{{PID: self, PPID: 1, TTY: "ttys000", Start: start, Command: "arbor"}}
	sys := func(procs []Proc, err error) System {
		return System{ClaudeDir: t.TempDir(), Procs: func() ([]Proc, error) { return procs, err },
			Argv: func(int) ([]string, error) { return nil, errors.New("no argv") },
			Cwd:  func(int) (string, error) { return "", errors.New("no lsof") }}
	}
	for _, c := range []struct {
		name  string
		procs []Proc
		err   error
		want  string
	}{
		{"nothing runs it", base, nil, ""},
		{"the table can't be read", nil, errors.New("ps failed"), "can't read the running processes"},
		{"the table does not list Arbor itself", []Proc{{PID: 7, Command: "claude"}}, nil, "can't read the running processes"},
		{"a headless claude -p", append(base, Proc{PID: 204, PPID: 1, TTY: "??", Start: start, Command: "claude -p --resume " + conv + " summarize"}), nil, "Claude process 204 was started on that conversation"},
		{"one inside another claude", append(base, Proc{PID: 205, PPID: 90, TTY: "??", Start: start, Command: "claude"}, Proc{PID: 206, PPID: 205, TTY: "??", Start: start, Command: "claude --resume " + conv}), nil, "Claude process 206"},
		{"a session it can't tell about", append(base, Proc{PID: 207, PPID: 90, TTY: "ttys001", Start: start, Command: "claude"}), nil, "Claude process 207 has no session file"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, _ := ConversationHolder(sys(c.procs, c.err), self, conv, "/work/repo")
			if c.want == "" && got != "" || c.want != "" && !strings.Contains(got, c.want) {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

// An unclear process that clears up (its session file written, say) between
// looks does not refuse the start; one that holds the conversation refuses
// at the first look.
func TestConversationHolderGivesAnUnclearProcessAMoment(t *testing.T) {
	const conv, self = "6f1e2d3c-0000-4000-8000-000000000001", 50
	wasGap, wasWait := HolderRetryGap, HolderWait
	HolderRetryGap, HolderWait = 0, 0
	t.Cleanup(func() { HolderRetryGap, HolderWait = wasGap, wasWait })
	HolderWait = time.Minute // looks again until a look finds nothing unclear
	start := "Sat Dec 5 10:00:00 2026"
	base := []Proc{{PID: self, PPID: 1, TTY: "ttys000", Start: start, Command: "arbor"}}
	looks := 0
	sys := System{ClaudeDir: t.TempDir(), Procs: func() ([]Proc, error) {
		looks++
		if looks == 1 {
			return append(base, Proc{PID: 207, PPID: 90, TTY: "ttys001", Start: start, Command: "claude"}), nil
		}
		return base, nil // it ended, or moved on
	}, Argv: func(int) ([]string, error) { return nil, errors.New("no argv") },
		Cwd: func(int) (string, error) { return "", errors.New("no lsof") }}
	if got, _ := ConversationHolder(sys, self, conv, "/work/repo"); got != "" || looks != 2 {
		t.Errorf("got %q after %d looks", got, looks)
	}
	looks = 0
	sys.Procs = func() ([]Proc, error) {
		looks++
		return append(base, Proc{PID: 204, PPID: 1, TTY: "??", Start: start, Command: "claude -p --resume " + conv}), nil
	}
	if got, _ := ConversationHolder(sys, self, conv, "/work/repo"); got == "" || looks != 1 {
		t.Errorf("a holder: got %q after %d looks", got, looks)
	}
}

// A process forked from the conversation (a branch made with b, Arbor's
// side chat: --resume ID --fork-session) has a conversation of its own and
// does not hold ID, nor does one whose session card names another
// conversation; a second --resume of ID, interactive or claude -p, does.
func TestConversationHolderAndForks(t *testing.T) {
	const conv, other, self = "6f1e2d3c-0000-4000-8000-000000000001", "7a7a7a7a-0000-4000-8000-000000000002", 50
	wasGap, wasWait := HolderRetryGap, HolderWait
	HolderRetryGap, HolderWait = 0, 0
	t.Cleanup(func() { HolderRetryGap, HolderWait = wasGap, wasWait })
	start := "Sat Dec 5 10:00:00 2026"
	base := []Proc{{PID: self, PPID: 1, TTY: "ttys000", Start: start, Command: "arbor"}}
	for _, c := range []struct {
		name string
		proc Proc
		card string // the session id its card names, "" for no card
		held bool
	}{
		{"a running branch (b)", Proc{PID: 301, PPID: 90, TTY: "ttys001", Start: start, Command: "claude --resume " + conv + " --fork-session work on the parser"}, other, false},
		{"a running side chat", Proc{PID: 302, PPID: 1, TTY: "??", Start: start, Command: "claude -p --resume " + conv + " --fork-session --output-format stream-json"}, "", false},
		{"a resumed process whose card names another conversation (a /clear)", Proc{PID: 303, PPID: 90, TTY: "ttys001", Start: start, Command: "claude --resume " + conv}, other, false},
		{"a real second --resume of the same id", Proc{PID: 304, PPID: 90, TTY: "ttys001", Start: start, Command: "claude --resume " + conv}, conv, true},
		{"a second --resume before its card is written", Proc{PID: 305, PPID: 90, TTY: "ttys001", Start: start, Command: "claude --resume " + conv}, "", true},
		{"claude -p --resume of the same id", Proc{PID: 306, PPID: 1, TTY: "??", Start: start, Command: "claude -p --resume " + conv + " summarize"}, "", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			if c.card != "" {
				if err := os.MkdirAll(filepath.Join(dir, "sessions"), 0o755); err != nil {
					t.Fatal(err)
				}
				pid := strconv.Itoa(c.proc.PID)
				card := `{"pid":` + pid + `,"sessionId":"` + c.card + `","cwd":"/work/repo","procStart":"` + start + `","kind":"interactive"}`
				if err := os.WriteFile(filepath.Join(dir, "sessions", pid+".json"), []byte(card), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			sys := System{ClaudeDir: dir, Procs: func() ([]Proc, error) { return append(append([]Proc(nil), base...), c.proc), nil },
				Argv: func(int) ([]string, error) { return nil, errors.New("no argv") },
				Cwd:  func(int) (string, error) { return "/somewhere/else", nil }}
			why, held := ConversationHolder(sys, self, conv, "/work/repo")
			if held != c.held || c.held && !strings.Contains(why, "Claude process "+strconv.Itoa(c.proc.PID)) || !c.held && why != "" {
				t.Errorf("got %q held %v, want held %v", why, held, c.held)
			}
		})
	}
}

// A claude started on another conversation (another agent's resume, in this
// window or another, with no session file yet) can't hold this one: it is
// neither a holder nor unclear, so a resume is never refused because of it.
func TestConversationHolderRulesOutAnotherConversationsStart(t *testing.T) {
	const conv, other, self = "6f1e2d3c-0000-4000-8000-000000000001", "7a7a7a7a-0000-4000-8000-000000000002", 50
	wasGap, wasWait := HolderRetryGap, HolderWait
	HolderRetryGap, HolderWait = 0, 0
	t.Cleanup(func() { HolderRetryGap, HolderWait = wasGap, wasWait })
	start := "Sat Dec 5 10:00:00 2026"
	for _, cmd := range []string{"claude --model sonnet --resume " + other + " --name sunny-reed", "claude --session-id " + other, "claude --resume=" + other} {
		procs := []Proc{{PID: self, PPID: 1, TTY: "ttys000", Start: start, Command: "arbor"}, {PID: 401, PPID: 90, TTY: "ttys001", Start: start, Command: cmd}}
		sys := System{ClaudeDir: t.TempDir(), Procs: func() ([]Proc, error) { return procs, nil },
			Argv: func(int) ([]string, error) { return nil, errors.New("no argv") },
			Cwd:  func(int) (string, error) { return "", errors.New("lsof too slow") }}
		if why, held := ConversationHolder(sys, self, conv, "/work/repo"); why != "" || held {
			t.Errorf("%s: got %q held %v", cmd, why, held)
		}
	}
}

// Only a whole conversation id rules a process out. A name, a prefix, the
// picker's search word or a missing value may end on this conversation: with
// no session file yet, such a process can't be ruled out, and the start
// waits (and here, with no time to wait, refuses).
func TestConversationHolderKeepsWhatMayBeThisConversation(t *testing.T) {
	const conv, other, self = "6f1e2d3c-0000-4000-8000-000000000001", "7a7a7a7a-0000-4000-8000-000000000002", 50
	wasGap, wasWait := HolderRetryGap, HolderWait
	HolderRetryGap, HolderWait = 0, 0
	t.Cleanup(func() { HolderRetryGap, HolderWait = wasGap, wasWait })
	start := "Sat Dec 5 10:00:00 2026"
	for _, cmd := range []string{
		"claude --resume sunny-reed",                        // by name
		"claude -r 6f1e2d3c",                                // a prefix of this id
		"claude --resume auth",                              // the picker, with a search
		"claude --resume " + other + " --resume sunny-reed", // the last flag wins: a name
		"claude --resume " + other + " --resume",            // the last flag wins: the picker
		"claude --resume " + other + " -r --name x",         // the picker again, then another flag
		"claude --resume",                                   // the picker
		"claude --continue",
		"claude",
	} {
		procs := []Proc{{PID: self, PPID: 1, TTY: "ttys000", Start: start, Command: "arbor"}, {PID: 402, PPID: 90, TTY: "ttys001", Start: start, Command: cmd}}
		sys := System{ClaudeDir: t.TempDir(), Procs: func() ([]Proc, error) { return procs, nil },
			Argv: func(int) ([]string, error) { return nil, errors.New("no argv") },
			Cwd:  func(int) (string, error) { return "/work/repo", nil }}
		if why, held := ConversationHolder(sys, self, conv, "/work/repo"); !strings.Contains(why, "Claude process 402") || held {
			t.Errorf("%s: got %q held %v, want can't be ruled out", cmd, why, held)
		}
	}
}
