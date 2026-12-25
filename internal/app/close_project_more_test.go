package app

import (
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// :close on a project's heading, the review's round: who waits for the
// owner, the check at each agent's turn, the readers with agents waiting
// their turn, the tokens, the typing lock, :restart, quitting, and the
// claims every window sees.

// startProjectClose runs :close on the project's heading and y: spec and
// solo start at once, boss (the lead) waits its turn.
func (r *closeEnv) startProjectClose(t *testing.T) {
	t.Helper()
	r.closeStartsApart()
	m := r.m
	m.agents.PointAgentsAt("head:" + r.a.ID)
	colon(m, "close")
	if m.closeAll == nil {
		t.Fatalf("no pane: %q", m.notice)
	}
	closeStep(m, pressCmd(m, "y"))
	if typed := r.closeTyped(); len(typed) != 2 || inList(typed, r.paneOf("boss")) {
		t.Fatalf("typed /close into %v; notice %q", typed, m.notice)
	}
}

// finishTeam has spec and solo work on /close, write the summary and be
// idle again, with boss in bossState meanwhile.
func (r *closeEnv) finishTeam(t *testing.T, bossState string) {
	t.Helper()
	r.list(map[string]string{"spec": "working", "solo": "working", "boss": bossState})
	r.poll(t)
	r.afterPoll()
	r.says(t, "spec", closeSummaryText)
	r.says(t, "solo", closeSummaryText)
	r.list(map[string]string{"boss": bossState})
	r.poll(t)
	r.afterPoll()
}

// itemOf is the item of the project's close for the agent name.
func itemOf(t *testing.T, m *Model, name string) *closeItem {
	t.Helper()
	for _, it := range m.closeAll.items {
		if it.name == name {
			return it
		}
	}
	t.Fatalf("no item %s", name)
	return nil
}

// An agent whose /close starts asking the owner is named on the bottom
// line, as a single :close names it; the lead still waits.
func TestAProjectCloseSaysWhoWaitsForYou(t *testing.T) {
	r := newCloseEnv(t)
	r.startProjectClose(t)
	m := r.m
	r.list(map[string]string{"spec": "needs-you", "solo": "working"})
	r.poll(t)
	r.afterPoll()
	if !strings.Contains(m.notice, "spec waits for you") || strings.Contains(m.notice, "solo waits") {
		t.Errorf("bottom line %q", m.notice)
	}
	r.list(map[string]string{"spec": "needs-you", "solo": "needs-you"})
	r.poll(t)
	r.afterPoll()
	if !strings.Contains(m.notice, "spec, solo wait for you") {
		t.Errorf("both: %q", m.notice)
	}
	r.list(map[string]string{"spec": "working", "solo": "working"})
	r.poll(t)
	r.afterPoll()
	if strings.Contains(m.notice, "for you") {
		t.Errorf("after the owner answered: %q", m.notice)
	}
	if typed := r.closeTyped(); len(typed) != 2 {
		t.Errorf("the lead started meanwhile: %v", typed)
	}
}

// Every check of a single :close runs again right before an agent's turn:
// a lead that an autopilot run took, or that lost its /close skill since the
// pane is skipped, with the reason in the summary, and nothing is typed into
// it. A lead that started working is waited for and closed once it is at rest.
func TestAProjectCloseChecksEachAgentAgainAtItsTurn(t *testing.T) {
	for _, c := range []struct{ name, state, want string }{
		{"working", "working", "waits for boss (working)"},
		{"autopilot", "idle", "boss (an autopilot run owns it (:autopilot off first))"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newCloseEnv(t)
			r.startProjectClose(t)
			bossPane := r.paneOf("boss")
			switch c.name {
			case "autopilot":
				r.startAutopilotOn(t, "boss", "boss", bossPane)
			}
			r.finishTeam(t, c.state)
			if inList(r.closeTyped(), bossPane) {
				t.Fatalf("typed /close into the lead: %v", r.closeTyped())
			}
			if c.name == "working" {
				if r.m.closeAll == nil || !strings.Contains(r.m.notice, c.want) {
					t.Fatalf("not waited for: %q", r.m.notice)
				}
				r.set(t, "boss", "idle")
				if typed := r.closeTyped(); len(typed) != 3 || typed[2] != bossPane {
					t.Fatalf("at rest: typed %v, notice %q", typed, r.m.notice)
				}
				r.set(t, "boss", "working")
				r.finish(t, "boss")
				r.list(nil, "boss")
				r.poll(t)
				r.afterPoll()
				if r.m.closeAll != nil || !strings.HasPrefix(r.m.notice, "Closed 3 of 3 agents of") {
					t.Errorf("summary %q", r.m.notice)
				}
			} else if r.m.closeAll != nil || !strings.HasPrefix(r.m.notice, "Closed 2 of 3 agents of") || !strings.Contains(closeLogText(r.m), "not closed: "+c.want) {
				t.Errorf("summary %q, log %s", r.m.notice, closeLogText(r.m))
			}
			if claims, _ := r.m.ws.CloseClaims(time.Now()); len(claims) != 0 {
				t.Errorf("claims left behind: %+v", claims)
			}
		})
	}
}

