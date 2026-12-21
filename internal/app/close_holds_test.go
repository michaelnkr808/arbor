package app

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/autopilot"
	"github.com/michaelnkr808/arbor/internal/inboxview"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// One question, "does a close hold this agent" (close_holds.go), asked by
// four places: the row keys (closeBusyOn), :restart's plan (closeRestartWhy),
// :autopilot (closeHolds) and the stale-brief nudge (closeKeys). They must
// never disagree.

// holdAnswers is what the four checks say of one listed row.
func holdAnswers(m *Model, x agentsview.RestartRow) map[string]bool {
	return map[string]bool{
		"closeBusyOn":     m.closeBusyOn(x.Key) != "",
		"closeRestartWhy": m.closeRestartWhy(x.Key, x.TmuxName, x.Pane) != "",
		"closeHolds":      m.closeHolds(x.TmuxName, x.Pane),
		"closeKeys":       slices.Contains(m.closeKeys(), x.Key),
	}
}

// claimsOnlyHere takes every claim out of the claim file, so that only this
// window's own close state can hold an agent (the file would hold it
// whichever way the checks match).
func claimsOnlyHere(t *testing.T, m *Model) {
	t.Helper()
	claims, err := m.ws.CloseClaims(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for key, c := range claims {
		if err := m.ws.ReleaseClose(key, c.Token, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
}

// toGreeting runs boss's close to the lead's greeting, then lists its new
// conversation (a new row key, a new pane) in place of the old.
func (r *closeEnv) toGreeting(t *testing.T) {
	t.Helper()
	r.ask(t, "boss")
	r.set(t, "boss", "working")
	r.finish(t, "boss")
	if r.m.closing.phase != closeGreeting {
		t.Fatalf("phase %v %q", r.m.closing.phase, r.m.notice)
	}
	r.list(nil, "boss")
	r.poll(t)
}

func TestEveryCloseHoldCheckAgrees(t *testing.T) {
	phases := map[string]closePhase{"confirm": closeConfirm, "typing": closeTyping, "waiting": closeWaiting, "stopping": closeStopping, "starting": closeStarting}
	// want is the names of the rows every check must hold; perCheck, when set,
	// is the answer of each check for every row instead, for the one state
	// where they differ on purpose.
	type holdState struct {
		name     string
		setup    func(t *testing.T, r *closeEnv)
		want     []string
		perCheck map[string]bool
	}
	states := []holdState{
		{"no close", func(*testing.T, *closeEnv) {}, nil, nil},
		{"waiting its turn in a project's close", func(t *testing.T, r *closeEnv) {
			r.startProjectClose(t)
			claimsOnlyHere(t, r.m)
		}, []string{"boss", "spec", "solo"}, nil},
		{"lead greeting on its new pane and row", func(t *testing.T, r *closeEnv) {
			r.toGreeting(t)
			claimsOnlyHere(t, r.m)
		}, []string{"boss"}, nil},
		{"a project close at its y/n question", func(t *testing.T, r *closeEnv) {
			r.closeStartsApart()
			r.m.agents.PointAgentsAt("head:" + r.a.ID)
			colon(r.m, "close")
			if r.m.closeAll == nil || !r.m.closeAll.confirm {
				t.Fatalf("no question: %q", r.m.notice)
			}
		}, nil, nil}, // nothing is held before y
		{"a claim file nobody can read", func(t *testing.T, r *closeEnv) {
			path := r.m.ws.CloseClaimPath()
			_ = os.Remove(path)
			if err := os.Mkdir(path, 0o700); err != nil {
				t.Fatal(err)
			}
		}, nil, map[string]bool{
			// Only :restart (which could stop an agent another window is
			// closing) refuses; the row keys, :autopilot and the nudge's
			// keys go on, as no close of this window holds anything.
			"closeBusyOn": false, "closeHolds": false, "closeKeys": false, "closeRestartWhy": true,
		}},
		{"this window's own leftover claim", func(t *testing.T, r *closeEnv) {
			for _, x := range r.m.agents.RestartRows() {
				if x.Name == "spec" {
					c := workspace.CloseClaim{Token: newCloseToken(), Session: x.TmuxName, Pane: x.Pane, Until: time.Now().Add(time.Hour)}
					if err := r.m.ws.ClaimClose(workspace.CloseKey(r.a.ID, "spec"), c, time.Now()); err != nil {
						t.Fatal(err)
					}
				}
			}
		}, []string{"spec"}, nil},
		{"another window's claim", func(t *testing.T, r *closeEnv) {
			rows := r.m.agents.RestartRows()
			for _, x := range rows {
				if x.Name == "spec" {
					c := workspace.CloseClaim{Token: "other-window", Session: x.TmuxName, Pane: x.Pane, Until: time.Now().Add(time.Hour)}
					if err := r.m.ws.ClaimClose(workspace.CloseKey(r.a.ID, "spec"), c, time.Now()); err != nil {
						t.Fatal(err)
					}
				}
			}
		}, []string{"spec"}, nil},
		{"a lost claim, the close not looking yet", func(t *testing.T, r *closeEnv) {
			r.ask(t, "spec")
			runOutClaim(t, r.m, r.m.closing.claimKey, r.m.closing.token)
		}, []string{"spec"}, nil},
		{"a lost claim, the close ended: another window holds it", func(t *testing.T, r *closeEnv) {
			r.ask(t, "spec")
			key, token, session, pane := r.m.closing.claimKey, r.m.closing.token, r.m.closing.target.Session, r.m.closing.target.Pane
			_ = r.m.ws.ReleaseClose(key, token, time.Now())
			other := workspace.CloseClaim{Token: "other-window", Session: session, Pane: pane, Until: time.Now().Add(time.Hour)}
			if err := r.m.ws.ClaimClose(key, other, time.Now()); err != nil {
				t.Fatal(err)
			}
			r.set(t, "spec", "working")
			r.finish(t, "spec") // its next action finds the claim lost
			if r.m.closing.phase != closeNone {
				t.Fatalf("the close went on: %v", r.m.closing.phase)
			}
		}, []string{"spec"}, nil},
		{"a lost claim, the close ended: it ran out", func(t *testing.T, r *closeEnv) {
			r.ask(t, "spec")
			runOutClaim(t, r.m, r.m.closing.claimKey, r.m.closing.token)
			r.set(t, "spec", "working")
			r.finish(t, "spec") // its next action finds the claim lost
			if r.m.closing.phase != closeNone {
				t.Fatalf("the close went on: %v", r.m.closing.phase)
			}
		}, nil, nil},
	}
	for name, phase := range phases {
		states = append(states, holdState{"a close in the phase " + name, func(t *testing.T, r *closeEnv) {
			r.ask(t, "spec")
			r.m.closing.phase = phase
			claimsOnlyHere(t, r.m)
		}, []string{"spec"}, nil})
	}
	for _, st := range states {
		t.Run(st.name, func(t *testing.T) {
			r := newCloseEnv(t)
			st.setup(t, r)
			rows := r.m.agents.RestartRows()
			if len(rows) < 3 {
				t.Fatalf("rows %v", rows)
			}
			for _, x := range rows {
				for check, got := range holdAnswers(r.m, x) {
					want := slices.Contains(st.want, x.Name)
					if st.perCheck != nil {
						want = st.perCheck[check]
					}
					if got != want {
						t.Errorf("%s says %v of %s (key %s, session %s, pane %s), want %v", check, got, x.Name, x.Key, x.TmuxName, x.Pane, want)
					}
				}
			}
		})
	}
}

// The repro: a lead started again keeps its close in the greeting for up to
// ten minutes, on a new row key. w on that row paused the lead and the close
// timed out without its first message; the row is refused now.
func TestWOnALeadsNewRowIsRefusedWhileItsCloseGreets(t *testing.T) {
	r := newCloseEnv(t)
	r.toGreeting(t)
	selectAgent(t, r.m, "boss")
	row, ok := r.m.agents.CursorRow()
	if !ok || row.Key == r.m.closing.key {
		t.Fatalf("the cursor is not on the lead's new row: %+v (close key %s)", row, r.m.closing.key)
	}
	r.m.notice = ""
	r.m.oneOnAgent(row, "w", func() { t.Error("w acted on a lead whose close is greeting it") })
	if !strings.Contains(r.m.notice, "is under way on that agent") {
		t.Errorf("notice %q", r.m.notice)
	}
}

// closeHoldOn matches an agent by row key, tmux name and pane, each of them
// the old or the new one of a close.
func TestCloseHoldOnMatchesTheOldAndTheNewIdentity(t *testing.T) {
	r := newCloseEnv(t)
	m := r.m
	m.closing = closeState{phase: closeGreeting, key: "k-old", name: "boss", target: autopilot.Target{Session: "boss", Pane: "%1"}, newName: "boss-2", newPane: "%2"}
	for _, c := range []struct {
		key, session, pane string
		held               bool
	}{
		{"k-old", "", "", true}, {"", "boss", "", true}, {"", "", "%1", true},
		{"", "boss-2", "", true}, {"", "", "%2", true},
		{"k-other", "other", "%3", false}, {"", "", "", false},
	} {
		if got := m.closeHoldOn(c.key, c.session, c.pane, &closeClaimsNow{}).kind != closeHeldByNone; got != c.held {
			t.Errorf("closeHoldOn(%q, %q, %q) = %v, want %v", c.key, c.session, c.pane, got, c.held)
		}
	}
}

// The keeper is made on first use, once, when two goroutines get there at
// the same time (a quit's give-back and the shutdown): run under -race.
func TestTheKeeperIsMadeOnceFromTwoGoroutines(t *testing.T) {
	ws := newCloseEnv(t).m.ws
	for i := 0; i < 50; i++ {
		m := &Model{ws: ws}
		var wg sync.WaitGroup
		got := make([]*closeKeeper, 8)
		for j := range got {
			wg.Add(1)
			go func() { defer wg.Done(); got[j] = m.keeper() }()
		}
		wg.Wait()
		for _, k := range got {
			if k != got[0] {
				t.Fatal("two keepers were made")
			}
		}
	}
}

// A home Arbor can't reach for a moment does not stop the keeper for good,
// and does not end the close with "taken over": the claim is written again
// once the home is back.
func TestAHomeThatCannotBeReadForAMomentIsNotALostClaim(t *testing.T) {
	r := newCloseEnv(t)
	r.ask(t, "spec")
	m := r.m
	key, token := m.closing.claimKey, m.closing.token
	k := m.keeper()
	home := m.ws.Home()
	away := home + ".away"
	if err := os.Rename(home, away); err != nil {
		t.Fatal(err)
	}
	back := false
	restore := func() {
		if !back {
			back = true
			if err := os.Rename(away, home); err != nil {
				t.Fatal(err)
			}
		}
	}
	t.Cleanup(restore)
	if !k.renew(make(chan struct{})) {
		t.Error("the keeper stopped for good because the home could not be reached")
	}
	if m.closeClaimLost(&m.closing) || k.isLost(token) {
		t.Error("an unreachable home counted as a lost claim")
	}
	restore()
	before := k.until(key, token)
	if !k.renew(make(chan struct{})) {
		t.Fatal("the keeper stopped")
	}
	if k.isLost(token) || !k.until(key, token).After(before) {
		t.Errorf("the claim was not renewed after the home came back (lost %v)", k.isLost(token))
	}
	if c, _ := m.ws.CloseClaims(time.Now()); c[key].Token != token {
		t.Errorf("the claim file does not hold the claim: %+v", c[key])
	}
}

// A claim past its end counts as lost, even when the file can't be read.
func TestAClaimPastItsEndIsLostEvenWhenTheFileCannotBeRead(t *testing.T) {
	r := newCloseEnv(t)
	r.ask(t, "spec")
	m := r.m
	key, token := m.closing.claimKey, m.closing.token
	k := m.keeper()
	k.mu.Lock()
	c := k.claims[key]
	c.Until = time.Now().Add(-time.Second)
	k.claims[key] = c
	k.mu.Unlock()
	path := filepath.Join(m.ws.Home(), workspace.CloseClaimFile)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o700); err != nil { // a file that can't be read
		t.Fatal(err)
	}
	if got := m.closeLostKind()(key, token); got != lostRanOut {
		t.Errorf("kind %v, want lostRanOut", got)
	}
	k.renew(make(chan struct{}))
	if k.lostHow(token) != lostRanOut {
		t.Errorf("the keeper found it %v", k.lostHow(token))
	}
}

// After Arbor was suspended past the lease the reasons say so, not "not seen
// working" or "another window is typing".
func TestASuspendedWindowSaysItsLockRanOut(t *testing.T) {
	t.Run("not seen working", func(t *testing.T) {
		r := newCloseEnv(t)
		r.ask(t, "spec")
		runOutClaim(t, r.m, r.m.closing.claimKey, r.m.closing.token)
		r.m.closeTimedOut(&r.m.closing, "unseen")
		if n := r.m.notice; !strings.Contains(n, "ran out while Arbor was not running") || strings.Contains(n, "not seen working") || r.stops != 0 {
			t.Errorf("notice %q", n)
		}
	})
	t.Run("taken by another window", func(t *testing.T) {
		r := newCloseEnv(t)
		r.ask(t, "spec")
		stealClaim(t, r.m, r.m.closing.claimKey, r.m.closing.token)
		r.m.closeTimedOut(&r.m.closing, "unseen")
		if n := r.m.notice; !strings.Contains(n, "taken over by another window") {
			t.Errorf("notice %q", n)
		}
	})
	t.Run("not suspended: the old reason stays", func(t *testing.T) {
		r := newCloseEnv(t)
		r.ask(t, "spec")
		r.m.closeTimedOut(&r.m.closing, "unseen")
		if n := r.m.notice; !strings.Contains(n, "not seen working on /close") {
			t.Errorf("notice %q", n)
		}
	})
	t.Run("typing lock", func(t *testing.T) {
		for _, suspended := range []bool{true, false} {
			r := newCloseEnv(t)
			r.ask(t, "spec")
			c := &r.m.closing
			c.phase, c.busy = closeTyping, true
			c.typeBy = r.m.oneNow().Add(-time.Minute)
			c.claimUntil = time.Now().Add(time.Minute)
			if suspended {
				c.claimUntil = time.Now().Add(-time.Second)
			}
			r.m.closeUpdateOne(c, closeTypedMsg{token: c.token, name: "spec", err: errors.New("another Arbor window is typing into an agent"), lockBusy: true})
			n := r.m.notice
			if suspended && (!strings.Contains(n, "ran out while Arbor was not running") || strings.Contains(n, "another Arbor window")) {
				t.Errorf("suspended: notice %q", n)
			}
			if !suspended && !strings.Contains(n, "another Arbor window is typing") {
				t.Errorf("not suspended: notice %q", n)
			}
		}
	})
}

// closeOthersInProject and ClosingAgent agree on a claim file nobody can
// read: both say held, the first with a plain reason.
func TestAnUnreadableClaimFileIsHeldEverywhere(t *testing.T) {
	r := newCloseEnv(t)
	m := r.m
	m.closeAll = &closeBatch{projectID: r.a.ID, project: "proj"}
	if why := m.closeOthersInProject(); why != "" {
		t.Fatalf("held with no claim: %q", why)
	}
	path := filepath.Join(m.ws.Home(), workspace.CloseClaimFile)
	_ = os.Remove(path)
	if err := os.Mkdir(path, 0o700); err != nil { // a file that can't be read
		t.Fatal(err)
	}
	why := m.closeOthersInProject()
	if !strings.Contains(why, "can't read the close claims in "+path+": ") {
		t.Errorf("reason %q", why)
	}
	if !m.ws.ClosingAgent("spec", "", time.Now()) {
		t.Error("ClosingAgent does not hold on a file nobody can read")
	}
	if m.closeHolds("spec", "") || m.closeBusyOn(closeKeyOf(t, m, "spec")) != "" {
		t.Error("an unreadable file locks the row keys or :autopilot")
	}
	if why := m.closeRestartWhy("", "spec", ""); !strings.Contains(why, "can't read the close claims in "+path+": ") {
		t.Errorf(":restart's reason %q", why)
	}
	batch := m.closeAll
	m.closeAll = nil // the stand-in batch above is put back after
	selectAgent(t, m, "spec")
	colon(m, "close")
	if m.closing.phase != closeNone || !strings.Contains(m.notice, "can't read the close claims in "+path+": ") {
		t.Errorf(":close went on with a file nobody can read: phase %v notice %q", m.closing.phase, m.notice)
	}
	m.closeAll = batch
	// A damaged file is moved aside by both, and neither holds after.
	_ = os.Remove(path)
	if err := os.WriteFile(path, []byte("{damaged"), 0o600); err != nil {
		t.Fatal(err)
	}
	if why := m.closeOthersInProject(); why != "" {
		t.Errorf("a damaged file was held: %q", why)
	}
	// Another window's claim in the project holds the lead.
	if err := m.ws.ClaimClose(workspace.CloseKey(r.a.ID, "spec"), workspace.CloseClaim{Token: "other-window", Until: time.Now().Add(time.Hour)}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if why := m.closeOthersInProject(); !strings.Contains(why, "another window's close of an agent of proj") {
		t.Errorf("reason %q", why)
	}
}

// closeKeyOf is the row key of the agent called name.
func closeKeyOf(t *testing.T, m *Model, name string) string {
	t.Helper()
	for _, x := range m.agents.RestartRows() {
		if x.Name == name {
			return x.Key
		}
	}
	t.Fatalf("no row %s", name)
	return ""
}

// A claim this window left behind (its close ended, the give-back is
// pending) is called this window's, not another window's.
func TestAnOwnLeftoverClaimIsNotCalledAnotherWindows(t *testing.T) {
	r := newCloseEnv(t)
	for _, x := range r.m.agents.RestartRows() {
		if x.Name == "spec" {
			_ = r.m.ws.ClaimClose(workspace.CloseKey(r.a.ID, "spec"), workspace.CloseClaim{Token: newCloseToken(), Session: x.TmuxName, Pane: x.Pane, Until: time.Now().Add(time.Hour)}, time.Now())
		}
	}
	why := r.m.closeBusyOn(closeKeyOf(t, r.m, "spec"))
	if !strings.Contains(why, "this window") || strings.Contains(why, "another window") {
		t.Errorf("reason %q", why)
	}
}

// The refusal's ":close off" hint shows only for a close of this window.
func TestTheCloseOffHintIsOnlyForThisWindowsCloses(t *testing.T) {
	r := newCloseEnv(t)
	selectAgent(t, r.m, "spec")
	row, _ := r.m.agents.CursorRow()
	c := workspace.CloseClaim{Token: "other-window", Session: row.TmuxName, Pane: "", Until: time.Now().Add(time.Hour)}
	for _, x := range r.m.agents.RestartRows() {
		if x.Name == "spec" {
			c.Pane = x.Pane
		}
	}
	if err := r.m.ws.ClaimClose(workspace.CloseKey(r.a.ID, "spec"), c, time.Now()); err != nil {
		t.Fatal(err)
	}
	r.m.oneOnAgent(row, "w", func() { t.Error("w acted") })
	if !strings.Contains(r.m.notice, "being closed in another window") || strings.Contains(r.m.notice, ":close off") {
		t.Errorf("another window: %q", r.m.notice)
	}
	_ = r.m.ws.ReleaseClose(workspace.CloseKey(r.a.ID, "spec"), "other-window", time.Now())
	r.ask(t, "spec")
	r.m.oneOnAgent(row, "w", func() { t.Error("w acted") })
	if !strings.Contains(r.m.notice, "(:close off stops it while it waits)") {
		t.Errorf("own close: %q", r.m.notice)
	}
}

// A lead that was talked to before its first message names its brief; with
// no path known the notice says so and never prints empty brackets.
func TestTheBriefHintNeverPrintsEmptyBrackets(t *testing.T) {
	if got := closeBriefHint(""); strings.Contains(got, "()") || got == "" {
		t.Errorf("hint %q", got)
	}
	if got := closeBriefHint("/p/brief.md"); !strings.Contains(got, "(/p/brief.md)") {
		t.Errorf("hint %q", got)
	}
	r := newCloseEnv(t)
	r.toGreeting(t)
	c := &r.m.closing
	want := c.briefPath
	if want == "" {
		t.Fatal("the lead has no brief path")
	}
	r.m.closeUpdateOne(c, closeGreetedMsg{token: c.token, spoken: true})
	if !strings.Contains(r.m.notice, "("+want+")") || strings.Contains(r.m.notice, "()") {
		t.Errorf("notice %q", r.m.notice)
	}
}

// ---- the claim file that can't be read, for the nudge and the autopilot ----

// unreadableClaims makes a claim file nobody can read (a folder in its place).
func unreadableClaims(t *testing.T, ws *workspace.Workspace) string {
	t.Helper()
	path := ws.CloseClaimPath()
	_ = os.Remove(path)
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

// An unreadable claim file does not silence the stale-brief nudge for every
// agent (the row keys go on too); a claim that is read still does.
func TestAnUnreadableClaimFileDoesNotSilenceTheNudge(t *testing.T) {
	now := time.Now()
	ws := workspace.Open(t.TempDir())
	brief := ws.BriefPath("p1")
	if err := os.MkdirAll(filepath.Dir(brief), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(brief, []byte("# Brief\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	old := now.Add(-3 * 24 * time.Hour)
	if err := os.Chtimes(brief, old, old); err != nil {
		t.Fatal(err)
	}
	mem := map[string]time.Time{workspace.ActivityKey("p1", "lead"): now.Add(-time.Hour)}
	seen := []inboxview.LeadSeen{{Key: "k", Name: "lead", TmuxName: "lead", ProjectID: "p1", Project: "proj"}}
	targets := map[string]leadTarget{"k": {target: autopilotTestTarget, usable: true, idle: true}}
	text := inboxview.NudgeText(brief, 3)

	unreadableClaims(t, ws)
	d, log := autopilotDesk(t, claudeEmpty, claudeEmpty, claudeTyped(text))
	out := leadKeepRun(ws, seen, targets, mem, "", now, 2, newAutopilotSender(d).Send)
	if len(out.events) != 1 || len(autopilotTyped(t, log)) == 0 {
		t.Errorf("an unreadable claim file silenced the nudge: events %v typed %q", out.events, autopilotTyped(t, log))
	}
}

// :autopilot's start refuses on a claim file nobody can read, naming the file
// and the error: a run types into its agent for as long as it lives, so
// guessing "free" could act on an agent another window is closing.
func TestAnAutopilotStartIsRefusedOnAnUnreadableClaimFile(t *testing.T) {
	r := newCloseEnv(t)
	ws := r.m.ws
	target := autopilot.Target{Name: "spec", Session: "spec", Pane: "%9"}
	if why, _ := autopilotClaimRefusal(ws, target, time.Now()); why != "" {
		t.Fatalf("refused with no claim: %q", why)
	}
	path := unreadableClaims(t, ws)
	why, logText := autopilotClaimRefusal(ws, target, time.Now())
	if !strings.HasSuffix(why, "(see the log)") || len("Autopilot did not start: "+why) > 80 {
		t.Errorf("refusal %q (must fit 80 columns)", why)
	}
	if !strings.Contains(logText, "can't read the close claims in "+path+": ") || !strings.Contains(logText, "check that file's permissions") {
		t.Errorf("log line %q", logText)
	}
	// A claim that is read refuses it too, with its own words.
	_ = os.Remove(path)
	c := workspace.CloseClaim{Token: "other-window", Session: "spec", Pane: "%9", Until: time.Now().Add(time.Hour)}
	if err := ws.ClaimClose(workspace.CloseKey(r.a.ID, "spec"), c, time.Now()); err != nil {
		t.Fatal(err)
	}
	if why, _ := autopilotClaimRefusal(ws, target, time.Now()); !strings.Contains(why, "is being closed") {
		t.Errorf("a held agent: %q", why)
	}
}

// A project close whose claims can't be written says which file.
func TestAClaimThatCannotBeWrittenNamesTheFile(t *testing.T) {
	r := newCloseEnv(t)
	m := r.m
	it := &closeItem{key: "k", name: "spec"}
	b := &closeBatch{projectID: r.a.ID, project: "proj", items: []*closeItem{it}, claiming: true}
	m.closeAll = b
	m.closeAllClaimed(closeAllClaimedMsg{batch: b, errs: []error{errors.New("disk full")}})
	want := "its close claim could not be written in " + m.ws.CloseClaimPath() + " (disk full)"
	if !strings.Contains(it.result, want) {
		t.Errorf("result %q, want it to contain %q", it.result, want)
	}
}

// The p refusal's ":close off" hint shows only for a close of this window.
func TestThePRefusalShowsTheCloseOffHintOnlyForThisWindowsCloses(t *testing.T) {
	r := newCloseEnv(t)
	m := r.m
	key := closeKeyOf(t, m, "spec")
	var session, pane string
	for _, x := range m.agents.RestartRows() {
		if x.Key == key {
			session, pane = x.TmuxName, x.Pane
		}
	}
	// What the p handler does with a busy agent, for each kind of close.
	say := func() string {
		why := m.closeBusyOn(key)
		if why == "" {
			return ""
		}
		return m.inboxPauseRefusal(key, why)
	}
	c := workspace.CloseClaim{Token: "other-window", Session: session, Pane: pane, Until: time.Now().Add(time.Hour)}
	if err := m.ws.ClaimClose(workspace.CloseKey(r.a.ID, "spec"), c, time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := say(); !strings.Contains(got, "another window") || strings.Contains(got, ":close off") {
		t.Errorf("another window's close: %q", got)
	}
	_ = m.ws.ReleaseClose(workspace.CloseKey(r.a.ID, "spec"), "other-window", time.Now())
	r.ask(t, "spec")
	if got := say(); !strings.Contains(got, "(:close off stops it while it waits)") {
		t.Errorf("this window's close: %q", got)
	}
}
