package tmuxdesk

import (
	"context"
	"io"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"
)

// scene is a fake tmux with Arbor in session "desk", a Claude agent and a
// Codex agent in sessions of their own, a shell, and a session with two
// windows (the second holds an agent).
type scene struct {
	srv    *fakeServer
	d      *Desk
	sb     *Sidebar
	procs  map[int]int
	arbor  string
	claude string // the Claude agent's pane
	codex  string
	shell  string
	other  string // another window of the multi session; the agent below is in window 1
	multi  string // the Claude agent in the second window of "multi"
	extra  string // a pane a test adds
}

func newScene(t *testing.T) *scene {
	t.Helper()
	srv := newFakeServer(t)
	sc := &scene{srv: srv, procs: map[int]int{201: 200, 301: 300, 1: 0}}
	sc.arbor = srv.addSession("desk", "arbor", 100)
	sc.claude = srv.addSession("agent1", "claude", 200)
	sc.codex = srv.addSession("cx", "codex", 400)
	sc.shell = srv.addSession("plain", "zsh", 500)
	sc.other = srv.addSession("multi", "vim", 600)
	sc.multi = srv.addWindow("multi", "second", 1, "claude", 300)
	// Layouts that tmux would not make by itself, to see them come back.
	srv.model.win(srv.model.Panes[srv.model.paneIdx(sc.arbor)].Win).Layout = "arbor-layout"
	srv.model.win(srv.model.Panes[srv.model.paneIdx(sc.claude)].Win).Layout = "claude-layout"
	srv.model.win(srv.model.Panes[srv.model.paneIdx(sc.multi)].Win).Layout = "multi-layout"
	return sc
}

// start wires the Desk once the scene is built (changes to the model after
// this need srv.save()).
func (sc *scene) start(arborPane string) {
	sc.d = sc.srv.deskFor(arborPane, sc.procs)
	sc.sb = NewSidebar(sc.d)
	sc.sb.OwnPID = func() int { return 4242 }
}

func (sc *scene) claudeTarget() Target {
	return Target{PaneID: sc.claude, Session: "agent1", PID: 201}
}

func (sc *scene) multiTarget() Target {
	return Target{PaneID: sc.multi, Session: "multi", PID: 301}
}

func (sc *scene) codexTarget() Target {
	return Target{PaneID: sc.codex, Session: "cx"}
}

func (sc *scene) toggle(t Target, program string) (Outcome, error) {
	return sc.sb.Toggle(context.Background(), t, program)
}

func mustToggle(t *testing.T, sc *scene, target Target, program string, want Outcome) {
	t.Helper()
	got, err := sc.toggle(target, program)
	if err != nil {
		t.Fatalf("Toggle: %v", err)
	}
	if got != want {
		t.Fatalf("Toggle outcome = %v, want %v", got, want)
	}
}

// ---- refusals ----

func TestSidebarOutsideTmux(t *testing.T) {
	sc := newScene(t)
	sc.start("") // TMUX is not set
	_, err := sc.toggle(sc.claudeTarget(), ProgramClaude)
	if err != ErrNotInTmux {
		t.Fatalf("err = %v, want ErrNotInTmux", err)
	}
	if want := "start Arbor inside tmux for the live view (tmux new -s desk, then arbor)"; err.Error() != want {
		t.Errorf("text = %q, want %q", err.Error(), want)
	}
	if sc.srv.ranAny("swap-pane") || sc.srv.ranAny("split-window") {
		t.Error("outside tmux must not touch any pane")
	}
	if _, err := sc.sb.RestoreMarked(context.Background()); err != nil {
		t.Errorf("RestoreMarked outside tmux: %v", err)
	}
}