// The readers, with agents waiting their turn: :autopilot refuses an agent
// being closed and one waiting its turn; a row action refuses one waiting
// its turn; the store is kept while the run has only agents waiting.
func TestAProjectCloseReadersSeeAgentsWaitingTheirTurn(t *testing.T) {
	r := newCloseEnv(t)
	r.startProjectClose(t)
	m := r.m
	for _, name := range []string{"spec", "boss"} {
		selectAgent(t, m, name)
		colon(m, "autopilot 8am")
		if m.autopilot.pending != nil || !strings.Contains(m.notice, name+" is being closed") {
			t.Errorf(":autopilot on %s: pending %v notice %q", name, m.autopilot.pending, m.notice)
		}
	}
	selectAgent(t, m, "boss")
	row, _ := m.agents.CursorRow()
	m.oneOnAgent(row, "w", func() { t.Error("w acted on an agent waiting its turn") })
	if !strings.Contains(m.notice, "boss waits for its turn in the close of") {
		t.Errorf("row action: %q", m.notice)
	}

	m2 := newCloseEnv(t).m
	m2.closeAll = &closeBatch{projectID: "px", project: "proj", items: []*closeItem{{key: "q1", name: "q1"}, {key: "q2", name: "q2", lead: true}}}
	if !m2.storeBusy("px") {
		t.Error("the store is not kept while the run has only agents waiting their turn")
	}
	if m2.storeBusy("py") {
		t.Error("another project's store is kept")
	}
	// :autopilot's check holds an agent waiting its turn by itself, not
	// only through the claim file (whose claim may not be written yet).
	m2.closeAll.items[0].target.Session, m2.closeAll.items[0].target.Pane = "q1", "%999"
	if !m2.closeHolds("q1", "") || !m2.closeHolds("", "%999") || m2.closeHolds("q3", "%998") {
		t.Error("closeHolds does not see the agent waiting its turn")
	}
}

// Two closes never share a token, even started in the same instant.
func TestCloseTokensAreNeverShared(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 2000; i++ {
		tok := newCloseToken()
		if seen[tok] {
			t.Fatalf("token %s came twice", tok)
		}
		seen[tok] = true
	}
}

