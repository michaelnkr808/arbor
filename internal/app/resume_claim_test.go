package app

import (
	"bufio"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/agentops"
	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// The bring-back run and the start claim (agentops startclaim.go): what the
// run makes of another window's claim and of a conversation that already
// runs, a record it can't read for a moment, and the claim on the way out
// and after a window that held it died.

// Another window brings spec back, and solo's conversation already runs:
// both are skipped with their reason, never "not back", never counted.
func TestResumeRunSkipsWhatAnotherWindowOrAProcessHas(t *testing.T) {
	was := resumeRetryFor
	resumeRetryFor = 0 // no second look here: what a skip says (TestResumeRunLooksAgainAtWhatItSkipped has the second look)
	t.Cleanup(func() { resumeRetryFor = was })
	r := newResumeEnv(t)
	r.fail["spec"] = "spec " + agentops.BeingBroughtBackElsewhere
	r.late["solo"] = agentops.ConversationAlreadyRuns + " or can't be ruled out (Claude process 4242 is running that conversation now); nothing was started"
	r.pauseOf(t, "boss", "spec", "solo")
	r.onHeading()
	r.runAll(t)
	n := r.m.notice + "\n" + closeLogText(r.m)
	for _, want := range []string{"Brought back 1 of 3 agents of", "skipped: ", "spec: it " + agentops.BeingBroughtBackElsewhere, "solo: " + agentops.ConversationAlreadyRuns} {
		if !strings.Contains(n, want) {
			t.Errorf("notice and log lack %q:\n%s", want, n)
		}
	}
	if strings.Contains(r.m.notice, "not back") {
		t.Errorf("a skip is named as not back: %q", r.m.notice)
	}
}

// A resume that started fresh (its saved conversation is gone) counts as
// back, as a single w does, and the last notice names it.
func TestResumeRunNamesAFreshStart(t *testing.T) {
	r := newResumeEnv(t)
	r.fresh["solo"] = true
	r.pauseOf(t, "boss", "spec", "solo")
	r.onHeading()
	r.runAll(t)
	if !strings.HasPrefix(r.m.notice, "Brought back 3 of 3") || !strings.Contains(r.m.notice+closeLogText(r.m), "solo started fresh: its saved conversation is gone") {
		t.Errorf("notice %q", r.m.notice)
	}
}

// holdOpenLock holds the open project's lock as another window would, until
// the test lets it go.
func holdOpenLock(t *testing.T, m *Model, id string) func() {
	t.Helper()
	lock, err := workspace.Open(m.ws.Home()).LockProject(id, 0)
	if err != nil {
		t.Fatal(err)
	}
	return lock.Release
}

// Another window holds the project's lock when the run looks: the run
// decides nothing on that (it never names a running agent as not back, nor
// a paused one as not paused), and decides on a later look.
func TestRunsDecideNothingOnALockMiss(t *testing.T) {
	r := newResumeEnv(t)
	r.pauseOf(t, "boss", "spec", "solo")
	r.onHeading()
	pressCmd(r.m, "y")
	b := r.m.pauseAll
	if b == nil || b.cur == nil || b.cur.name != "boss" {
		t.Fatalf("boss is not under way: %q", r.m.notice)
	}
	release := holdOpenLock(t, r.m, r.a.ID)
	if r.m.resumeAllSettled(b.cur) { // an adopted agent's resume opens no pane: its record says when it ended
		t.Error("settled on a record it could not read")
	}
	r.m.pauseAllNext()
	if b.cur == nil || b.cur.name != "boss" || b.cur.done {
		t.Fatalf("decided on a lock miss: cur %+v", b.cur)
	}
	// One whose pane closed (its answer came back) is not called "not back"
	// either while its record can't be read.
	b.cur.folded = true
	r.m.pauseAllNext()
	if b.cur == nil || b.cur.done {
		t.Fatalf("decided after the pane closed, on a lock miss: cur %+v", b.cur)
	}
	release()
	for i := 0; i < 10 && r.m.pauseAll != nil; i++ {
		r.tick()
	}
	if !strings.HasPrefix(r.m.notice, "Brought back 3 of 3") {
		t.Errorf("notice %q", r.m.notice)
	}

	p := newPauseEnv(t)
	p.onHeading()
	pressCmd(p.m, "y")
	pb := p.m.pauseAll
	if pb == nil || pb.cur == nil {
		t.Fatalf("no pause under way: %q", p.m.notice)
	}
	release = holdOpenLock(t, p.m, p.a.ID)
	p.m.pauseAllNext()
	if pb.cur == nil || pb.cur.done {
		t.Fatalf("the pause decided on a lock miss: cur %+v", pb.cur)
	}
	release()
	for i := 0; i < 10 && p.m.pauseAll != nil; i++ {
		p.m.Update(pauseTick{})
	}
	if !strings.HasPrefix(p.m.notice, "Paused 3 of 3") {
		t.Errorf("notice %q", p.m.notice)
	}
}

// A resume that opened w's pane has ended when the pane closed, not when its
// record first looks running.
func TestResumeWithAPaneEndsWhenThePaneCloses(t *testing.T) {
	r := newResumeEnv(t)
	r.pauseOf(t, "boss", "spec", "solo")
	it := &pauseItem{name: "solo", node: r.nodes["solo"], project: r.a.ID, folded: true}
	r.node("solo").Paused = false // the record already says running
	open := true
	was := pauseAllSettled
	pauseAllSettled = func(*Model) bool { return !open }
	t.Cleanup(func() { pauseAllSettled = was })
	if r.m.resumeAllSettled(it) {
		t.Error("settled while w's pane is still open")
	}
	open = false
	if !r.m.resumeAllSettled(it) {
		t.Error("not settled once the pane closed")
	}
}

// q while bringing back asks with its own words, and names the agent
// starting now; once the run ended, the question and n's answer say so.
func TestQDuringABringBackSaysBringingBack(t *testing.T) {
	r := newResumeEnv(t)
	r.pauseOf(t, "boss", "spec", "solo")
	r.onHeading()
	pressCmd(r.m, "y")
	pressCmd(r.m, "q")
	if q := r.m.quitQuestion(); !strings.Contains(q, "Bringing back") || !strings.Contains(q, "boss, starting now, may still come up") {
		t.Errorf("question %q", q)
	}
	for i := 0; i < 10 && r.m.pauseAll != nil; i++ {
		r.tick()
	}
	if q := r.m.quitQuestion(); !strings.Contains(q, "Bringing back") || !strings.Contains(q, "no longer under way") {
		t.Errorf("question once over %q", q)
	}
	pressCmd(r.m, "n")
	if r.m.notice != "Not quit" {
		t.Errorf("n once over: %q", r.m.notice)
	}
}

// The bottom line under the bring-back pane says what y does there.
func TestTheBringBackPaneBarSaysBringBack(t *testing.T) {
	r := newResumeEnv(t)
	r.pauseOf(t, "boss", "spec", "solo")
	r.onHeading()
	r.m.pauseAllText(120, 40) // drawn: every name seen
	var texts []string
	for _, h := range r.m.oneOverlayParts() {
		texts = append(texts, h.Text())
	}
	got := strings.Join(texts, " | ")
	if !strings.Contains(got, "y brings all back") || strings.Contains(got, "pauses") {
		t.Errorf("bar %q", got)
	}
}

// The look itself (resumeLook) on a paused row whose record was brought back
// since (the row not listed again yet) says it runs again.
func TestResumeLookOnARowBroughtBackMeanwhile(t *testing.T) {
	r := newResumeEnv(t)
	r.pauseOf(t, "boss", "spec", "solo")
	var row agentsview.RestartRow
	for _, rr := range r.m.agents.RestartRows() {
		if rr.Name == "spec" {
			row = rr
		}
	}
	if row.Key == "" {
		t.Fatal("no row of spec")
	}
	r.node("spec").Paused = false
	if why, _, _ := r.m.resumeLook(r.m.pauseRowOf(row)); !strings.Contains(why, "it runs again already") {
		t.Errorf("why %q", why)
	}
}

// Shutdown gives back the claim of a resume still under way: another window
// can take it at once.
func TestShutdownGivesBackAStartClaim(t *testing.T) {
	p := newPauseEnv(t)
	p.pauseOf(t, "boss", "spec", "solo")
	selectAgent(t, p.m, "solo")
	if cmd := pressCmd(p.m, "w"); cmd == nil {
		t.Fatalf("w started no resume: %q", p.m.notice)
	} // its command never runs: Arbor quits first
	other := workspace.Open(p.m.ws.Home())
	if l, err := other.LockRestore("sess-solo"); err == nil {
		l.Release()
		t.Fatal("the resume holds no claim")
	}
	p.m.Shutdown()
	l, err := other.LockRestore("sess-solo")
	if err != nil {
		t.Fatalf("the claim is still held after Shutdown: %v", err)
	}
	l.Release()
}

// TestHelperHoldsAStartClaim is not a test: TestAStaleClaimHeals runs the
// test binary with it to stand for another Arbor window that holds a claim
// and then dies.
func TestHelperHoldsAStartClaim(t *testing.T) {
	home, conv := os.Getenv("ARBOR_HOLD_CLAIM_HOME"), os.Getenv("ARBOR_HOLD_CLAIM_CONV")
	if home == "" {
		t.Skip("a helper, run by TestAStaleClaimHeals")
	}
	if _, err := workspace.Open(home).LockRestore(conv); err != nil {
		t.Fatal(err)
	}
	os.Stdout.WriteString("held\n")
	time.Sleep(time.Minute)
}

// A window that holds an agent's claim keeps w in this window from starting
// it ("being brought back in another window"); once that window's process
// is gone (killed mid-start), its claim is gone with it and w starts the
// resume.
func TestAStaleClaimHeals(t *testing.T) {
	p := newPauseEnv(t)
	p.pauseOf(t, "boss", "spec", "solo")
	helper := exec.Command(os.Args[0], "-test.run=^TestHelperHoldsAStartClaim$")
	helper.Env = append(os.Environ(), "ARBOR_HOLD_CLAIM_HOME="+p.m.ws.Home(), "ARBOR_HOLD_CLAIM_CONV=sess-solo")
	out, err := helper.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := helper.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = helper.Process.Kill(); _ = helper.Wait() })
	if line, _ := bufio.NewReader(out).ReadString('\n'); strings.TrimSpace(line) != "held" {
		t.Fatalf("the helper did not take the claim: %q", line)
	}
	selectAgent(t, p.m, "solo")
	if cmd := pressCmd(p.m, "w"); cmd != nil || !strings.Contains(p.m.notice, agentops.BeingBroughtBackElsewhere) || !p.node("solo").Paused {
		t.Fatalf("w with the claim held elsewhere: %q", p.m.notice)
	}
	_ = helper.Process.Kill() // the other window dies mid-start
	_ = helper.Wait()
	selectAgent(t, p.m, "solo")
	cmd := pressCmd(p.m, "w")
	if cmd == nil || strings.Contains(p.m.notice, agentops.BeingBroughtBackElsewhere) {
		t.Fatalf("w after the other window died: %q", p.m.notice)
	}
	pauseFlow(p.m, cmd)
}