func TestSidebarRefusals(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(sc *scene)
		target func(sc *scene) Target
		prog   string
		want   string
	}{
		{"Arbor's own pane", nil, func(sc *scene) Target { return Target{PaneID: sc.arbor, Session: "desk", PID: 101} }, ProgramClaude, "own pane"},
		{"a shell", nil, func(sc *scene) Target { return Target{PaneID: sc.shell, Session: "plain", PID: 501} }, ProgramClaude, "not running the agent"},
		{"a shell where Codex was", func(sc *scene) {
			sc.srv.model.Panes[sc.srv.model.paneIdx(sc.codex)].Cmd = "zsh"
			sc.srv.model.Panes[sc.srv.model.paneIdx(sc.codex)].Start = "zsh"
		},
			func(sc *scene) Target { return sc.codexTarget() }, ProgramCodex, "not running the agent"},
		{"a pane that is not an agent", nil, func(sc *scene) Target { return Target{PaneID: sc.other, Session: "multi"} }, ProgramCodex, "not running the agent"},
		{"an unidentified Claude (no process id)", nil, func(sc *scene) Target { return Target{PaneID: sc.claude, Session: "agent1"} }, ProgramClaude, "not running the agent"},
		{"a process that is not in that pane", func(sc *scene) { sc.procs[999] = 998 },
			func(sc *scene) Target { return Target{PaneID: sc.claude, Session: "agent1", PID: 999} }, ProgramClaude, "not running the agent"},
		{"the agent's process is gone", func(sc *scene) { delete(sc.procs, 201) }, func(sc *scene) Target { return sc.claudeTarget() }, ProgramClaude, "not running the agent"},
		{"a pane whose program changed (Claude pane now a shell)", func(sc *scene) { sc.srv.model.Panes[sc.srv.model.paneIdx(sc.claude)].Cmd = "zsh" },
			func(sc *scene) Target { return sc.claudeTarget() }, ProgramClaude, "not running the agent"},
		{"a pane whose program changed (Codex pane now vim)", func(sc *scene) {
			sc.srv.model.Panes[sc.srv.model.paneIdx(sc.codex)].Cmd = "vim"
			sc.srv.model.Panes[sc.srv.model.paneIdx(sc.codex)].Start = "vim"
		},
			func(sc *scene) Target { return sc.codexTarget() }, ProgramCodex, "not running the agent"},
		{"a pane id that is not one", nil, func(sc *scene) Target { return Target{PaneID: "agent1", Session: "agent1", PID: 201} }, ProgramClaude, "not a pane"},
		{"a pane already marked by an Arbor", func(sc *scene) {
			sc.srv.model.Panes[sc.srv.model.paneIdx(sc.claude)].Opts = map[string]string{"@arbor-origin": "1|%1|agent1|@2|0|0|x|n"}
		}, func(sc *scene) Target { return sc.claudeTarget() }, ProgramClaude, "already shown"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			sc := newScene(t)
			if c.mutate != nil {
				c.mutate(sc)
			}
			sc.start(sc.arbor)
			before := sc.srv.layout()
			_, err := sc.toggle(c.target(sc), c.prog)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want it to contain %q", err, c.want)
			}
			if sc.srv.ranAny("swap-pane") || sc.srv.ranAny("split-window") || sc.srv.ranAny("join-pane") || sc.srv.ranAny("break-pane") {
				t.Errorf("a refused pane must not be moved; calls: %v", sc.srv.calls())
			}
			if after := sc.srv.layout(); after != before {
				t.Errorf("layout changed on a refusal:\n%s\nvs\n%s", before, after)
			}
			if sc.sb.ShownPane() != "" {
				t.Error("nothing should be shown after a refusal")
			}
		})
	}
}

func TestSidebarNeverKillsOrRespawnsOrTypesIntoAgents(t *testing.T) {
	sc := newScene(t)
	sc.start(sc.arbor)
	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, Shown)
	mustToggle(t, sc, sc.multiTarget(), ProgramClaude, Switched)
	mustToggle(t, sc, sc.multiTarget(), ProgramClaude, PutBack)
	calls := sc.srv.calls()
	for n, c := range calls {
		for _, bad := range []string{"kill-pane", "kill-window", "kill-session", "respawn-pane", "respawn-window"} {
			if !strings.HasPrefix(c, bad) {
				continue
			}
			// The one kill there is: the put-back's chain ends the stand-in
			// with kill-pane, run by tmux's own if-shell only when that pane
			// still carries the tag that names the shown agent pane.
			target, _ := strings.CutPrefix(c, "kill-pane -t ")
			guard := "if-shell -F -t " + target + " #{==:#{" + holderOption + "},"
			guarded := false
			for _, before := range calls[:n] {
				guarded = guarded || strings.HasPrefix(before, guard)
			}
			if bad != "kill-pane" || !guarded {
				t.Errorf("forbidden call: %s", c)
			}
		}
		if strings.HasPrefix(c, "send-keys") && !strings.Contains(c, holderDone+" Enter") {
			t.Errorf("send-keys that is not the stand-in's done line: %s", c)
		}
	}
}

