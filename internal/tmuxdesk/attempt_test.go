package tmuxdesk

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/procenv"
)

func init() {
	if os.Getenv("TMUXDESK_NAP") == "1" {
		time.Sleep(10 * time.Minute)
		os.Exit(0)
	}
}

func napperDesk(t *testing.T) (*Desk, func(...string) string) {
	t.Helper()
	d, run := privateDesk(t)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	prog := filepath.Join(t.TempDir(), "claude")
	script := "#!/bin/sh\nTMUXDESK_NAP=1 exec '" + self + "' -test.run='^$' nap\n"
	if err := os.WriteFile(prog, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	d.ClaudeBin = prog
	return d, run
}

func paneProcess(t *testing.T, run func(...string) string, pane string) procenv.Process {
	t.Helper()
	pid, _ := strconv.Atoi(strings.TrimSpace(run("display-message", "-p", "-t", pane, "#{pane_pid}")))
	for i := 0; i < 200; i++ {
		if p, err := procenv.Read(pid); err == nil && len(p.Argv) > 0 && p.Argv[len(p.Argv)-1] == "nap" {
			return p
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("pane %s (pid %d) never ran the napper", pane, pid)
	return procenv.Process{}
}

type noted struct{ sessions []string }

func (n *noted) begin(err error) func(string) error {
	return func(session string) error {
		n.sessions = append(n.sessions, session)
		return err
	}
}

func TestAnAttemptReachesTheProcessANewSessionStarts(t *testing.T) {
	d, run := napperDesk(t)
	var n noted
	a := NewAttempt("feedc0de", n.begin(nil))
	ctx := WithAttempt(context.Background(), a)
	st, err := d.StartRecorded(ctx, StartOptions{Name: "kid", Dir: t.TempDir(), Resume: "conv-1"})
	if err != nil {
		t.Fatal(err)
	}
	if v, got := paneProcess(t, run, st.Pane).Lookup(AttemptVariable); got != procenv.Present || v != "feedc0de" {
		t.Errorf("the started process holds %q (%v), want the token", v, got)
	}
	if !a.Begun() || a.Err() != nil || len(n.sessions) != 1 || n.sessions[0] != "kid" {
		t.Errorf("begun %v err %v noted %v", a.Begun(), a.Err(), n.sessions)
	}

	again, err := d.StartRecorded(ctx, StartOptions{Name: "kid", Dir: t.TempDir(), Resume: "conv-1"})
	if err != nil {
		t.Fatal(err)
	}
	if _, got := paneProcess(t, run, again.Pane).Lookup(AttemptVariable); got != procenv.Absent {
		t.Errorf("a second start with the same attempt carries it too (%v)", got)
	}
	if len(n.sessions) != 1 {
		t.Errorf("the attempt was noted %d times", len(n.sessions))
	}
}

func TestAStartWithNoAttemptCarriesNoToken(t *testing.T) {
	d, run := napperDesk(t)
	var n noted
	a := NewAttempt("feedc0de", n.begin(nil))
	for name, ctx := range map[string]context.Context{
		"plain":           context.Background(),
		"attempt removed": WithoutAttempt(WithAttempt(context.Background(), a)),
	} {
		st, err := d.StartRecorded(ctx, StartOptions{Name: "plain", Dir: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		if _, got := paneProcess(t, run, st.Pane).Lookup(AttemptVariable); got != procenv.Absent {
			t.Errorf("%s: the process carries a token (%v)", name, got)
		}
	}
	if len(n.sessions) != 0 || a.Begun() {
		t.Errorf("a removed attempt was used: %v", n.sessions)
	}
}

func TestAnAttemptWhoseNoteFailsStartsWithoutAToken(t *testing.T) {
	d, run := napperDesk(t)
	var n noted
	a := NewAttempt("feedc0de", n.begin(errors.New("the journal is held")))
	st, err := d.StartRecorded(WithAttempt(context.Background(), a), StartOptions{Name: "kid", Dir: t.TempDir(), Resume: "conv-1"})
	if err != nil {
		t.Fatal(err)
	}
	if _, got := paneProcess(t, run, st.Pane).Lookup(AttemptVariable); got != procenv.Absent {
		t.Errorf("the process carries the token of an attempt never noted (%v)", got)
	}
	if a.Begun() || a.Err() == nil {
		t.Errorf("begun %v err %v", a.Begun(), a.Err())
	}
}

func TestTheLeftoverShellPathTakesNoAttempt(t *testing.T) {
	d, run := napperDesk(t)
	run("set-option", "-g", "default-shell", "/bin/sh")
	run("set-environment", "-g", "ENV", "")
	dir := t.TempDir()
	pane := bareShellSession(t, run, "fc", dir)
	var n noted
	a := NewAttempt("feedc0de", n.begin(nil))
	st, reused, err := d.RestoreRecorded(WithAttempt(context.Background(), a), StartOptions{Name: "fc", Dir: dir, Resume: "conv-6"}, 0)
	if err != nil || !reused || st.Pane != pane {
		t.Fatalf("restore = %+v reused %v err %v", st, reused, err)
	}
	if _, got := paneProcess(t, run, pane).Lookup(AttemptVariable); got != procenv.Absent {
		t.Errorf("the respawned process carries the token (%v)", got)
	}
	if a.Begun() || len(n.sessions) != 0 {
		t.Errorf("the leftover path noted the attempt: %v", n.sessions)
	}
}
