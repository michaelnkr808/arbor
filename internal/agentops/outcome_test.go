package agentops

import (
	"errors"
	"regexp"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

var commitHash = regexp.MustCompile(`\([0-9a-f]{10}\)`)

func (r *foldRig) asked(t *testing.T) (*Answer, tea.Msg) {
	t.Helper()
	r.h.cursor = r.child.ID
	var cmd tea.Cmd
	a := r.st.Answering(func() { cmd = r.st.PauseOrResume() })
	if cmd == nil {
		return a, nil
	}
	return a, cmd()
}

func checkOutcome(t *testing.T, h *fakeHost, a *Answer, kind OutcomeKind, refusal Refusal, want string) {
	t.Helper()
	o := a.Outcome()
	if o.Kind != kind || o.Refusal != refusal {
		t.Errorf("kind %d refusal %d, want %d %d", o.Kind, o.Refusal, kind, refusal)
	}
	if commitHash.ReplaceAllString(h.notice, "(HASH)") != want || o.Sentence() != h.notice {
		t.Errorf("notice   %q\nsentence %q\nwant     %q", h.notice, o.Sentence(), want)
	}
}

const cantTellYet = "Arbor can't tell yet whether it kept running (the process list did not answer)"

func TestEachResumeAnswerHasItsSentence(t *testing.T) {
	for _, c := range []struct {
		name    string
		change  func(*resumeDoneMsg)
		kind    OutcomeKind
		refusal Refusal
		want    string
		why     string
	}{
		{"back", func(*resumeDoneMsg) {}, CameBack, NoRefusal,
			"Resumed branch: add b in its worktree, continuing its own conversation.", ""},
		{"fresh", func(m *resumeDoneMsg) { m.Fresh = true }, CameBackFresh, NoRefusal,
			"Resumed branch: add b in its worktree, started fresh: it had no conversation to continue.", ""},
		{"unsure", func(m *resumeDoneMsg) { m.Unsure = cantTellYet }, CameBackUnsure, NoRefusal,
			"Resumed branch: add b in its worktree, continuing its own conversation. " + cantTellYet + ".", ""},
		{"nothing started", func(m *resumeDoneMsg) { m.Err = tmuxdesk.NothingStarted(errors.New("tmux wasn't found")) }, NotBack, NoRefusal,
			"Not resumed: branch: add b: tmux wasn't found. It stays paused", "tmux wasn't found"},
		{"may have started", func(m *resumeDoneMsg) { m.Err = errors.New("tmux broke off") }, NotBack, NoRefusal,
			"Not resumed: branch: add b: tmux broke off. It may have started anyway; look at its row", "tmux broke off"},
		{"runs in a session", func(m *resumeDoneMsg) { m.Err = tmuxdesk.AlreadyRuns("add-b-2", "look there") }, NotBack, NoRefusal,
			"Not resumed: branch: add b: it is running already, in tmux session add-b-2: look there", "it is running already, in tmux session add-b-2: look there"},
		{"nobody can tell", func(m *resumeDoneMsg) {
			m.Err = tmuxdesk.LateStartIn(errors.New("tmux is slow"), tmuxdesk.MarkedPane{})
		}, StartUnclear, NoRefusal,
			"branch: add b: Arbor can't tell whether it started (tmux is slow); if it runs, its row follows it in a moment",
			"Arbor can't tell whether it started (tmux is slow); if it runs, its row follows it in a moment"},
		{"runs in a pane it can't take", func(m *resumeDoneMsg) {
			m.Rejoined, m.Pane = true, tracking.Pane{Session: "other", ID: "%9"}
		}, NotBack, ConversationRuns,
			"Not resumed: branch: add b: its conversation is already running in pane %9 of \"other\", Arbor does not know its pane. It stays paused",
			"its conversation is already running in pane %9 of \"other\", Arbor does not know its pane"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newFoldRig(t, true)
			r.paused(t)
			a, msg := r.asked(t)
			done := msg.(resumeDoneMsg)
			c.change(&done)
			r.st.handleResumeDone(done)
			checkOutcome(t, r.h, a, c.kind, c.refusal, c.want)
			if o := a.Outcome(); c.why != "" && o.WhyFor("branch: add b") != c.why {
				t.Errorf("its own reason %q, want %q", o.WhyFor("branch: add b"), c.why)
			}
		})
	}
}