func TestSidebarOnlyTypesIntoItsOwnStandIn(t *testing.T) {
	sc := newScene(t)
	sc.start(sc.arbor)
	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, Shown)
	// Someone swaps the tag onto a different pane: it is not Arbor's stand-in.
	sc.srv.reload()
	for i := range sc.srv.model.Panes {
		if sc.srv.model.Panes[i].Opts["@arbor-holder"] != "" {
			sc.srv.model.Panes[i].Opts["@arbor-holder"] = "%999"
		}
	}
	sc.srv.save()
	if err := sc.sb.Hide(context.Background()); err != nil {
		t.Fatal(err)
	}
	if sc.srv.ranAny("send-keys") {
		t.Error("typed into a pane that is not tagged as the stand-in of this agent")
	}
}

// ---- showing and putting back ----

func TestSidebarShowThenHideRestoresExactly(t *testing.T) {
	sc := newScene(t)
	sc.start(sc.arbor)
	before := sc.srv.layout()

	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, Shown)
	during := sc.srv.layout()
	if during == before {
		t.Fatal("showing changed nothing")
	}
	// The agent's pane sits beside Arbor's, in Arbor's window; the stand-in
	// holds its old place.
	for _, want := range []string{"desk:0.0 " + sc.arbor, "desk:0.1 " + sc.claude, "agent1:0.0 %"} {
		if !strings.Contains(during, want) {
			t.Errorf("while shown, layout lacks %q:\n%s", want, during)
		}
	}
	if got := sc.sb.Origins()[sc.claude]; got != "agent1" {
		t.Errorf("Origins = %v, want the pane to come from agent1", sc.sb.Origins())
	}
	if sc.sb.ShownPane() != sc.claude {
		t.Errorf("ShownPane = %q", sc.sb.ShownPane())
	}

	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, PutBack) // v again
	if after := sc.srv.layout(); after != before {
		t.Errorf("v again did not restore exactly:\n%s\nvs\n%s", before, after)
	}
	if sc.sb.ShownPane() != "" || len(sc.sb.Origins()) != 0 {
		t.Error("state should be empty after putting back")
	}
}

func TestSidebarSwitchPutsTheFirstBack(t *testing.T) {
	sc := newScene(t)
	sc.start(sc.arbor)
	before := sc.srv.layout()
	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, Shown)
	mustToggle(t, sc, sc.multiTarget(), ProgramClaude, Switched)
	now := sc.srv.layout()
	if !strings.Contains(now, "desk:0.1 "+sc.multi) || !strings.Contains(now, "agent1:0.0 "+sc.claude) {
		t.Errorf("after the switch the first agent should be home and the second beside Arbor:\n%s", now)
	}
	if sc.sb.ShownPane() != sc.multi {
		t.Errorf("shown = %q, want %q", sc.sb.ShownPane(), sc.multi)
	}
	mustToggle(t, sc, sc.multiTarget(), ProgramClaude, PutBack)
	if after := sc.srv.layout(); after != before {
		t.Errorf("not restored after a switch and a hide:\n%s\nvs\n%s", before, after)
	}
}

func TestSidebarSwitchRefusalKeepsTheShownOne(t *testing.T) {
	sc := newScene(t)
	sc.start(sc.arbor)
	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, Shown)
	during := sc.srv.layout()
	_, err := sc.toggle(Target{PaneID: sc.shell, Session: "plain", PID: 501}, ProgramClaude)
	if err == nil {
		t.Fatal("a shell must be refused")
	}
	if sc.srv.layout() != during || sc.sb.ShownPane() != sc.claude {
		t.Error("a refused switch must leave the shown agent shown")
	}
}

func TestSidebarQuitPutsBack(t *testing.T) {
	sc := newScene(t)
	sc.start(sc.arbor)
	before := sc.srv.layout()
	mustToggle(t, sc, sc.codexTarget(), ProgramCodex, Shown)
	if err := sc.sb.Hide(context.Background()); err != nil {
		t.Fatal(err)
	}
	if after := sc.srv.layout(); after != before {
		t.Errorf("quit did not restore:\n%s\nvs\n%s", before, after)
	}
	// A second hide (quit calls it twice: the key and the deferred cleanup) is harmless.
	if err := sc.sb.Hide(context.Background()); err != nil {
		t.Errorf("second Hide: %v", err)
	}
}

func TestSidebarStaysInArborsWindowWithOtherPanes(t *testing.T) {
	sc := newScene(t)
	sc.srv.addPaneTo(sc.arbor, "notes", 110) // the owner's own second pane
	sc.srv.model.win("@1").Layout = "two-panes-custom"
	sc.start(sc.arbor)
	before := sc.srv.layout()
	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, Shown)
	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, PutBack)
	if after := sc.srv.layout(); after != before {
		t.Errorf("Arbor's window did not get its layout back:\n%s\nvs\n%s", before, after)
	}
}