// q right after w on a paused row: Arbor quits before the resume's answer
// came back, and the way out records it (resume_quit.go), so the record
// does not say paused while the agent runs.
func TestQuitRightAfterWRecordsTheResume(t *testing.T) {
	p := newPauseEnv(t)
	p.pauseOf(t, "boss", "spec", "solo")
	selectAgent(t, p.m, "solo")
	cmd := pressCmd(p.m, "w")
	if cmd == nil {
		t.Fatalf("w started no resume: %q", p.m.notice)
	}
	_ = messages(cmd) // the start ran; its answer is never delivered
	if !p.node("solo").Paused {
		t.Fatal("the record changed before the answer was delivered")
	}
	p.m.Shutdown()
	if p.node("solo").Paused {
		t.Errorf("solo runs with a record that says paused; warning %q", p.m.startQuitWarn)
	}
}

// A second window's listing from before the first window's pause still
// lists each agent as running, bound to no record (the pause unbound it),
// while the paused records have their own rows. Such a row is a ghost: the
// heading's plans leave it out, so each agent is counted once. A listing of
// an agent whose record runs is no ghost.
func TestAStaleListingOfAPausedAgentIsAGhost(t *testing.T) {
	r := newResumeEnv(t)
	r.pauseOf(t, "boss", "spec", "solo")
	rows := r.m.agents.RestartRows()
	ghost := agentsview.RestartRow{Key: "claude:ag-stale", Name: "solo", ProjectID: r.a.ID, ListID: "ag-stale", SessionID: r.node("solo").ResumeID}
	if ghost.SessionID == "" {
		t.Fatal("solo's record has no conversation")
	}
	if !r.m.ghostRow(ghost, rows) {
		t.Error("the stale listing of paused solo is not a ghost")
	}
	r.node("solo").Paused = false // its record runs again: the listing is real
	if r.m.ghostRow(ghost, rows) {
		t.Error("the listing of a running agent is a ghost")
	}
}

