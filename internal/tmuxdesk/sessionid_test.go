package tmuxdesk

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The help is read once per run: a claude that lists --session-id is told
// ids; one that does not, or whose help can't be read, is not, and the daily
// log gets one line about it, once.
func TestKnowsSessionIDReadsTheHelpOnce(t *testing.T) {
	was := sessionIDHelp
	t.Cleanup(func() { sessionIDHelp = was; ResetSessionIDCheck() })
	d := &Desk{ClaudeBin: "sh"} // any program on PATH: the help itself is the stand-in's
	for name, c := range map[string]struct {
		help  string
		err   error
		known bool
	}{
		"listed":     {help: "Options:\n  -r, --resume [value]  Resume a conversation\n  --session-id <uuid>  Use a specific session ID for the conversation (must be a valid UUID)\n", known: true},
		"not listed": {help: "Options:\n  -r, --resume [value]  Resume a conversation\n  --fork-session  When resuming, create a new session ID\n"},
		"unreadable": {err: errors.New("exit status 1")},
	} {
		ResetSessionIDCheck()
		asked := 0
		sessionIDHelp = func(context.Context, string) ([]byte, error) { asked++; return []byte(c.help), c.err }
		for range 3 {
			if got := d.KnowsSessionID(context.Background()); got != c.known {
				t.Errorf("%s: KnowsSessionID = %v", name, got)
			}
		}
		if asked != 1 {
			t.Errorf("%s: the help was read %d times, want once", name, asked)
		}
		note := TakeSessionIDNote()
		if (note == "") != c.known || TakeSessionIDNote() != "" {
			t.Errorf("%s: note %q (want one only when claude does not take the flag)", name, note)
		}
	}
}

// A claude that is a wrapper script leaving a child that holds its output
// open does not hang the help's read: it ends about helpWaitDelay after the
// wrapper exits, with what the wrapper printed.
func TestTheHelpReadDoesNotWaitForAWrappersChild(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "claude")
	script := "#!/bin/sh\necho '  --session-id <uuid>  Use a specific session ID'\nsleep 20 &\nexit 0\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	out, err := readHelp(context.Background(), bin)
	if took := time.Since(start); took > 10*time.Second {
		t.Fatalf("the read took %v", took)
	}
	if err != nil || !helpFlag.Match(out) {
		t.Errorf("read %q, %v", out, err)
	}
}