func TestSidebarAgentAlreadyInArborsWindow(t *testing.T) {
	sc := newScene(t)
	other := sc.srv.addPaneTo(sc.arbor, "claude", 800)
	sc.procs[801] = 800
	sc.start(sc.arbor)
	_, err := sc.toggle(Target{PaneID: other, Session: "desk", PID: 801}, ProgramClaude)
	if err == nil {
		t.Fatal("expected a refusal")
	}
	if sc.srv.ranAny("swap-pane") {
		t.Error("moved a pane that is already in Arbor's window")
	}
}

func TestSidebarSwapFailureCleansUp(t *testing.T) {
	sc := newScene(t)
	sc.start(sc.arbor)
	before := sc.srv.layout()
	sc.srv.refuse("swap-pane")
	if _, err := sc.toggle(sc.claudeTarget(), ProgramClaude); err == nil {
		t.Fatal("expected the failed swap to be reported")
	}
	sc.srv.refuse("")
	if after := sc.srv.layout(); after != before {
		t.Errorf("a failed swap left things changed:\n%s\nvs\n%s", before, after)
	}
}

// ---- crash recovery and the origin disappearing ----

func TestSidebarCrashRecoveryFromTheMarker(t *testing.T) {
	sc := newScene(t)
	// After a crash the old window only reflows (nobody remembers its custom
	// layout), so this check uses a window with an ordinary one.
	sc.srv.model.win("@1").Layout = "auto-1panes"
	sc.start(sc.arbor)
	before := sc.srv.layout()
	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, Shown)

	// Arbor is killed here: a new Arbor (a new process, a new Sidebar) starts.
	// The old one (pid 4242) is not in the process table.
	next := NewSidebar(sc.d)
	next.OwnPID = func() int { return 5555 }
	n, err := next.RestoreMarked(context.Background())
	if err != nil || n != 1 {
		t.Fatalf("RestoreMarked = %d, %v; want 1, nil", n, err)
	}
	if after := sc.srv.layout(); after != before {
		t.Errorf("crash recovery did not restore exactly:\n%s\nvs\n%s", before, after)
	}
	// Nothing is left to restore.
	if n, _ := next.RestoreMarked(context.Background()); n != 0 {
		t.Errorf("second RestoreMarked restored %d", n)
	}
}

func TestSidebarRecoveryLeavesALiveArborsPaneAlone(t *testing.T) {
	sc := newScene(t)
	sc.start(sc.arbor)
	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, Shown)
	during := sc.srv.layout()
	sc.procs[4242] = 1 // the first Arbor is alive (another window)
	next := NewSidebar(sc.d)
	next.OwnPID = func() int { return 5555 }
	if n, err := next.RestoreMarked(context.Background()); n != 0 || err != nil {
		t.Fatalf("RestoreMarked = %d, %v; want 0, nil", n, err)
	}
	if sc.srv.layout() != during {
		t.Error("a pane shown by a live Arbor was moved")
	}
}

func TestSidebarRecoveryOnlyTouchesMarkedPanes(t *testing.T) {
	sc := newScene(t)
	sc.start(sc.arbor)
	before := sc.srv.layout()
	n, err := sc.sb.RestoreMarked(context.Background())
	if err != nil || n != 0 {
		t.Fatalf("RestoreMarked = %d, %v", n, err)
	}
	for _, prefix := range []string{"swap-pane", "join-pane", "break-pane", "split-window", "send-keys", "set-option"} {
		if sc.srv.ranAny(prefix) {
			t.Errorf("RestoreMarked ran %s with no marked pane", prefix)
		}
	}
	if sc.srv.layout() != before {
		t.Error("layout changed")
	}
	// A pane with some other option, or a malformed marker, is never moved.
	sc.srv.reload()
	sc.srv.model.Panes[sc.srv.model.paneIdx(sc.claude)].Opts = map[string]string{"@arbor-origin": "garbage; kill-server"}
	sc.srv.model.Panes[sc.srv.model.paneIdx(sc.codex)].Opts = map[string]string{"@mine": "x"}
	sc.srv.save()
	if n, _ := sc.sb.RestoreMarked(context.Background()); n != 0 {
		t.Errorf("restored %d panes from markers Arbor did not write", n)
	}
	if sc.srv.ranAny("swap-pane") || sc.srv.ranAny("break-pane") || sc.srv.ranAny("join-pane") {
		t.Error("moved a pane on a malformed marker")
	}
}