// A long last notice is cut to one line; a fresh start is still named in it,
// not only in the log.
func TestAFreshStartIsNamedInAShortNotice(t *testing.T) {
	r := newResumeEnv(t)
	r.fresh["solo"] = true
	r.fail["spec"] = strings.Repeat("a long reason that fills the line ", 6)
	r.pauseOf(t, "boss", "spec", "solo")
	r.onHeading()
	r.runAll(t)
	if !strings.Contains(r.m.notice, "started fresh") || !strings.Contains(r.m.notice, "solo") {
		t.Errorf("notice %q", r.m.notice)
	}
}

// Skipped because another window was bringing it back, or because a Claude
// just starting could not be ruled out yet: the run looks at such an agent
// again once its queue is done, and brings it back if it is still paused and
// nothing holds it now. So two windows never both end with an agent neither
// brought back. One a process holds is not looked at again.
func TestResumeRunLooksAgainAtWhatItSkipped(t *testing.T) {
	r := newResumeEnv(t)
	clock := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	r.m.one.now = func() time.Time { return clock }
	r.fail["spec"] = "spec " + agentops.BeingBroughtBackElsewhere
	r.late["solo"] = agentops.ConversationAlreadyRuns + " or can't be ruled out (Claude process 4242 has no session file and Arbor can't read its folder); nothing was started. Press w again in a moment"
	r.late["boss"] = agentops.ConversationAlreadyRuns + " or can't be ruled out (Claude process 4343 is running that conversation now); nothing was started. If that process is this agent itself, it is already back"
	r.pauseOf(t, "boss", "spec", "solo")
	r.onHeading()
	pressCmd(r.m, "y")
	for i := 0; i < 10; i++ {
		r.tick()
	}
	if r.m.pauseAll == nil {
		t.Fatalf("the run ended without a second look: %q", r.m.notice)
	}
	// While it waits, the bottom line names each one with what it waits
	// for, and q counts them as not started.
	for _, want := range []string{"looking again in a moment at", "spec (another window is bringing it back)", "solo (a Claude process just starting could not be ruled out yet)"} {
		if !strings.Contains(r.m.notice, want) {
			t.Errorf("waiting line lacks %q: %q", want, r.m.notice)
		}
	}
	if q := r.m.pauseQuitQuestion(); !strings.Contains(q, "2 agents not started") {
		t.Errorf("q while waiting: %q", q)
	}
	// The other window let spec go without bringing it back; the process in
	// solo's way has its session file now.
	delete(r.fail, "spec")
	delete(r.late, "solo")
	for i := 0; i < 20 && r.m.pauseAll != nil; i++ {
		clock = clock.Add(3 * time.Second)
		r.tick()
	}
	if r.m.pauseAll != nil {
		t.Fatalf("the run did not end: %q", r.m.notice)
	}
	if !strings.HasPrefix(r.m.notice, "Brought back 2 of 3 agents") || !strings.Contains(r.m.notice+closeLogText(r.m), "boss") {
		t.Errorf("notice %q", r.m.notice)
	}
	if r.node("solo").Paused || r.node("spec").Paused || !r.node("boss").Paused {
		t.Errorf("paused: boss %v spec %v solo %v", r.node("boss").Paused, r.node("spec").Paused, r.node("solo").Paused)
	}
}