type heldHost struct {
	*fakeHost
	refusal Refusal
}

func (h heldHost) AskConversation() func(id, dir string) (string, Refusal) {
	return func(string, string) (string, Refusal) { return "words of the host", h.refusal }
}

func TestAConversationInTheWayIsRefusedByKind(t *testing.T) {
	for _, refusal := range []Refusal{ConversationRuns, ConversationUnclear} {
		r := newFoldRig(t, true)
		r.paused(t)
		r.st.host = heldHost{r.h, refusal}
		a, msg := r.asked(t)
		r.st.handleResumeDone(msg.(resumeDoneMsg))
		checkOutcome(t, r.h, a, NotBack, refusal, "Not resumed: branch: add b: words of the host. It stays paused")
	}
}

func TestAStartClaimIsRefusedByKind(t *testing.T) {
	r := newFoldRig(t, true)
	r.paused(t)
	r.h.claimedElsewhere = map[string]bool{"sess-C1": true}
	a, _ := r.asked(t)
	checkOutcome(t, r.h, a, NotBack, ClaimedElsewhere, "branch: add b is being brought back in another window")
	if why := a.Outcome().WhyFor("branch: add b"); why != "it is being brought back in another window" {
		t.Errorf("its own reason %q", why)
	}
}

func TestEachPauseAnswerHasItsSentence(t *testing.T) {
	for _, c := range []struct {
		name   string
		change func(*pauseDoneMsg)
		kind   OutcomeKind
		want   string
	}{
		{"paused", func(*pauseDoneMsg) {}, WasPaused, "Paused branch: add b: the agent was stopped. Its changes were committed on arbor/child (HASH). Its folder and branch stay; w resumes it"},
		{"not committed", func(m *pauseDoneMsg) { m.Err = errors.New("the commit failed") }, NotPaused, "Not paused: the commit failed. branch: add b keeps running"},
		{"not stopped", func(m *pauseDoneMsg) { m.StopErr = errors.New("tmux broke off") }, NotPaused, "Not paused: branch: add b: tmux broke off; nothing was stopped. Its changes were committed on arbor/child (HASH)."},
		{"had ended", func(m *pauseDoneMsg) { m.Stop = "had already ended" }, NotPaused, "Not paused: branch: add b: the agent Arbor started had already ended. Its changes were committed on arbor/child (HASH)."},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newFoldRig(t, true)
			r.h.cursor = r.child.ID
			var cmd tea.Cmd
			started := false
			a := r.st.Answering(func() { cmd, started = r.st.PauseRunning() })
			if !started {
				t.Fatalf("not started: %q", r.h.notice)
			}
			done := cmd().(pauseDoneMsg)
			c.change(&done)
			r.st.handlePauseDone(done)
			checkOutcome(t, r.h, a, c.kind, NoRefusal, c.want)
			if paused := r.h.tree.Get(r.child.ID).Paused; paused != (c.kind == WasPaused) {
				t.Errorf("paused %v", paused)
			}
		})
	}
}

func TestAResumeThatOpensNoPaneGivesItsAnswer(t *testing.T) {
	for _, c := range []struct {
		name    string
		change  func(*outsideResumeMsg)
		kind    OutcomeKind
		refusal Refusal
		end     string
	}{
		{"back", func(*outsideResumeMsg) {}, CameBack, NoRefusal, "continuing its own conversation"},
		{"unsure", func(m *outsideResumeMsg) { m.Unsure = cantTellYet }, CameBackUnsure, NoRefusal, "continuing its own conversation. " + cantTellYet},
		{"nothing started", func(m *outsideResumeMsg) { m.Err = tmuxdesk.NothingStarted(errors.New("tmux wasn't found")) }, NotBack, NoRefusal, ": tmux wasn't found. It stays stopped"},
		{"its conversation runs", func(m *outsideResumeMsg) {
			m.Err = tmuxdesk.NothingStarted(&refusedError{ConversationAlreadyRuns, ConversationRuns})
		}, NotBack, ConversationRuns, ": " + ConversationAlreadyRuns + ". It stays stopped"},
	} {
		t.Run(c.name, func(t *testing.T) {
			st, h, _ := adopted(t)
			drain(t, st, st.PauseOrResume())
			drain(t, st, st.StopKey(keyOf("y")))
			h.ws = newWorkspace(t)
			var cmd tea.Cmd
			a := st.Answering(func() { cmd = st.PauseOrResume() })
			if cmd == nil || st.AgentFoldOpen() {
				t.Fatalf("no start without a pane: %q", h.notice)
			}
			done := cmd().(outsideResumeMsg)
			c.change(&done)
			st.handleOutsideResume(done)
			o := a.Outcome()
			if o.Kind != c.kind || o.Refusal != c.refusal {
				t.Errorf("kind %d refusal %d, want %d %d", o.Kind, o.Refusal, c.kind, c.refusal)
			}
			if o.Sentence() != h.notice || !strings.HasSuffix(h.notice, c.end) {
				t.Errorf("notice %q, sentence %q, want the end %q", h.notice, o.Sentence(), c.end)
			}
		})
	}
}

