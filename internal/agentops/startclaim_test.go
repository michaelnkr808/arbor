package agentops

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// The start claim (startclaim.go): taken by every resume, refused when
// another window holds it, given back on every answer, and on the way out.

// Another window brings the agent back (it holds the conversation's claim):
// w here starts nothing and says so, and the record stays paused.
func TestResumeClaimedInAnotherWindowStartsNothing(t *testing.T) {
	r := newFoldRig(t, true)
	r.paused(t)
	r.h.claimedElsewhere = map[string]bool{"sess-C1": true}
	r.pause(t)
	if len(r.h.resumes) != 0 || !r.h.tree.Get(r.child.ID).Paused || !strings.Contains(r.h.notice, BeingBroughtBackElsewhere) {
		t.Errorf("resumes %v paused %v notice %q", r.h.resumes, r.h.tree.Get(r.child.ID).Paused, r.h.notice)
	}
}

// The claim is given back with the answer, whatever it is: a resume that
// worked, one whose start failed, and one that never answered before Arbor
// quit (Book.ReleaseStartClaims, Shutdown's).
func TestResumeGivesItsClaimBackOnEveryPath(t *testing.T) {
	r := newFoldRig(t, true)
	r.paused(t)
	r.pause(t)
	if r.h.tree.Get(r.child.ID).Paused || r.h.claimsOut != 0 || len(r.h.book.startClaims) != 0 {
		t.Errorf("after a resume: paused %v claims out %d", r.h.tree.Get(r.child.ID).Paused, r.h.claimsOut)
	}

	r = newFoldRig(t, true)
	r.paused(t)
	r.h.resumeErr = errors.New("tmux said no")
	r.pause(t)
	if r.h.claimsOut != 0 || len(r.h.book.startClaims) != 0 {
		t.Errorf("after a failed start: claims out %d", r.h.claimsOut)
	}

	r = newFoldRig(t, true)
	r.paused(t)
	r.h.cursor = r.child.ID
	if cmd := r.st.PauseOrResume(); cmd == nil || r.h.claimsOut != 1 {
		t.Fatalf("no resume under way: claims out %d notice %q", r.h.claimsOut, r.h.notice)
	} // its command never runs: Arbor quits first
	r.h.book.ReleaseStartClaims()
	if r.h.claimsOut != 0 {
		t.Errorf("after the way out: claims out %d", r.h.claimsOut)
	}
}

// A Claude process already has the conversation (one a window started
// before it quit mid-start, a hand claude --resume, a claude -p): nothing is
// started, the record stays paused, and the claim goes back.
func TestResumeStartsNothingWhenItsConversationRuns(t *testing.T) {
	r := newFoldRig(t, true)
	r.paused(t)
	r.h.conversationRuns = map[string]string{"sess-C1": ConversationAlreadyRuns + " (Claude process 4242)"}
	r.pause(t)
	if len(r.h.resumes) != 0 || !r.h.tree.Get(r.child.ID).Paused || !strings.Contains(r.h.notice, ConversationAlreadyRuns) || r.h.claimsOut != 0 {
		t.Errorf("resumes %v paused %v claims out %d notice %q", r.h.resumes, r.h.tree.Get(r.child.ID).Paused, r.h.claimsOut, r.h.notice)
	}
}

// A resume whose claude ends at once is not a resume: the record stays
// paused and the notice says why.
func TestResumeThatEndsAtOnceIsNotResumed(t *testing.T) {
	r := newFoldRig(t, true)
	r.paused(t)
	r.h.running = map[int]string{7777: "Sat Dec  5 10:00:00 2026"}
	r.h.endsAtOnce = true
	r.pause(t)
	if n := r.h.tree.Get(r.child.ID); !n.Paused || !strings.Contains(r.h.notice, "Not resumed") || !strings.Contains(r.h.notice, "ended right after it started") {
		t.Errorf("paused %v notice %q", n.Paused, r.h.notice)
	}
	// One that keeps running is resumed.
	r = newFoldRig(t, true)
	r.paused(t)
	r.h.running = map[int]string{7777: "Sat Dec  5 10:00:00 2026"}
	r.pause(t)
	if r.h.tree.Get(r.child.ID).Paused {
		t.Errorf("a resume that kept running is not back: %q", r.h.notice)
	}
}

// An adopted agent's resume opens no pane: a second w meanwhile in this
// window finds the claim and starts nothing more.
func TestASecondWOnAnAdoptedAgentStartingStartsNothing(t *testing.T) {
	st, h, _ := adopted(t)
	drain(t, st, st.PauseOrResume())
	drain(t, st, st.StopKey(keyOf("y")))
	first := st.PauseOrResume() // its answer has not come back yet
	if first == nil {
		t.Fatalf("no resume: %q", h.notice)
	}
	drain(t, st, st.PauseOrResume())
	if !strings.Contains(h.notice, "is being brought back") {
		t.Errorf("the second w: %q", h.notice)
	}
	drain(t, st, first)
	if len(h.resumes) != 1 || h.claimsOut != 0 {
		t.Errorf("resumes %v claims out %d", h.resumes, h.claimsOut)
	}
}