// A single w refused because a process could not be ruled out (one just
// starting, with no session file yet) says to press w again in a moment;
// one refused because a process has the conversation says it is back.
func TestASingleWRefusalSaysWhatToDo(t *testing.T) {
	for _, c := range []struct {
		held bool
		want string
	}{{false, "Press w again in a moment"}, {true, "it is already back: its other row is it"}} {
		was := conversationHolder
		conversationHolder = func(string, string, string, string) (string, bool) {
			return "Claude process 4242 is in the way", c.held
		}
		p := newPauseEnv(t)
		p.pauseOf(t, "boss", "spec", "solo")
		selectAgent(t, p.m, "solo")
		pauseFlow(p.m, pressCmd(p.m, "w"))
		conversationHolder = was
		if !strings.Contains(p.m.notice, c.want) || !p.node("solo").Paused {
			t.Errorf("held %v: notice %q", c.held, p.m.notice)
		}
	}
}

// One a process stood in the way of gets one second look, not more: still
// unclear then, it stays skipped and the run ends.
func TestResumeRunLooksAgainOnlyOnceAtAProcess(t *testing.T) {
	r := newResumeEnv(t)
	clock := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	r.m.one.now = func() time.Time { return clock }
	r.late["solo"] = agentops.ConversationAlreadyRuns + " or can't be ruled out (Claude process 4242 has no session file and Arbor can't read its folder); nothing was started. Press w again in a moment"
	r.pauseOf(t, "boss", "spec", "solo")
	r.onHeading()
	pressCmd(r.m, "y")
	for i := 0; i < 40 && r.m.pauseAll != nil; i++ {
		clock = clock.Add(3 * time.Second)
		r.tick()
	}
	if r.m.pauseAll != nil {
		t.Fatalf("the run did not end: %q", r.m.notice)
	}
	tries := 0
	for _, n := range r.resumed {
		if n == "solo" {
			tries++
		}
	}
	if tries != 2 || !r.node("solo").Paused {
		t.Errorf("solo tried %d times (want 2), paused %v", tries, r.node("solo").Paused)
	}
}