func TestSidebarOriginWindowGoneSessionKept(t *testing.T) {
	sc := newScene(t)
	sc.start(sc.arbor)
	mustToggle(t, sc, sc.multiTarget(), ProgramClaude, Shown)
	// The owner closes the window that now holds only the stand-in.
	sc.srv.reload()
	standIn := ""
	for _, p := range sc.srv.model.Panes {
		if p.Opts["@arbor-holder"] == sc.multi {
			standIn = p.ID
		}
	}
	if standIn == "" {
		t.Fatal("no stand-in found")
	}
	i := sc.srv.model.paneIdx(standIn)
	win := sc.srv.model.Panes[i].Win
	sc.srv.model.Panes = append(sc.srv.model.Panes[:i], sc.srv.model.Panes[i+1:]...)
	sc.srv.model.dropIfEmpty(win)
	sc.srv.save()

	mustToggle(t, sc, sc.multiTarget(), ProgramClaude, PutBack)
	sc.srv.reload()
	got := sc.srv.layout()
	// New window in the original session, at the old window number, same name.
	if !strings.Contains(got, "multi:1.0 "+sc.multi) || !strings.Contains(got, " second [") {
		t.Errorf("the pane should be in a new window 1 of session multi, named second:\n%s", got)
	}
	if strings.Contains(got, "desk:0.1") {
		t.Errorf("the pane was left in Arbor's window:\n%s", got)
	}
	for _, line := range strings.Split(got, "\n") {
		if strings.Contains(line, sc.multi) && !strings.HasSuffix(line, "[]") {
			t.Errorf("the marker was not removed: %s", line)
		}
	}
}

func TestSidebarOriginSessionGone(t *testing.T) {
	sc := newScene(t)
	sc.start(sc.arbor)
	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, Shown)
	// The owner closes the agent's only window; its session ends with it.
	sc.srv.reload()
	for _, p := range sc.srv.model.Panes {
		if p.Opts["@arbor-holder"] == sc.claude {
			i := sc.srv.model.paneIdx(p.ID)
			win := p.Win
			sc.srv.model.Panes = append(sc.srv.model.Panes[:i], sc.srv.model.Panes[i+1:]...)
			sc.srv.model.dropIfEmpty(win)
			break
		}
	}
	sc.srv.save()
	if sc.srv.model.hasSession("agent1") {
		t.Fatal("test setup: the session should be gone")
	}

	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, PutBack)
	got := sc.srv.layout()
	if strings.Contains(got, "desk:0.1") {
		t.Errorf("the pane should be in a window of its own, not beside Arbor:\n%s", got)
	}
	// A session with the old name is made again for it, so it is filed under
	// its own name (not under Arbor's session) and v, jump and answering work.
	if !strings.Contains(got, "agent1:0.0 "+sc.claude) || strings.Contains(got, "desk:1.") {
		t.Errorf("the session should be recreated with the agent in it:\n%s", got)
	}
	for _, line := range strings.Split(got, "\n") {
		if strings.Contains(line, sc.claude) && !strings.HasSuffix(line, "[]") {
			t.Errorf("the marker was not removed: %s", line)
		}
	}
	// The stand-in that held the new session's place is gone: one pane per session.
	if n := strings.Count(got, "agent1:"); n != 1 {
		t.Errorf("session agent1 has %d panes, want just the agent:\n%s", n, got)
	}
	// And the agent can be shown again right away.
	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, Shown)
}

// When even recreating the session fails, the pane still leaves Arbor's window
// for a window of its own in Arbor's session.
func TestSidebarOriginSessionGoneAndNotRecreatable(t *testing.T) {
	sc := newScene(t)
	sc.start(sc.arbor)
	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, Shown)
	sc.srv.reload()
	for _, p := range sc.srv.model.Panes {
		if p.Opts["@arbor-holder"] == sc.claude {
			i := sc.srv.model.paneIdx(p.ID)
			win := p.Win
			sc.srv.model.Panes = append(sc.srv.model.Panes[:i], sc.srv.model.Panes[i+1:]...)
			sc.srv.model.dropIfEmpty(win)
			break
		}
	}
	sc.srv.save()
	sc.srv.refuse("new-session")
	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, PutBack)
	got := sc.srv.layout()
	if !strings.Contains(got, "desk:1.0 "+sc.claude) || strings.Contains(got, "desk:0.1") {
		t.Errorf("the pane should get its own window in Arbor's session:\n%s", got)
	}
}