// :restart takes the same claim: an agent another window brings back now is
// left as it is (not stopped), and the rest go on; each claim goes back.
func TestRestartLeavesAnAgentClaimedElsewhere(t *testing.T) {
	r := newFoldRig(t, true)
	r.h.restartRows = []RestartRow{restartRow("lead", 101), restartRow("next", 102)}
	r.beginRestart(t)
	r.h.claimedElsewhere = map[string]bool{"sid-lead": true}
	r.press(t, "y")
	if r.h.notice != "Restarted 1 agent, continuing its own conversation; lead is being brought back in another window" {
		t.Errorf("notice = %q", r.h.notice)
	}
	if len(r.h.outsideStops) != 1 || r.h.outsideStops[0].PID != 102 || r.h.claimsOut != 0 {
		t.Errorf("stops = %+v, claims out %d", r.h.outsideStops, r.h.claimsOut)
	}
}

// A q right after w: the way out finishes the resume under way and records
// it (SettleStarts, RecordStarts), so the record never says paused while the
// agent runs. A resume that had not begun is dropped: nothing starts, the
// record stays paused, and Bubbletea's late run of it does nothing.
func TestTheWayOutRecordsAResumeUnderWay(t *testing.T) {
	r := newFoldRig(t, true)
	r.paused(t)
	r.h.cursor = r.child.ID
	cmd := r.st.PauseOrResume()
	if cmd == nil || !r.st.StartsUnderWay() {
		t.Fatalf("no resume under way: %q", r.h.notice)
	}
	_ = cmd() // Bubbletea ran it; its answer is never delivered (Arbor quits first)
	answers, late := r.st.SettleStarts(time.Minute)
	if len(answers) != 1 || len(late) != 0 {
		t.Fatalf("answers %v late %v", answers, late)
	}
	r.st.RecordStarts(answers)
	if r.h.tree.Get(r.child.ID).Paused || r.st.StartsUnderWay() || r.h.claimsOut != 0 {
		t.Errorf("paused %v, still under way %v, claims out %d", r.h.tree.Get(r.child.ID).Paused, r.st.StartsUnderWay(), r.h.claimsOut)
	}

	r = newFoldRig(t, true)
	r.paused(t)
	r.h.cursor = r.child.ID
	cmd = r.st.PauseOrResume()
	answers, late = r.st.SettleStarts(time.Minute) // before Bubbletea ran it
	if len(answers) != 0 || len(late) != 0 {
		t.Fatalf("a start not begun: answers %v late %v", answers, late)
	}
	if msg := cmd(); msg != nil || len(r.h.resumes) != 0 || !r.h.tree.Get(r.child.ID).Paused {
		t.Errorf("a dropped start ran: msg %v resumes %v", msg, r.h.resumes)
	}
}

// A process list that does not answer is not an ended process: the pid is
// still there (ProcessGone false), so the resume is recorded as running
// and the notice says Arbor can't tell yet.
func TestAResumeWhoseProcessArborCantSeeIsNotCalledEnded(t *testing.T) {
	was := ProcessGone
	ProcessGone = func(int) bool { return false }
	t.Cleanup(func() { ProcessGone = was })
	r := newFoldRig(t, true)
	r.paused(t)
	r.h.running = map[int]string{7777: "Sat Dec  5 10:00:00 2026"}
	r.h.endsAtOnce = true // ps answers once, then nothing
	r.pause(t)
	if n := r.h.tree.Get(r.child.ID); n.Paused || !strings.Contains(r.h.notice, "can't tell yet whether it kept running") {
		t.Errorf("paused %v notice %q", n.Paused, r.h.notice)
	}
}

// :restart's step on an agent another window paused since the question
// says that, not that its background commands can't be checked.
func TestRestartSaysAnAgentWasPausedMeanwhile(t *testing.T) {
	r := newFoldRig(t, true)
	r.h.restartRows = []RestartRow{ownRestartRow(r)}
	r.beginRestart(t)
	r.h.tree.Get(r.child.ID).Paused = true // another window's pause, read in under the lock
	r.press(t, "y")
	if !strings.Contains(r.h.notice, "paused meanwhile") || strings.Contains(r.h.notice, "background") {
		t.Errorf("notice = %q", r.h.notice)
	}
}

// A project whose Book holds a start claim is busy: the shell keeps its
// store (and so the answer that gives the claim back) even when the project
// leaves the list mid-resume.
func TestAStartClaimKeepsTheProjectBusy(t *testing.T) {
	r := newFoldRig(t, true)
	r.paused(t)
	r.h.cursor = r.child.ID
	cmd := r.st.PauseOrResume()
	if !r.h.book.Busy() {
		t.Error("not busy with a resume under way")
	}
	drain(t, r.st, cmd)
	if r.h.book.Busy() {
		t.Error("still busy after the answer")
	}
}
