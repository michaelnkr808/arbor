package agentops

import (
	"errors"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func TestEachResultHasItsSentence(t *testing.T) {
	held := &refusedError{ConversationAlreadyRuns + " (process 7)", ConversationRuns}
	for _, c := range []struct {
		what              string
		o                 Outcome
		kind              OutcomeKind
		refusal           Refusal
		sentence, as, not string
	}{
		{"came back", cameBack(CameBack, "solo", " in ~/x, continuing its own conversation."), CameBack, NoRefusal,
			"Resumed solo in ~/x, continuing its own conversation.", "", "solo: "},
		{"a plain refusal", notBack("This needs a project folder"), NotBack, NoRefusal,
			"This needs a project folder", "This needs a project folder", "This needs a project folder"},
		{"claimed in another window", Outcome{Kind: NotBack, Refusal: ClaimedElsewhere, Name: "solo", Reason: BeingBroughtBackElsewhere}, NotBack, ClaimedElsewhere,
			"solo is being brought back in another window", "it is being brought back in another window", "it is being brought back in another window"},
		{"claimed here", Outcome{Kind: NotBack, Refusal: ClaimedHere, Name: "solo", Reason: "is being brought back"}, NotBack, ClaimedHere,
			"solo is being brought back", "solo is being brought back", "solo is being brought back"},
		{"the start failed", startOutcome(notResumedLead, "solo", errors.New("tmux said no"), 400, ". The worktree folder was put back at /x", ". It stays paused"), NotBack, NoRefusal,
			"Not resumed: solo: tmux said no. The worktree folder was put back at /x. It stays paused", "tmux said no. The worktree folder was put back at /x", "tmux said no. The worktree folder was put back at /x"},
		{"its conversation runs", startOutcome(notResumedLead, "solo", tmuxdesk.NothingStarted(held), 400, "", ". It stays paused"), NotBack, ConversationRuns,
			"Not resumed: solo: its conversation is already running (process 7). It stays paused", "its conversation is already running (process 7)", "its conversation is already running (process 7)"},
		{"it runs in a session", startOutcome(notResumedLead, "solo", tmuxdesk.AlreadyRuns("solo-2", "look there"), 400, ". Put back", ". It stays paused"), NotBack, NoRefusal,
			"Not resumed: solo: it is running already, in tmux session solo-2: look there", "it is running already, in tmux session solo-2: look there", "it is running already, in tmux session solo-2: look there"},
		{"nobody can tell yet", startOutcome(notResumedLead, "solo", tmuxdesk.LateStartIn(errors.New("tmux is slow"), tmuxdesk.MarkedPane{}), 400, "", ". It stays paused"), StartUnclear, NoRefusal,
			"solo: Arbor can't tell whether it started (tmux is slow); if it runs, its row follows it in a moment",
			"Arbor can't tell whether it started (tmux is slow); if it runs, its row follows it in a moment",
			"solo: Arbor can't tell whether it started (tmux is slow); if it runs, its row follows it in a moment"},
		{"not paused", notPausedNamed("solo", "it had already ended."), NotPaused, NoRefusal,
			"Not paused: solo: it had already ended.", "it had already ended.", "solo: it had already ended."},
	} {
		t.Run(c.what, func(t *testing.T) {
			if c.o.Kind != c.kind || c.o.Refusal != c.refusal {
				t.Errorf("kind %v refusal %v, want %v %v", c.o.Kind, c.o.Refusal, c.kind, c.refusal)
			}
			if got := c.o.Sentence(); got != c.sentence {
				t.Errorf("sentence %q, want %q", got, c.sentence)
			}
			if got := c.o.WhyFor("solo"); got != c.as {
				t.Errorf("reason for solo %q, want %q", got, c.as)
			}
			if got := c.o.WhyFor("other"); got != c.not {
				t.Errorf("reason under another name %q, want %q", got, c.not)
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