// The marker names the session by id, and the id is what put-back targets.
func TestSidebarTargetsTheSessionById(t *testing.T) {
	sc := newScene(t)
	sc.start(sc.arbor)
	mustToggle(t, sc, sc.multiTarget(), ProgramClaude, Shown)
	sc.srv.reload()
	var mk marker
	for _, p := range sc.srv.model.Panes {
		if p.ID == sc.multi {
			var ok bool
			if mk, ok = parseMarker(p.Opts["@arbor-origin"]); !ok {
				t.Fatalf("bad marker %q", p.Opts["@arbor-origin"])
			}
		}
	}
	if !sessionIDPattern.MatchString(mk.SessionID) {
		t.Fatalf("session id = %q", mk.SessionID)
	}
	// Close the stand-in's window so the pane must be broken out.
	for _, p := range sc.srv.model.Panes {
		if p.Opts["@arbor-holder"] == sc.multi {
			i := sc.srv.model.paneIdx(p.ID)
			win := p.Win
			sc.srv.model.Panes = append(sc.srv.model.Panes[:i], sc.srv.model.Panes[i+1:]...)
			sc.srv.model.dropIfEmpty(win)
			break
		}
	}
	sc.srv.save()
	mustToggle(t, sc, sc.multiTarget(), ProgramClaude, PutBack)
	found := false
	for _, c := range sc.srv.calls() {
		if strings.HasPrefix(c, "break-pane") && strings.Contains(c, "-t "+mk.SessionID+":") {
			found = true
		}
	}
	if !found {
		t.Errorf("break-pane did not target the session id %s; calls: %v", mk.SessionID, sc.srv.calls())
	}
}

// The stand-in turns remain-on-exit off for itself only (a pane option, never
// a session or global one).
func TestSidebarStandInTurnsRemainOnExitOffForItselfOnly(t *testing.T) {
	sc := newScene(t)
	sc.start(sc.arbor)
	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, Shown)
	n := 0
	for _, c := range sc.srv.calls() {
		if strings.Contains(c, "remain-on-exit") {
			n++
			if !strings.HasPrefix(c, "set-option -p -t %") || !strings.HasSuffix(c, "remain-on-exit off") {
				t.Errorf("remain-on-exit set in another way: %s", c)
			}
		}
	}
	if n != 1 {
		t.Errorf("remain-on-exit calls = %d, want 1", n)
	}
}

// The stand-in survives Ctrl-C and end of input, and ends on the done line.
// It runs under every shell tmux might use as its default shell: dash keeps
// the outer shell alive beside the program (bash does not), so Ctrl-\ used to
// reach that shell and end the pane there.
func TestHolderProgramIgnoresInterruptsAndEndsOnTheDoneLine(t *testing.T) {
	shells := []string{"sh"}
	for _, extra := range []string{"/bin/dash", "/bin/bash"} {
		if _, err := os.Stat(extra); err == nil {
			shells = append(shells, extra)
		}
	}
	for _, shell := range shells {
		t.Run(shell, func(t *testing.T) { holderSurvivesSignals(t, shell) })
	}
}

func holderSurvivesSignals(t *testing.T, shell string) {
	cmd := exec.Command(shell, "-c", holderProgram)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	defer syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)

	time.Sleep(300 * time.Millisecond) // let it set its traps
	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGQUIT, syscall.SIGTSTP} {
		syscall.Kill(-cmd.Process.Pid, sig)
	}
	select {
	case err := <-done:
		t.Fatalf("the stand-in ended on a signal: %v", err)
	case <-time.After(500 * time.Millisecond):
	}
	io.WriteString(stdin, "something else\n")
	io.WriteString(stdin, holderDone+"\n")
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("exit: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the stand-in did not end on the done line")
	}
}

func TestHolderProgramWaitsOnEndOfInput(t *testing.T) {
	cmd := exec.Command("sh", "-c", holderProgram)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	defer syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	stdin.Close() // Ctrl-D
	select {
	case err := <-done:
		t.Fatalf("the stand-in ended on end of input: %v", err)
	case <-time.After(2500 * time.Millisecond):
	}
}

// A marker whose owner process id is reused by some other program does not
// keep the pane from being put back.
func TestSidebarRecoveryIgnoresAReusedProcessId(t *testing.T) {
	for _, c := range []struct {
		name     string
		theirs   string
		restored int
	}{{"another program has the pid", "vim", 1}, {"the same program is alive", "arbor", 0}} {
		t.Run(c.name, func(t *testing.T) {
			sc := newScene(t)
			sc.srv.model.win("@1").Layout = "auto-1panes"
			sc.start(sc.arbor)
			mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, Shown)
			sc.procs[4242] = 1 // the old Arbor's pid is in the process table
			next := NewSidebar(sc.d)
			next.OwnPID = func() int { return 5555 }
			next.ProcName = func(_ context.Context, pid int) string {
				if pid == 4242 {
					return c.theirs
				}
				return "arbor"
			}
			n, err := next.RestoreMarked(context.Background())
			if err != nil || n != c.restored {
				t.Errorf("RestoreMarked = %d, %v; want %d", n, err, c.restored)
			}
		})
	}
}