// An agent another window brought back before this run's turn came is
// back, whoever brought it: the end notice counts it and says so, never
// "not back" nor skipped.
func TestResumeRunCountsAnAgentBroughtBackElsewhereAsBack(t *testing.T) {
	r := newResumeEnv(t)
	r.pauseOf(t, "boss", "spec", "solo")
	r.onHeading()
	r.node("spec").Paused = false // the other window's resume, written before spec's turn
	r.runAll(t)
	if r.m.notice != "Brought back 3 of 3 agents of "+r.a.Name+" (1 of them by another window)" {
		t.Errorf("notice %q\n%s", r.m.notice, closeLogText(r.m))
	}
}

// q's question never says "0 agents not started".
func TestQDuringTheLastResumeSaysNoZero(t *testing.T) {
	r := newResumeEnv(t)
	r.pauseOf(t, "boss", "spec", "solo")
	r.onHeading()
	pressCmd(r.m, "y")
	for _, it := range r.m.pauseAll.items {
		if it != r.m.pauseAll.cur {
			it.done = true
		}
	}
	if q := r.m.pauseQuitQuestion(); strings.Contains(q, "0 agents") || !strings.Contains(q, "starting now") {
		t.Errorf("q: %q", q)
	}
	r.m.pauseAll.cur = nil
	if q := r.m.pauseQuitQuestion(); strings.Contains(q, "0 agents") || strings.Contains(q, "()") {
		t.Errorf("q with nothing left: %q", q)
	}
}

// A second Shutdown (the binary calls it after the program, which called it
// already) does not wait again for a start that did not answer: quitting
// waits once.
func TestTheWayOutWaitsOnceForAStart(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	was := conversationHolder
	conversationHolder = func(string, string, string, string) (string, bool) {
		close(started)
		<-release // the start hangs
		return "", false
	}
	wasWait := startQuitWait
	startQuitWait = 300 * time.Millisecond
	t.Cleanup(func() { conversationHolder, startQuitWait = was, wasWait })
	p := newPauseEnv(t)
	p.pauseOf(t, "boss", "spec", "solo")
	selectAgent(t, p.m, "solo")
	cmd := pressCmd(p.m, "w")
	if cmd == nil {
		t.Fatalf("w started no resume: %q", p.m.notice)
	}
	done := make(chan struct{})
	go func() { messages(cmd); close(done) }()
	<-started
	p.m.Shutdown()
	if !strings.Contains(p.m.startQuitWarn, "was still starting when Arbor quit") {
		t.Errorf("warning %q", p.m.startQuitWarn)
	}
	at := time.Now()
	p.m.Shutdown()
	if took := time.Since(at); took > 200*time.Millisecond {
		t.Errorf("the second Shutdown waited again (%v)", took)
	}
	close(release)
	<-done // the start ends before the test's folders go
}

// Back means its record runs. An agent closed or ended, folded, finished or
// forgotten in another window while the run went on is named with what
// happened to it, never counted as back.
func TestResumeRunNeverCountsAnEndedAgentAsBack(t *testing.T) {
	for _, c := range []struct {
		name   string
		change func(r *resumeEnv)
		want   string
	}{
		{"closed or ended", func(r *resumeEnv) { r.node("spec").Paused, r.node("spec").Status = false, tree.StatusKilled }, "ended or was closed"},
		{"folded", func(r *resumeEnv) { r.node("spec").Paused, r.node("spec").Status = false, tree.StatusFolded }, "folded"},
		{"finished", func(r *resumeEnv) { r.node("spec").Paused, r.node("spec").Status = false, tree.StatusCompleted }, "finished"},
		{"forgotten", func(r *resumeEnv) {
			if err := r.m.tree.RemoveNode(r.nodes["spec"]); err != nil {
				r.T.Fatal(err)
			}
		}, "spec"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newResumeEnv(t)
			r.pauseOf(t, "boss", "spec", "solo")
			r.onHeading()
			c.change(r) // in another window, before spec's turn
			r.runAll(t)
			all := r.m.notice + "\n" + closeLogText(r.m)
			if !strings.HasPrefix(r.m.notice, "Brought back 2 of 3") || strings.Contains(r.m.notice, "by another window") || !strings.Contains(all, c.want) {
				t.Errorf("notice and log:\n%s", all)
			}
		})
	}
}
