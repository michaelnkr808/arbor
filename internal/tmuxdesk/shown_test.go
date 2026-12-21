package tmuxdesk

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
)

// These tests recreate a user's two Arbor windows: window A ("winA")
// shows the agent beside itself, and window B lists it, types into it and
// stops it. Before, B named it "winA" (the session tmux puts the pane in),
// typed "/close into winA", and the stop refused: "its pane has moved to
// another session".

// armIn is a Desk for an Arbor running in pane arborPane of the private
// server of d.
func armIn(d *Desk, arborPane string) *Desk {
	c := New()
	c.TmuxBin, c.Socket, c.ClaudeBin = d.TmuxBin, d.Socket, d.ClaudeBin
	c.Getenv = func(name string) string {
		switch name {
		case "TMUX":
			return "/tmp/tmux-test,1,0"
		case "TMUX_PANE":
			return arborPane
		}
		return ""
	}
	return c
}

// twoWindows starts agent "wm" (a sleep stand-in) and two Arbor windows,
// winA and winB (sleep stand-ins), and shows wm beside winA with a real
// Sidebar. It returns the agent's record and the Desks of the two windows.
func twoWindows(t *testing.T) (st Started, a, b *Desk, run func(...string) string) {
	t.Helper()
	d, run := privateDesk(t)
	ctx := context.Background()
	st, err := d.StartRecorded(ctx, StartOptions{Name: "wm", Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	// The stand-in's script execs sleep: wait for it, as a shell in front is
	// not an agent.
	for i := 0; i < 250 && strings.TrimSpace(run("display-message", "-p", "-t", st.Pane, "#{pane_current_command}")) != "sleep"; i++ {
		time.Sleep(20 * time.Millisecond)
	}
	paneA := strings.TrimSpace(run("new-session", "-d", "-s", "winA", "-x", "200", "-y", "50", "-P", "-F", "#{pane_id}", "sleep", "600"))
	paneB := strings.TrimSpace(run("new-session", "-d", "-s", "winB", "-x", "200", "-y", "50", "-P", "-F", "#{pane_id}", "sleep", "600"))
	a, b = armIn(d, paneA), armIn(d, paneB)
	sb := NewSidebar(a)
	// Window A's "Arbor" is the sleep in its pane: the marker names it.
	pidA, _ := strconv.Atoi(strings.TrimSpace(run("display-message", "-p", "-t", paneA, "#{pane_pid}")))
	sb.OwnPID = func() int { return pidA }
	if _, err := sb.Toggle(ctx, Target{PaneID: st.Pane, Session: "wm", PID: st.PID}, ProgramClaude); err != nil {
		t.Fatalf("window A shows wm: %v", err)
	}
	if got := strings.TrimSpace(run("display-message", "-p", "-t", st.Pane, "#{session_name}")); got != "winA" {
		t.Fatalf("the shown pane is in %q, want winA", got)
	}
	return st, a, b, run
}

// Window B's list names the pane after its agent: ShownOrigins is what the
// poll puts over tmux's answer (agentsview withShownElsewhere).
func TestWindowBListsAnAgentShownBesideWindowAUnderItsName(t *testing.T) {
	st, _, b, _ := twoWindows(t)
	got := b.ShownOrigins(context.Background())
	if got[st.Pane] != "wm" || len(got) != 1 {
		t.Fatalf("window B's origins = %v, want %s: wm", got, st.Pane)
	}
}

// Window B types into it under the agent's name (/close of :close).
func TestWindowBMayTypeIntoAnAgentShownBesideWindowA(t *testing.T) {
	st, _, b, _ := twoWindows(t)
	if err := b.checkTarget(context.Background(), Target{PaneID: st.Pane, Session: "wm", PID: st.PID}, programs.ByProgram(ProgramClaude)); err != nil {
		t.Fatalf("checkTarget from window B: %v", err)
	}
	// A third session's name is refused.
	if err := b.checkTarget(context.Background(), Target{PaneID: st.Pane, Session: "other", PID: st.PID}, programs.ByProgram(ProgramClaude)); !errors.Is(err, ErrNotAgent) {
		t.Fatalf("as another session: err = %v, want ErrNotAgent", err)
	}
}

// The stop from window B: the pane goes back to wm and is stopped there, so
// wm's session ends and a restart can take the name again. Window A's own
// pane stays.
func TestWindowBStopsAnAgentShownBesideWindowA(t *testing.T) {
	st, a, b, run := twoWindows(t)
	ctx := context.Background()
	if !a.StillShown(ctx, st.Pane) {
		t.Fatal("window A's shown pane is not StillShown")
	}
	out, err := b.StopStarted(ctx, "wm", st.Pane, st.PID)
	if err != nil || out != Stopped {
		t.Fatalf("stop from window B = %v %v, want Stopped", out, err)
	}
	if b.paneExists(ctx, st.Pane) || hasSessionNamed(run, "wm") {
		t.Errorf("after the stop: panes %q", run("list-panes", "-a", "-F", "#{session_name} #{pane_id} #{pane_current_command}"))
	}
	if !hasSessionNamed(run, "winA") || !hasSessionNamed(run, "winB") {
		t.Error("an Arbor window was stopped")
	}
	// Window A's next poll sees its pane gone (and lets go of it, agentsview).
	if a.StillShown(ctx, st.Pane) {
		t.Error("window A's pane still counts as shown")
	}
	if panes := strings.Fields(run("list-panes", "-t", "=winA:", "-F", "#{pane_id}")); len(panes) != 1 || panes[0] != a.Getenv("TMUX_PANE") {
		t.Errorf("window A's panes = %v, want only Arbor's", panes)
	}
}

// The window that shows the agent itself is refused as before: its callers put
// the pane back with the sidebar first, which restores its own window too.
func TestTheShowingWindowStillPutsBackFirst(t *testing.T) {
	st, a, _, _ := twoWindows(t)
	if _, err := a.StopStarted(context.Background(), "wm", st.Pane, st.PID); !errors.Is(err, ErrNotStartedHere) {
		t.Fatalf("stop from window A without putting back: err = %v", err)
	}
	if !a.paneExists(context.Background(), st.Pane) {
		t.Fatal("the pane was stopped")
	}
}

// Window B checks the process too: a record with another pid stops nothing,
// and nothing is moved.
func TestWindowBStopNeedsTheSameProcess(t *testing.T) {
	st, _, b, run := twoWindows(t)
	if _, err := b.StopStarted(context.Background(), "wm", st.Pane, st.PID+100000); !errors.Is(err, ErrNotStartedHere) {
		t.Fatalf("err = %v", err)
	}
	if got := strings.TrimSpace(run("display-message", "-p", "-t", st.Pane, "#{session_name}")); got != "winA" {
		t.Fatalf("the pane was moved to %q", got)
	}
}

// The pane list marks a pane an Arbor shows: the poll's cue to read whose it
// is. A viewer's pane is still skipped.
func TestPaneOwnersMarkAShownPane(t *testing.T) {
	st, _, b, _ := twoWindows(t)
	owners, err := b.PaneOwnerInfo(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	o := owners[st.PID]
	if !o.Marked || o.PaneID != st.Pane || o.Session != "winA" {
		t.Fatalf("the shown pane's owner = %+v", o)
	}
	for pid, o := range owners {
		if pid != st.PID && o.Marked {
			t.Errorf("pane %+v is marked", o)
		}
	}
	got := parsePaneOwners("o42\twinA\t%5\t/x\t\nvo43\twinA\t%6\t/x\t\n44\twm\t%7\t/x\tp1\n")
	if !got[42].Marked || got[42].PaneID != "%5" || got[44].Marked || got[44].Project != "p1" {
		t.Errorf("parsePaneOwners = %+v", got)
	}
	if _, ok := got[43]; ok {
		t.Error("a viewer's pane was read")
	}
}

func TestParseShown(t *testing.T) {
	mk := marker{Owner: 7, Holder: "%9", SessionID: "$3", Session: "wm", WindowID: "@4", Layout: "x", WindowName: "wm\tname"}
	line := func(pane, session, id, tag, origin string) string {
		return pane + "\t100\t" + session + "\t" + id + "\t" + tag + "\t" + origin
	}
	good := []string{line("%5", "winA", "$1", "", mk.String()), line("%9", "wm", "$3", "%5", ""), line("%1", "winA", "$1", "", "")}
	if got := parseShown(strings.Join(good, "\n")).marks; len(got) != 1 || got["%5"].Session != "wm" {
		t.Fatalf("parseShown = %v", got)
	}
	for name, lines := range map[string][]string{
		"no stand-in":            {good[0], good[2]},
		"stand-in of another":    {good[0], line("%9", "wm", "$3", "%6", "")},
		"stand-in elsewhere":     {good[0], line("%9", "other", "$3", "%5", "")},
		"stand-in's session new": {good[0], line("%9", "wm", "$8", "%5", "")},
		"pane at home":           {line("%5", "wm", "$3", "", mk.String()), good[1]},
		"bad mark":               {line("%5", "winA", "$1", "", "not|a|mark"), good[1]},
	} {
		if got := parseShown(strings.Join(lines, "\n")).marks; len(got) != 0 {
			t.Errorf("%s: parseShown = %v, want none", name, got)
		}
	}
}

// Review should-fix 4: the session the pane sits in must be an Arbor's: the
// marker's Arbor runs in one of its panes, or below one. A pane moved into a
// session of the owner's (after its Arbor crashed, say) is listed, typed into
// and stopped as tmux says, and never put back from there.
func TestShownOnlyInTheSessionOfTheArborThatShowsIt(t *testing.T) {
	st, _, b, run := twoWindows(t)
	ctx := context.Background()
	if got := b.ShownOrigins(ctx); got[st.Pane] != "wm" {
		t.Fatalf("in window A's session: %v", got)
	}
	run("new-session", "-d", "-s", "work", "sleep", "600")
	run("join-pane", "-d", "-s", st.Pane, "-t", "=work:")
	if got := b.ShownOrigins(ctx); len(got) != 0 {
		t.Fatalf("moved into the user's session: %v, want none", got)
	}
	if _, err := b.StopStarted(ctx, "wm", st.Pane, st.PID); !errors.Is(err, ErrNotStartedHere) {
		t.Fatalf("stop: err = %v", err)
	}
	if got := strings.TrimSpace(run("display-message", "-p", "-t", st.Pane, "#{session_name}")); got != "work" {
		t.Fatalf("the pane was moved out of the user's session to %q", got)
	}
	// An Arbor below a pane's shell counts (arbor typed into a shell).
	s := shownPanes{pids: map[string][]int{"winA": {500}}}
	parents := func() map[int]int { return map[int]int{4242: 600, 600: 500, 500: 1} }
	if !s.arborIn("winA", marker{Owner: 4242}, parents) || s.arborIn("winA", marker{Owner: 4343}, parents) {
		t.Error("arborIn by ancestry")
	}
}

// Window B is a second tmux window of window A's own session (two Arbor
// windows in one session, case "close beside a second window" in agent-tracking.md): B's stop puts back the pane shown
// beside A and stops it, as from a session of its own; A itself is still
// refused (TestTheShowingWindowStillPutsBackFirst).
func TestASecondWindowInTheSameSessionStopsAnAgentShownBesideTheFirst(t *testing.T) {
	st, a, _, run := twoWindows(t)
	ctx := context.Background()
	paneB := strings.TrimSpace(run("new-window", "-d", "-t", "=winA:", "-P", "-F", "#{pane_id}", "sleep", "600"))
	b := armIn(a, paneB)
	if _, err := a.StopStarted(ctx, "wm", st.Pane, st.PID); !errors.Is(err, ErrNotStartedHere) {
		t.Fatalf("stop from the showing window: err = %v", err)
	}
	out, err := b.StopStarted(ctx, "wm", st.Pane, st.PID)
	if err != nil || out != Stopped {
		t.Fatalf("stop from the second window of winA = %v %v, want Stopped", out, err)
	}
	if b.paneExists(ctx, st.Pane) || hasSessionNamed(run, "wm") {
		t.Errorf("after the stop: panes %q", run("list-panes", "-a", "-F", "#{session_name} #{pane_id} #{pane_current_command}"))
	}
	if !b.paneExists(ctx, paneB) || !b.paneExists(ctx, a.Getenv("TMUX_PANE")) {
		t.Error("an Arbor window was stopped")
	}
}