// The swap happened but tmux's answer was lost (a timeout): Arbor looks where
// the pane is, finds it beside Arbor and carries on as shown, with the marker.
func TestSidebarSwapThatTimedOutCountsAsShown(t *testing.T) {
	sc := newScene(t)
	sc.start(sc.arbor)
	before := sc.srv.layout()
	sc.srv.failAfter("swap-pane")
	got, err := sc.toggle(sc.claudeTarget(), ProgramClaude)
	sc.srv.failAfter("")
	if err != nil || got != Shown {
		t.Fatalf("Toggle = %v, %v; want Shown, nil", got, err)
	}
	if sc.sb.ShownPane() != sc.claude || !strings.Contains(sc.srv.layout(), "desk:0.1 "+sc.claude) {
		t.Fatalf("not shown:\n%s", sc.srv.layout())
	}
	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, PutBack)
	if after := sc.srv.layout(); after != before {
		t.Errorf("not restored:\n%s\nvs\n%s", before, after)
	}
}

func TestSidebarStandInGoneButWindowKept(t *testing.T) {
	sc := newScene(t)
	// The agent's window has a second pane, so it survives the stand-in.
	friend := sc.srv.addPaneTo(sc.multi, "tail", 650)
	_ = friend
	sc.srv.model.win(sc.srv.model.Panes[sc.srv.model.paneIdx(sc.multi)].Win).Layout = "multi-two"
	sc.start(sc.arbor)
	before := sc.srv.layout()
	mustToggle(t, sc, sc.multiTarget(), ProgramClaude, Shown)
	// Only the stand-in is closed.
	sc.srv.reload()
	for _, p := range sc.srv.model.Panes {
		if p.Opts["@arbor-holder"] == sc.multi {
			i := sc.srv.model.paneIdx(p.ID)
			sc.srv.model.Panes = append(sc.srv.model.Panes[:i], sc.srv.model.Panes[i+1:]...)
			break
		}
	}
	sc.srv.save()
	mustToggle(t, sc, sc.multiTarget(), ProgramClaude, PutBack)
	if after := sc.srv.layout(); after != before {
		t.Errorf("joining back into the window did not restore it:\n%s\nvs\n%s", before, after)
	}
}

// Arbor crashed after writing the marker but before the swap: the pane is
// still at home, so recovery must not swap it away.
func TestSidebarRecoveryOfAnIncompleteShow(t *testing.T) {
	sc := newScene(t)
	sc.srv.model.win("@1").Layout = "auto-1panes"
	sc.start(sc.arbor)
	before := sc.srv.layout()
	// Do the first two steps of a show by hand: the stand-in and the marker.
	holder, _, err := sc.d.splitHolder(context.Background(), sc.arbor, sidebarSize, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sc.d.tmux(context.Background(), sc.d.Timeout, holderTagChain(holder, sc.claude)...); err != nil {
		t.Fatal(err)
	}
	mk := marker{Owner: 4242, Holder: holder, SessionID: "$9", Session: "agent1", WindowID: "@2", WindowIndex: 0, PaneIndex: 0, Layout: "claude-layout", WindowName: "agent1"}
	if _, err := sc.d.tmux(context.Background(), sc.d.Timeout, "set-option", "-p", "-t", sc.claude, originOption, mk.String()); err != nil {
		t.Fatal(err)
	}
	next := NewSidebar(sc.d)
	next.OwnPID = func() int { return 5555 }
	if n, err := next.RestoreMarked(context.Background()); err != nil || n != 1 {
		t.Fatalf("RestoreMarked = %d, %v", n, err)
	}
	if sc.srv.ranAny("swap-pane") {
		t.Error("swapped a pane that never left home")
	}
	if after := sc.srv.layout(); after != before {
		t.Errorf("not as before:\n%s\nvs\n%s", before, after)
	}
}

// A put-back that fails keeps the pane shown, so v or quit can try again.
func TestSidebarFailedPutBackCanBeRetried(t *testing.T) {
	sc := newScene(t)
	sc.start(sc.arbor)
	before := sc.srv.layout()
	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, Shown)
	sc.srv.refuse("swap-pane")
	if err := sc.sb.Hide(context.Background()); err == nil {
		t.Fatal("expected the failed swap to be reported")
	}
	if sc.sb.ShownPane() != sc.claude {
		t.Fatal("the failed put-back forgot the shown pane")
	}
	sc.srv.refuse("")
	if err := sc.sb.Hide(context.Background()); err != nil {
		t.Fatalf("retry: %v", err)
	}
	if after := sc.srv.layout(); after != before {
		t.Errorf("retry did not restore:\n%s\nvs\n%s", before, after)
	}
}