func TestACodexThatAlreadyRunsIsRefusedByKind(t *testing.T) {
	for _, c := range []struct {
		name string
		set  func(r *foldRig, a, b *tree.Node)
		want string
	}{
		{"in another agent's pane", func(r *foldRig, a, b *tree.Node) {
			a.Process.TmuxSession = "que-2"
			withCodexRunningIn(t, b.ResumeID, a.Process.TmuxPID, folderOf(b))
			withRunningPane(r, "que-2", a.Process.TmuxPane, a.Process.TmuxPID)
		}, "quit it there first"},
		{"in a pane that is not its own", func(r *foldRig, a, b *tree.Node) {
			withCodexRunningIn(t, b.ResumeID, 4209, folderOf(b))
			withRunningPane(r, "par", "%9", 4209)
		}, "not under the agent's own name"},
		{"outside tmux", func(r *foldRig, a, b *tree.Node) {
			withCodexRunningIn(t, b.ResumeID, 4200, folderOf(b))
		}, "in no pane of Arbor's tmux server"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r, a, b := rejoinRig(t)
			c.set(r, a, b)
			before := len(r.h.resumes)
			r.h.cursor = b.ID
			answer := r.st.Answering(func() { drain(t, r.st, r.st.PauseOrResume()) })
			o := answer.Outcome()
			if o.Kind != NotBack || o.Refusal != ConversationRuns || o.Sentence() != r.h.notice {
				t.Errorf("%+v, notice %q", o, r.h.notice)
			}
			if !strings.Contains(o.Reason, ConversationAlreadyRuns) || !strings.Contains(o.Reason, c.want) {
				t.Errorf("reason %q, want %q", o.Reason, c.want)
			}
			if !b.Paused || len(r.h.resumes) != before {
				t.Errorf("paused %v, %d started", b.Paused, len(r.h.resumes)-before)
			}
		})
	}
}

func TestAnAnswerIsGivenOnce(t *testing.T) {
	a := &Answer{}
	a.Give(notBack("first"))
	a.Give(cameBack(CameBack, "solo", ""))
	if a.Outcome().Reason != "first" {
		t.Errorf("the answer changed: %+v", a.Outcome())
	}
	var nobody *Answer
	nobody.Give(notBack("x"))
	if nobody.Outcome().Kind != NoOutcome {
		t.Error("an answer nobody asked for was kept")
	}
}

func TestAResumesAnswerGoesToTheOneWhoAsked(t *testing.T) {
	r := newFoldRig(t, true)
	r.paused(t)
	r.h.cursor = r.child.ID
	r.h.conversationRuns = map[string]string{"sess-C1": ConversationAlreadyRuns + " (Claude process 4242)"}
	asked := r.st.Answering(func() { drain(t, r.st, r.st.PauseOrResume()) })
	r.h.conversationRuns = nil
	again := r.st.Answering(func() { drain(t, r.st, r.st.PauseOrResume()) })
	if o := asked.Outcome(); o.Kind != NotBack || o.Refusal != ConversationRuns {
		t.Errorf("first try: %+v", o)
	}
	if o := again.Outcome(); o.Kind != CameBack && o.Kind != CameBackUnsure || o.Sentence() != r.h.notice {
		t.Errorf("second try: %+v, notice %q", o, r.h.notice)
	}
}
