package agentops

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// The claim a start takes on the conversation it continues.
//
// The idea in plain words: bringing a stopped agent back takes a few
// seconds (tmux starts claude, claude loads its conversation), and its
// record only says "running" once that is done. Two Arbor windows that both
// press w in those seconds would each start the same conversation, the
// second under the name name-2. So every start that continues a conversation
// (w on a paused agent, w on a stopped adopted one, :restart, R) first takes
// the conversation's claim in Arbor's home (Host.ClaimRestore: an flock,
// shared by every window, that the operating system drops when the window's
// process ends, so a window that dies mid-start leaves no claim behind). It
// is taken under the project's lock, right after the record was read again,
// and given back only once the start's answer is written in the record,
// under that lock too: another window either sees the record written or
// finds the claim, never a paused record with no claim. A window that finds
// the claim starts nothing and says "NAME is being brought back in another
// window"; a second w in the same window finds its own claim here.
//
// A record with no conversation id (a Codex agent's thread is found from its
// folder) is claimed by its record instead, so no start goes unclaimed.

const (
	BeingBroughtBackElsewhere = "is being brought back in another window"
	ConversationAlreadyRuns   = "its conversation is already running"
)

// startClaimKey is the key of an agent's start claim: its conversation, or
// its record when it has none.
func startClaimKey(n *tree.Node, project string) string {
	return tracking.StartClaimKey(n, project)
}

const recordRemoved = "its record was removed or changed while it started"

const noRecordChanged = ". Its record was removed or changed while it started, so Arbor changed no record"

func (m *State) tellResumedUnrecorded(a *Answer, name string, pane tracking.Pane, rejoined bool, unsure string) {
	how := " in tmux session " + common.CleanLine(pane.Session, 40) + ", but " + recordRemoved + ", so Arbor changed no record; it gets a row of its own"
	switch {
	case rejoined:
		how = ": its conversation was already running in " + common.CleanLine(pane.Session, 40) + noRecordChanged + " and started nothing"
	case pane.Session == "":
		how = ", but " + recordRemoved + ", so Arbor changed no record"
	}
	kind := CameBack
	if unsure != "" {
		kind, how = CameBackUnsure, how+". "+unsure
	}
	m.host.LogEvent("Agent " + common.Quoted(name) + " resumed" + how)
	m.tell(a, cameBack(kind, name, how))
}

func (m *State) tellNotResumedUnrecorded(a *Answer, name string, err error, putBack string) {
	o := startOutcome(notResumedLead, name, err, 400, "", "")
	session, runs := tmuxdesk.RunsIn(err)
	switch {
	case tmuxdesk.StartUnsure(err):
		o.Reason = "Arbor can't tell whether it started"
		if runs {
			o.Reason = "it runs, in tmux session " + common.CleanLine(session, 40) + ", though tmux did not say so in time"
		}
		o.Tail = noRecordChanged + "; if it runs, it gets a row of its own"
	case runs:
		o.Tail = noRecordChanged
	case tmuxdesk.StartedNothing(err):
		o.Reason += putBack
		o.Tail = noRecordChanged
	default:
		o.Reason += putBack
		o.Tail = noRecordChanged + ". It may have started anyway; if it runs, it gets a row of its own"
	}
	m.host.LogEvent("Agent " + common.Quoted(name) + ": " + o.Sentence())
	o.Kind = NotBack
	m.tell(a, o)
}

// claimStart takes the start claim of key for the agent name; it says why
// not (NoOutcome when it is held now). The project's Book keeps what gives it back.
func (m *State) claimStart(key, name string) Outcome {
	b := m.book()
	if b.startClaims[key] != nil {
		return Outcome{Kind: NotBack, Refusal: ClaimedHere, Name: name, Reason: "is being brought back"}
	}
	release, err := m.host.ClaimRestore(key)
	switch {
	case errors.Is(err, ErrRestoringElsewhere):
		return Outcome{Kind: NotBack, Refusal: ClaimedElsewhere, Name: name, Reason: BeingBroughtBackElsewhere}
	case err != nil:
		return Outcome{Kind: NotBack, Name: name, Reason: err.Error()}
	}
	if b.startClaims == nil {
		b.startClaims = map[string]func(){}
	}
	b.startClaims[key] = release
	return Outcome{}
}

// startClaimed reports whether a start again of record n is under way in
// some Arbor window: this window's claims first (w, the bring-back and
// :restart keep theirs in startClaims, R in restoreClaims), which cost
// nothing, then the claim in Arbor's home that every window shares
// (Host.StartClaimed, a look that never takes the claim and never waits).
// It is a fact handed to the poll's sync (tracking.SyncRecord.Starting):
// tracking decides that a listing of an agent being started gets no record
// yet (tracking startingRecord).
func (m *State) startClaimed(n *tree.Node, project string) bool {
	key := startClaimKey(n, project)
	b := m.book()
	return b.startClaims[key] != nil || b.restoreClaims[key] != nil || m.host.StartClaimed(key)
}

// releaseStart gives back the start claim of key, if this window holds it.
func (m *State) releaseStart(key string) {
	b := m.book()
	delete(b.starts, key)
	if release := b.startClaims[key]; release != nil {
		delete(b.startClaims, key)
		release()
	}
}

// ReleaseStartClaims gives back every start claim the project's Book holds:
// the way out of Arbor (Shutdown), whatever start was still under way.
func (b *Book) ReleaseStartClaims() {
	held := b.startClaims
	b.startClaims = nil
	for _, release := range held {
		release()
	}
}