func TestSidebarHideWhenTheAgentEnded(t *testing.T) {
	sc := newScene(t)
	sc.start(sc.arbor)
	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, Shown)
	sc.srv.reload()
	i := sc.srv.model.paneIdx(sc.claude)
	win := sc.srv.model.Panes[i].Win
	sc.srv.model.Panes = append(sc.srv.model.Panes[:i], sc.srv.model.Panes[i+1:]...)
	sc.srv.model.relayout(win)
	sc.srv.save()
	if err := sc.sb.Hide(context.Background()); err != nil {
		t.Errorf("Hide after the agent ended: %v", err)
	}
	if sc.sb.ShownPane() != "" {
		t.Error("the pane is gone, so nothing is shown")
	}
	// The stand-in that held its place must not be left behind, and Arbor's
	// window has its own layout again.
	got := sc.srv.layout()
	if strings.Contains(got, "agent1:0.0 %") && strings.Count(got, "agent1:") > 0 {
		t.Errorf("the stand-in was left in the agent's window:\n%s", got)
	}
	if !strings.Contains(got, "desk:0.0 "+sc.arbor+" @1 arbor-layout") {
		t.Errorf("Arbor's window did not get its layout back:\n%s", got)
	}
}

// Someone cleared the marker while the agent was shown: the pane is no longer
// Arbor's to move (it stays beside Arbor), but the stand-in still goes.
func TestSidebarHideWhenTheMarkerWasCleared(t *testing.T) {
	sc := newScene(t)
	sc.start(sc.arbor)
	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, Shown)
	sc.srv.reload()
	delete(sc.srv.model.Panes[sc.srv.model.paneIdx(sc.claude)].Opts, "@arbor-origin")
	sc.srv.save()
	if err := sc.sb.Hide(context.Background()); err != nil {
		t.Fatal(err)
	}
	got := sc.srv.layout()
	if sc.sb.ShownPane() != "" || strings.Contains(got, "agent1:") {
		t.Errorf("shown %q, layout:\n%s", sc.sb.ShownPane(), got)
	}
	if !strings.Contains(got, "desk:0.1 "+sc.claude) {
		t.Errorf("the pane should stay where it is:\n%s", got)
	}
}

func TestOriginSession(t *testing.T) {
	m := marker{Owner: 7, Holder: "%12", SessionID: "$4", Session: "agent-1", WindowID: "@3", WindowIndex: 2, PaneIndex: 1, Layout: "l", WindowName: "w"}
	if s, ok := OriginSession(m.String()); !ok || s != "agent-1" {
		t.Errorf("OriginSession = %q, %v", s, ok)
	}
	for _, bad := range []string{"", "  ", "agent-1", "1|%1|$1|bad name|@1|0|0|l|n"} {
		if s, ok := OriginSession(bad); ok || s != "" {
			t.Errorf("OriginSession(%q) = %q, %v", bad, s, ok)
		}
	}
}

func TestMarkerRoundTrip(t *testing.T) {
	m := marker{Owner: 7, Holder: "%12", SessionID: "$4", Session: "agent-1", WindowID: "@3", WindowIndex: 2, PaneIndex: 1,
		Layout: "bb62,159x48,0,0{79x48,0,0,0,79x48,80,0,1}", WindowName: "my | odd name"}
	got, ok := parseMarker(m.String())
	if !ok || got != m {
		t.Errorf("round trip = %+v, %v", got, ok)
	}
	for _, bad := range []string{"", "x", "1|%1|$1|ok|@1|0|0|l", "a|%1|$1|ok|@1|0|0|l|n", "1|1|$1|ok|@1|0|0|l|n", "1|%1|$1|bad name|@1|0|0|l|n",
		"1|%1|$1|ok|1|0|0|l|n", "1|%1|$1|ok|@1|-1|0|l|n", "1|%1|1|ok|@1|0|0|l|n", "1|%1|ok|@1|0|0|l|n"} {
		if _, ok := parseMarker(bad); ok {
			t.Errorf("parseMarker(%q) accepted a bad marker", bad)
		}
	}
}