// Closes that find the typing lock taken (another close types, or another
// window) wait and try again, rather than failing; one that waited too long
// gives up with nothing typed.
func TestAProjectCloseWaitsForTheTypingLock(t *testing.T) {
	r := newCloseEnv(t)
	r.closeStartsApart()
	m := r.m
	was := typingLockWait
	typingLockWait = 20 * time.Millisecond
	t.Cleanup(func() { typingLockWait = was })
	lock, err := m.ws.TypingLock(time.Second) // another window types
	if err != nil {
		t.Fatal(err)
	}
	m.agents.PointAgentsAt("head:" + r.a.ID)
	colon(m, "close")
	closeStep(m, pressCmd(m, "y"))
	if typed := r.closeTyped(); len(typed) != 0 {
		t.Fatalf("typed under another's lock: %v", typed)
	}
	for _, name := range []string{"spec", "solo"} {
		if it := itemOf(t, m, name); it.run == nil || it.run.phase != closeTyping || it.done {
			t.Fatalf("%s gave up: %+v; notice %q", name, it, m.notice)
		}
	}
	if strings.Contains(m.notice, "Not closed") || len(r.timers) != 2 {
		t.Fatalf("notice %q timers %d", m.notice, len(r.timers))
	}
	lock.Release()
	timers := r.timers
	r.timers = nil
	for _, tm := range timers {
		_, cmd := m.Update(tm)
		closeStep(m, cmd)
	}
	if typed := r.closeTyped(); len(typed) != 2 || !inList(typed, r.paneOf("spec")) || !inList(typed, r.paneOf("solo")) {
		t.Fatalf("after the lock: typed %v; notice %q", typed, m.notice)
	}

	// A single :close that waits past closeTypeWait gives up.
	r2 := newCloseEnv(t)
	lock2, err := r2.m.ws.TypingLock(time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer lock2.Release()
	selectAgent(t, r2.m, "solo")
	colon(r2.m, "close")
	closeStep(r2.m, pressCmd(r2.m, "y"))
	if r2.m.closing.phase != closeTyping {
		t.Fatalf("phase %v notice %q", r2.m.closing.phase, r2.m.notice)
	}
	r2.clock.jump(closeTypeWait + time.Second)
	for _, tm := range r2.timers {
		_, cmd := r2.m.Update(tm)
		closeStep(r2.m, cmd)
	}
	if r2.m.closing.phase != closeNone || !strings.Contains(r2.m.notice, "Not closed: Arbor typed nothing into solo") {
		t.Errorf("after the wait: phase %v notice %q", r2.m.closing.phase, r2.m.notice)
	}
}

// :restart (by name, on the heading, everywhere) leaves alone an agent a
// close holds and one waiting its turn, with the reason; and one another
// window's close claimed.
func TestRestartLeavesAgentsACloseHoldsAlone(t *testing.T) {
	r := newCloseEnv(t)
	r.startProjectClose(t)
	m := r.m
	m.agents.PointAgentsAt("") // off the heading
	colon(m, "restart boss")
	if !strings.Contains(m.notice, "Not restarted: boss: it waits for its turn in the close of") || m.tv.AgentFoldOpen() {
		t.Errorf("restart boss: %q", m.notice)
	}
	colon(m, "restart spec")
	if !strings.Contains(m.notice, "Not restarted: spec: a :close is under way on it") || m.tv.AgentFoldOpen() {
		t.Errorf("restart spec: %q", m.notice)
	}
	selectAgent(t, m, "solo")
	colon(m, "restart")
	if !strings.Contains(m.notice, "No agent can be restarted right now") || m.tv.AgentFoldOpen() {
		t.Errorf("restart: %q", m.notice)
	}
	m.agents.PointAgentsAt("head:" + r.a.ID)
	colon(m, "restart")
	if !strings.Contains(m.notice, "can be restarted right now") || m.tv.AgentFoldOpen() {
		t.Errorf("restart on the heading: %q", m.notice)
	}

	// Another window's claim.
	r2 := newCloseEnv(t)
	key := workspace.CloseKey(r2.a.ID, "solo")
	if err := r2.m.ws.ClaimClose(key, workspace.CloseClaim{Token: "other-window", Session: "solo", Pane: r2.paneOf("solo"), Until: time.Now().Add(time.Hour)}, time.Now()); err != nil {
		t.Fatal(err)
	}
	colon(r2.m, "restart solo")
	if !strings.Contains(r2.m.notice, "Not restarted: solo: it is being closed in another window") {
		t.Errorf("restart solo: %q", r2.m.notice)
	}
	colon(r2.m, "restart spec")
	if !r2.m.tv.AgentFoldOpen() {
		t.Errorf("an agent no close holds is not offered: %q", r2.m.notice)
	}

	// Agents the run closed already are held until it ends: the plan says
	// the close, not "no saved transcript yet".
	r3 := newCloseEnv(t)
	r3.startProjectClose(t)
	r3.list(map[string]string{"spec": "working", "solo": "working"})
	r3.poll(t)
	r3.afterPoll()
	r3.says(t, "spec", closeSummaryText)
	r3.list(map[string]string{"solo": "working"})
	r3.poll(t)
	r3.afterPoll()
	if it := itemOf(t, r3.m, "spec"); !it.closed || r3.m.closeAll == nil {
		t.Fatalf("spec was not closed with the run going on: %+v %q", it, r3.m.notice)
	}
	colon(r3.m, "restart spec")
	if !strings.Contains(r3.m.notice, "Not restarted: spec: being closed: the close of") || r3.m.tv.AgentFoldOpen() {
		t.Errorf("restart of an agent the run closed already: %q", r3.m.notice)
	}
}

// runQuit runs the command of a quit: each command of its sequence, in
// order, and says whether it ends in tea.Quit.
func runQuit(t *testing.T, cmd tea.Cmd) bool {
	t.Helper()
	if cmd == nil {
		return false
	}
	msg := cmd()
	if _, ok := msg.(tea.QuitMsg); ok {
		return true
	}
	if msg == nil {
		return false // a release
	}
	v := reflect.ValueOf(msg)
	if v.Kind() != reflect.Slice { // tea.BatchMsg, or the sequence's own
		return false
	}
	quit := false
	for i := 0; i < v.Len(); i++ {
		c, _ := v.Index(i).Interface().(tea.Cmd)
		quit = runQuit(t, c) || quit
	}
	return quit
}

// q asks once while closes are under way; n keeps Arbor running. y quits:
// the agents waiting their turn are let go and every claim of this window
// is given back on the way out, so :close works again at once.
func TestQuitDuringAProjectClose(t *testing.T) {
	r := newCloseEnv(t)
	r.startProjectClose(t)
	m := r.m
	if claims, _ := m.ws.CloseClaims(time.Now()); len(claims) != 3 {
		t.Fatalf("claims %+v", claims)
	}
	if cmd := pressCmd(m, "q"); cmd != nil || !m.quitAsk {
		t.Fatalf("q quit at once")
	}
	if b := bottomLine(m); !strings.Contains(b, "3 closes are under way; they will not be restarted if you quit. Quit anyway? y/n") {
		t.Errorf("bottom line %q", b)
	}
	if cmd := pressCmd(m, "n"); cmd != nil || m.quitAsk || m.closeAll == nil || !strings.Contains(m.notice, "Not quit") {
		t.Fatalf("n: ask %v notice %q", m.quitAsk, m.notice)
	}
	bossKey := itemOf(t, m, "boss").key
	pressCmd(m, "q")
	if !runQuit(t, pressCmd(m, "y")) {
		t.Fatal("y did not quit")
	}
	if claims, _ := m.ws.CloseClaims(time.Now()); len(claims) != 0 {
		t.Errorf("claims left behind: %+v", claims)
	}
	if why := m.closeBusyOn(bossKey); why != "" || len(m.closeRuns()) != 0 || m.closeAll != nil {
		t.Errorf("closes left after the quit: %q runs %d", why, len(m.closeRuns()))
	}
	if m.closeQuit() != nil {
		t.Error("a second quit gives back again")
	}
	data, _ := os.ReadFile(m.ws.Home() + "/log/" + time.Now().Format("2006-01-02") + ".md")
	if !strings.Contains(string(data), "not started: boss") || !strings.Contains(string(data), "Arbor quit while closing") {
		t.Errorf("log:\n%s", data)
	}

	// Ctrl+C quits at once, and gives the claims back too.
	r2 := newCloseEnv(t)
	r2.ask(t, "solo")
	if !runQuit(t, pressCmd(r2.m, "ctrl+c")) {
		t.Fatal("ctrl+c did not quit")
	}
	if claims, _ := r2.m.ws.CloseClaims(time.Now()); len(claims) != 0 {
		t.Errorf("ctrl+c: claims left behind: %+v", claims)
	}
	if len(r2.m.closeRuns()) != 0 || r2.m.closeQuit() != nil {
		t.Error("ctrl+c: the close is still there, and a second Ctrl+C gives back again")
	}

	// A close waiting to retry the typing lock types nothing once the quit
	// began.
	r4 := newCloseEnv(t)
	was := typingLockWait
	typingLockWait = 20 * time.Millisecond
	t.Cleanup(func() { typingLockWait = was })
	lock, err := r4.m.ws.TypingLock(time.Second)
	if err != nil {
		t.Fatal(err)
	}
	selectAgent(t, r4.m, "solo")
	colon(r4.m, "close")
	closeStep(r4.m, pressCmd(r4.m, "y"))
	if r4.m.closing.phase != closeTyping || len(r4.timers) != 1 {
		t.Fatalf("no retry: phase %v timers %d notice %q", r4.m.closing.phase, len(r4.timers), r4.m.notice)
	}
	runQuit(t, r4.m.closeQuit())
	lock.Release()
	_, cmd := r4.m.Update(r4.timers[0])
	closeStep(r4.m, cmd)
	if sent := r4.send.all(); len(sent) != 0 {
		t.Errorf("typed after the quit: %v", sent)
	}

	// With no close under way q quits at once.
	r3 := newCloseEnv(t)
	if !runQuit(t, pressCmd(r3.m, "q")) || r3.m.quitAsk {
		t.Error("q did not quit with nothing under way")
	}
}

// Every agent of the run is claimed at y, the lead and the ones waiting
// their turn too: another window refuses them. The lead waits for another
// window's close of an agent of the project too. :close off gives back the
// claims of the agents never started.
func TestAProjectCloseClaimsItsAgentsForEveryWindow(t *testing.T) {
	r := newCloseEnv(t)
	r.startProjectClose(t)
	m := r.m
	claims, _ := m.ws.CloseClaims(time.Now())
	for _, name := range []string{"spec", "solo", "boss"} {
		if _, ok := claims[workspace.CloseKey(r.a.ID, name)]; !ok {
			t.Errorf("%s is not claimed: %+v", name, claims)
		}
	}
	// Another window's :close on the lead (no token of its own yet).
	boss := itemOf(t, m, "boss")
	if _, why := m.closeCheck(boss.key, r.a.ID, "boss", true, ""); !strings.HasPrefix(why, "Not closed: boss is being closed in another window (it clears by ") {
		t.Errorf("another window's check: %q", why)
	}
	// Another window closes an agent of the project: the lead waits for it.
	other := workspace.CloseKey(r.a.ID, "elsewhere")
	if err := m.ws.ClaimClose(other, workspace.CloseClaim{Token: "other-window", Session: "elsewhere", Until: time.Now().Add(time.Hour)}, time.Now()); err != nil {
		t.Fatal(err)
	}
	r.finishTeam(t, "idle")
	if inList(r.closeTyped(), r.paneOf("boss")) || !strings.Contains(m.notice, "the lead waits until another window's close") {
		t.Fatalf("the lead did not wait: typed %v notice %q", r.closeTyped(), m.notice)
	}
	_ = m.ws.ReleaseClose(other, "other-window", time.Now())
	r.poll(t)
	r.afterPoll()
	if typed := r.closeTyped(); len(typed) != 3 || typed[2] != r.paneOf("boss") {
		t.Fatalf("the lead did not start once the other close ended: %v; notice %q", typed, m.notice)
	}

	// :close off: the claims of the agents never started go back.
	r2 := newCloseEnv(t)
	r2.startProjectClose(t)
	closeStep(r2.m, command(r2.m, "close off"))
	claims, _ = r2.m.ws.CloseClaims(time.Now())
	if _, ok := claims[workspace.CloseKey(r2.a.ID, "boss")]; ok || len(claims) != 2 {
		t.Errorf("after :close off: %+v", claims)
	}
}

// An agent another window claimed first is skipped at y, its reason said
// once, without its name again.
func TestAProjectCloseSkipsAnAgentAnotherWindowClaimedFirst(t *testing.T) {
	r := newCloseEnv(t)
	r.closeStartsApart()
	m := r.m
	m.agents.PointAgentsAt("head:" + r.a.ID)
	colon(m, "close")
	key := workspace.CloseKey(r.a.ID, "solo")
	if err := m.ws.ClaimClose(key, workspace.CloseClaim{Token: "other-window", Session: "solo", Until: time.Now().Add(time.Hour)}, time.Now()); err != nil {
		t.Fatal(err)
	}
	closeStep(m, pressCmd(m, "y"))
	if inList(r.closeTyped(), r.paneOf("solo")) {
		t.Fatal("typed into an agent another window claimed")
	}
	if it := itemOf(t, m, "solo"); !it.done || !strings.HasPrefix(closeSkipWhy(it.result, "solo"), "being closed in another window (it clears by ") {
		t.Errorf("solo: %+v", it)
	}
	if c, _ := m.ws.CloseClaims(time.Now()); c[key].Token != "other-window" {
		t.Errorf("the other window's claim was touched: %+v", c)
	}

	// In the pane, a skipped agent's reason does not say its name again.
	r2 := newCloseEnv(t)
	if err := r2.m.ws.ClaimClose(workspace.CloseKey(r2.a.ID, "spec"), workspace.CloseClaim{Token: "other-window", Session: "spec", Until: time.Now().Add(time.Hour)}, time.Now()); err != nil {
		t.Fatal(err)
	}
	r2.m.agents.PointAgentsAt("head:" + r2.a.ID)
	colon(r2.m, "close")
	if text := r2.m.closeAllText(100, 40); !strings.Contains(text, "spec: being closed in another window") || strings.Contains(text, "spec: spec") {
		t.Errorf("pane:\n%s", text)
	}
}

func TestCloseSkipReasonsSayTheNameOnce(t *testing.T) {
	for _, c := range []struct{ why, name, want string }{
		{"Not closed: bright-moss is being closed in another window", "bright-moss", "being closed in another window"},
		{"Not closed: spec: working right now", "spec", "working right now"},
		{"Not closed: Arbor did not start a, so it can't start it again under the same name and identity", "a", "Arbor did not start it, so it can't"},
		{"Not closed: an autopilot run owns a (:autopilot off first)", "a", "an autopilot run owns it (:autopilot off first)"},
		{"Not closed: Arbor has no record of spec in spec-site", "spec", "Arbor has no record of it in spec-site"},
	} {
		if got := closeSkipWhy(c.why, c.name); !strings.HasPrefix(got, c.want) {
			t.Errorf("%q: got %q, want %q", c.why, got, c.want)
		}
	}
}

// Other's heading: :close and :restart both refuse, each in one line that
// fits 80 columns; a machine's heading and Recent refuse both too.
func TestOtherHeadingRefusesCloseAndRestart(t *testing.T) {
	e := newDeskEnv(t)
	otherAgent(t, e, realDir(t))
	for _, r := range e.m.agents.AgentRows() {
		if r.Head && r.ProjectID == "" {
			e.m.agents.PointAgentsAt(r.Key)
		}
	}
	if row, ok := e.m.agents.CursorRow(); !ok || !row.Head || row.ProjectID != "" {
		t.Fatalf("the cursor is not on Other's heading")
	}
	for _, word := range []string{"close", "restart"} {
		command(e.m, word)
		if !strings.Contains(e.m.notice, "in no project") || len(e.m.notice) > 80 || e.m.closeAll != nil || e.m.tv.AgentFoldOpen() {
			t.Errorf(":%s on Other: %q (%d)", word, e.m.notice, len(e.m.notice))
		}
	}
	for _, row := range []agentsview.Row{
		{Head: true, Remote: &agentsview.RemoteRef{Machine: "framework"}},
		{Head: true, ProjectID: agentsview.RecentKey},
	} {
		for _, word := range []string{"close", "restart"} {
			if why := headingRefusal(word, row); why == "" {
				t.Errorf(":%s on %+v is not refused", word, row.AgentRow)
			}
		}
	}
}

// Whatever way Arbor ends (Shutdown runs on SIGTERM, SIGHUP, an error, as
// on a quit), this window's claims go back, and no close is left to act on
// a late timer or message.
func TestShutdownGivesTheClaimsBack(t *testing.T) {
	r := newCloseEnv(t)
	r.startProjectClose(t)
	m := r.m
	if claims, _ := m.ws.CloseClaims(time.Now()); len(claims) != 3 {
		t.Fatalf("claims %+v", claims)
	}
	timers := r.timers
	m.Shutdown() // no quit(): the program ended under it
	if claims, _ := m.ws.CloseClaims(time.Now()); len(claims) != 0 {
		t.Errorf("claims left behind: %+v", claims)
	}
	if len(m.closeRuns()) != 0 || m.closeAll != nil {
		t.Errorf("closes left: %d", len(m.closeRuns()))
	}
	sent := len(r.send.all())
	for _, tm := range timers {
		_, cmd := m.Update(tm)
		closeStep(m, cmd)
	}
	if len(r.send.all()) != sent {
		t.Errorf("typed after the shutdown: %v", r.send.all())
	}
	m.Shutdown() // twice is harmless
}

// A quit while the claims of y are still being written leaves none behind.
func TestQuitWhileTheClaimsAreWrittenLeavesNone(t *testing.T) {
	r := newCloseEnv(t)
	r.closeStartsApart()
	m := r.m
	m.agents.PointAgentsAt("head:" + r.a.ID)
	colon(m, "close")
	claim := pressCmd(m, "y") // the claims' command, not run yet
	if m.closeAll == nil || !m.closeAll.claiming || claim == nil {
		t.Fatalf("not claiming: %q", m.notice)
	}
	runQuit(t, m.closeQuit()) // the give-back runs first
	for _, msg := range messages(claim) {
		m.Update(msg)
	}
	if claims, _ := m.ws.CloseClaims(time.Now()); len(claims) != 0 {
		t.Errorf("claims left behind: %+v", claims)
	}
	if typed := r.closeTyped(); len(typed) != 0 {
		t.Errorf("typed after the quit: %v", typed)
	}
}

// Claims are short-lived and renewed while the window lives, for the
// closes under way and the agents waiting their turn; a window that died
// without a word frees them within the lease, and the refusal says when.
func TestCloseClaimsAreShortLivedAndRenewed(t *testing.T) {
	r := newCloseEnv(t)
	r.startProjectClose(t)
	m := r.m
	claims, _ := m.ws.CloseClaims(time.Now())
	for k, c := range claims {
		if time.Until(c.Until) > closeClaimLease+5*time.Second {
			t.Errorf("%s held until %v: longer than the lease", k, c.Until)
		}
	}
	boss := itemOf(t, m, "boss")
	spec := itemOf(t, m, "spec")
	boss.claimUntil = time.Now().Add(10 * time.Second)
	spec.run.claimUntil = time.Now().Add(10 * time.Second)
	r.list(map[string]string{"spec": "working", "solo": "working"})
	r.poll(t)
	r.afterPoll()
	claims, _ = m.ws.CloseClaims(time.Now())
	for _, name := range []string{"boss", "spec"} {
		if c := claims[workspace.CloseKey(r.a.ID, name)]; time.Until(c.Until) < closeClaimLease/2 {
			t.Errorf("%s's claim was not renewed: %+v", name, c)
		}
	}
	// A dead window's claim runs out within the lease.
	if got, _ := m.ws.CloseClaims(time.Now().Add(closeClaimLease + time.Second)); len(got) != 0 {
		t.Errorf("claims outlive the lease: %+v", got)
	}
}

// q's question counts no agent that was started again already, and never
// says "0 closes".
func TestQuitQuestionCountsOnlyAgentsNotStartedAgain(t *testing.T) {
	m := newCloseEnv(t).m
	p := m.project.ID
	m.closeAll = &closeBatch{projectID: p, project: "proj", items: []*closeItem{fakeItem(p, "a", false, closeGreeting), fakeItem(p, "b", false, closeWaiting)}}
	if n := m.closesUnderWay(); n != 1 {
		t.Errorf("under way %d, want 1 (a was started again)", n)
	}
	m.quitAsk = true
	if q := m.quitQuestion(); !strings.HasPrefix(q, "1 close is under way") {
		t.Errorf("question %q", q)
	}
	m.closeAll.items[1].run.phase = closeGreeting
	if q := m.quitQuestion(); strings.Contains(q, "0 close") || !strings.Contains(q, "Quit? y/n") {
		t.Errorf("question %q", q)
	}
}

// Only a typing lock that stayed taken is waited for again.
func TestOnlyABusyTypingLockIsTriedAgain(t *testing.T) {
	m := newCloseEnv(t).m
	lock, err := m.ws.TypingLock(time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Release()
	_, err = m.ws.TypingLock(10 * time.Millisecond)
	if err == nil || !workspace.IsTypingBusy(err) {
		t.Fatalf("busy: %v", err)
	}
	if workspace.IsTypingBusy(os.ErrPermission) {
		t.Error("another error counts as busy")
	}
}

// closeLogText is the day's log of Arbor's home (a project's close's whole
// summary is there).
func closeLogText(m *Model) string {
	data, _ := os.ReadFile(m.ws.Home() + "/log/" + time.Now().Format("2006-01-02") + ".md")
	return string(data)
}

// The last notice of a project's close fits one line of 80 columns: the
// count and the first names, "and N more"; the log keeps every reason.
func TestAProjectClosesSummaryFitsOneLine(t *testing.T) {
	m := newCloseEnv(t).m
	p := m.project.ID
	var items []*closeItem
	for _, n := range []string{"bright-moss", "cosy-pine", "cosy-reed", "swift-moss", "witty-maple", "bright-clover"} {
		it := fakeItem(p, n, false, closeNone)
		it.run, it.done, it.result = &closeState{}, true, "Not closed: "+n+" is being closed in another window (it clears by 14:05 if that window is gone)"
		items = append(items, it)
	}
	items[5].run, items[5].done = nil, false // never started: the run was stopped
	m.closeAll = &closeBatch{projectID: p, project: "pa", items: items, stopped: true}
	m.closeAllStep()
	if w := ansi.StringWidth(m.notice); w > 80 || !strings.HasPrefix(m.notice, "Closed 0 of 6 agents of pa; not closed: bright-moss") ||
		!strings.Contains(m.notice, " more") || !strings.Contains(m.notice, "not started") {
		t.Errorf("notice (%d columns) %q", w, m.notice)
	}
	if log := closeLogText(m); !strings.Contains(log, "witty-maple (being closed in another window") {
		t.Errorf("log:\n%s", log)
	}
	// A short one is said whole, reasons included.
	if s := closeAllShort("Closed 1 of 2 agents of pa", []string{"a"}, nil, nil); s != "Closed 1 of 2 agents of pa; not closed: a (why: the log)" {
		t.Errorf("short %q", s)
	}
}