// ResumeSettle is how long a resume watches the process it started before
// it calls it running: a claude that ends at once (a conversation it can't
// load, a crash) is a resume that failed, and the record stays paused. A
// var so tests can shorten it.
var ResumeSettle = 1500 * time.Millisecond

// ProcessGone reports whether no process has pid now (kill 0 answers
// ESRCH, claudecode.PIDGone): the one look that tells an ended process from a
// process list that did not answer. A var so tests can stand in for it.
var ProcessGone = claudecode.PIDGone

// resumeEndedAtOnce says why the process a resume started is not running
// after ResumeSettle ("" when it still runs, or when Arbor can't tell: its
// start time was never read). identify is Host.Identifier. A process list
// that gives no answer is not an ended process: Arbor asks the system
// whether the pid is gone, and looks again; still unknown after the last
// look, unsure says so and the resume counts as what its start said.
func resumeEndedAtOnce(ctx context.Context, identify func(context.Context, int) (string, string), pid int, start string, gone func(int) bool) (why, unsure string) {
	if pid <= 1 {
		return "", ""
	}
	if strings.TrimSpace(start) == "" {
		if gone != nil && gone(pid) {
			return endedAtOnce, ""
		}
		return "", ""
	}
	if ResumeSettle > 0 {
		select {
		case <-ctx.Done():
			return "", ""
		case <-time.After(ResumeSettle):
		}
	}
	const ended = endedAtOnce
	for try := 0; try < 4; try++ {
		if try > 0 {
			time.Sleep(EndedLookGap)
		}
		now, _ := identify(ctx, pid)
		switch {
		case strings.Join(strings.Fields(now), " ") == strings.Join(strings.Fields(start), " "):
			return "", ""
		case now != "":
			return ended, "" // another process has that pid now
		case ProcessGone(pid):
			return ended, ""
		}
		// ps gave no answer and the pid is there: look again
	}
	return "", "Arbor can't tell yet whether it kept running (the process list did not answer)"
}

const endedAtOnce = "it ended right after it started (its process was gone within a moment)"

type StartedGoneReader interface {
	StartedGone() func(pid int) bool
}

func startedGone(host Host) func(int) bool {
	if g, ok := host.(StartedGoneReader); ok {
		return g.StartedGone()
	}
	return nil
}

// EndedLookGap is the wait between resumeEndedAtOnce's looks.
var EndedLookGap = 300 * time.Millisecond

// startJob is the one run of a w resume's start (startResume,
// startOutsideResume): Bubbletea runs it, or the way out of Arbor waits for
// it (SettleStarts) and records its answer, so a q right after w never
// leaves an agent running with a record that says paused. A start that has
// not begun when Arbor quits is dropped: nothing runs, the record stays
// paused.
type startJob struct {
	name  string
	work  func() tea.Msg
	mu    sync.Mutex
	begun bool
	done  chan struct{}
	out   tea.Msg
}

// trackStart keeps the start of key in the project's Book until its answer
// is recorded (releaseStart).
func (m *State) trackStart(key, name string, work func() tea.Msg) *startJob {
	j := &startJob{name: name, work: work, done: make(chan struct{})}
	b := m.book()
	if b.starts == nil {
		b.starts = map[string]*startJob{}
	}
	b.starts[key] = j
	return j
}

func (j *startJob) cmd() tea.Cmd { return func() tea.Msg { return j.run() } }

// run runs the start the first time it is called and waits for it; every
// call gets its answer (nil when the way out dropped it before it began).
func (j *startJob) run() tea.Msg {
	j.mu.Lock()
	if j.begun {
		j.mu.Unlock()
		<-j.done
		return j.out
	}
	j.begun = true
	j.mu.Unlock()
	j.out = j.work()
	close(j.done)
	return j.out
}

// settle is the way out's wait: a start not begun is dropped (nil, true);
// one under way is waited for up to limit (its answer, true), else (nil,
// false).
func (j *startJob) settle(limit time.Duration) (tea.Msg, bool) {
	j.mu.Lock()
	if !j.begun {
		j.begun = true
		close(j.done)
		j.mu.Unlock()
		return nil, true
	}
	j.mu.Unlock()
	select {
	case <-j.done:
		return j.out, true
	case <-time.After(limit):
		return nil, false
	}
}

// SettleStarts waits, on the way out of Arbor and with no lock held, for
// every w resume of the project's Book still under way, up to limit in
// all: the answers to record (RecordStarts, under the project's lock), and
// the names of the agents whose start had not answered by then.
func (m *State) SettleStarts(limit time.Duration) (answers []tea.Msg, late []string) {
	deadline := time.Now().Add(limit)
	for _, j := range m.book().starts {
		out, ok := j.settle(max(0, time.Until(deadline)))
		switch {
		case !ok:
			late = append(late, j.name)
		case out != nil:
			answers = append(answers, out)
		}
	}
	return answers, late
}

// RecordStarts records the answers SettleStarts gave, as if they had come
// back while Arbor ran (the caller holds the project's lock).
func (m *State) RecordStarts(answers []tea.Msg) {
	for _, a := range answers {
		switch msg := a.(type) {
		case resumeDoneMsg:
			m.handleResumeDone(msg)
		case outsideResumeMsg:
			m.handleOutsideResume(msg)
		}
	}
}

// StartsUnderWay reports whether a w resume of the project's Book is under
// way.
func (m *State) StartsUnderWay() bool { return len(m.book().starts) > 0 }
