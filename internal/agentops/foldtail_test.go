package agentops

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/llm"
	"github.com/michaelnkr808/arbor/internal/testkit"
)

// codeModeRefusal is Claude Code's own words when it will not resume a
// session started in Code Mode outside its terminal.
const codeModeRefusal = "Claude Code stopped before it started: Failed to resume session: This session was started in Code Mode (experimental) and can't be resumed here"

// forkRefuser answers every request that copies a session with an error, and
// every other request through the scripted fake. tailErr, when set, makes
// the transcript request fail too.
type forkRefuser struct {
	*testkit.FakeProvider
	tailErr error
}

func (p *forkRefuser) Stream(ctx context.Context, req llm.Request) <-chan llm.Event {
	if req.ForkFrom == "" && p.tailErr == nil {
		return p.FakeProvider.Stream(ctx, req)
	}
	err := p.tailErr
	if req.ForkFrom != "" {
		err = errors.New(codeModeRefusal)
	}
	p.FakeProvider.Stream(ctx, req) // record the request; its reply is not read
	out := make(chan llm.Event, 1)
	out <- llm.Event{Kind: llm.EventError, Err: err}
	close(out)
	return out
}

// useForkRefuser makes every provider the rig builds a forkRefuser.
func useForkRefuser(r *foldRig, tailErr error) {
	p := &forkRefuser{FakeProvider: r.fake, tailErr: tailErr}
	r.st.Factory = func(_, _, _ string) (llm.Provider, error) { return p, nil }
}

func TestAgentFoldFallsBackToTheTranscriptWhenTheForkFails(t *testing.T) {
	r := newFoldRig(t, false)
	useForkRefuser(r, nil)
	r.open(t)
	reqs := r.fake.AllRequests()
	if len(reqs) != 2 {
		t.Fatalf("requests = %d, want the fork then the transcript", len(reqs))
	}
	if reqs[0].ForkFrom != "sess-C1" {
		t.Errorf("first request fork = %q", reqs[0].ForkFrom)
	}
	tail := reqs[1]
	if tail.ForkFrom != "" || !tail.OneShot || !tail.ChildEnv || !strings.Contains(tail.System, "User: add b\nAgent: done") {
		t.Errorf("transcript request = fork %q oneshot %v childenv %v system %q", tail.ForkFrom, tail.OneShot, tail.ChildEnv, tail.System)
	}
	f := r.st.fold
	if f.Summary != foldSummaryText || f.Forked || !f.Tail {
		t.Errorf("fold = summary %q forked %v tail %v", f.Summary, f.Forked, f.Tail)
	}
	view := r.st.AgentFoldView()
	for _, want := range []string{"from the end of its transcript", "its session was started in Code Mode", foldSummaryText} {
		if !strings.Contains(view, want) {
			t.Errorf("pane lacks %q:\n%s", want, view)
		}
	}
	// Claude Code's own words stay out of the pane
	// and go to the log instead.
	for _, raw := range []string{"Failed to resume", "stopped before it started", "copying its session failed"} {
		if strings.Contains(view, raw) {
			t.Errorf("pane shows the raw failure %q:\n%s", raw, view)
		}
	}
	if !strings.Contains(strings.Join(r.h.events, "\n"), "Failed to resume session") {
		t.Errorf("the log lacks the raw failure: %q", r.h.events)
	}
	// The fold still goes all the way through.
	r.press(t, "y")
	if git(t, r.pwt, "show", "HEAD:b.txt") != "hello" {
		t.Error("the parent's branch does not have b.txt")
	}
}

func TestAgentFoldShowsBothReasonsWhenTheTranscriptFailsToo(t *testing.T) {
	r := newFoldRig(t, false)
	useForkRefuser(r, errors.New("the transcript model is overloaded"))
	r.h.cursor = r.child.ID
	startFoldAnswered(t, r.st)
	if r.st.AgentFoldOpen() {
		t.Fatal("the fold pane stayed open without a summary")
	}
	for _, want := range []string{"Code Mode", "busy or over its usage limit", "Nothing was merged"} {
		if !strings.Contains(r.h.notice, want) {
			t.Errorf("notice lacks %q: %q", want, r.h.notice)
		}
	}
	// The raw messages go to the log, not the notice.
	if strings.Contains(r.h.notice, "the transcript model is overloaded") || strings.Contains(r.h.notice, "Failed to resume") {
		t.Errorf("notice shows a raw failure: %q", r.h.notice)
	}
	logged := strings.Join(r.h.events, "\n")
	for _, raw := range []string{"the transcript model is overloaded", "Failed to resume session"} {
		if !strings.Contains(logged, raw) {
			t.Errorf("the log lacks %q: %q", raw, r.h.events)
		}
	}
	if strings.Contains(r.h.notice, "did not report how it is signed in") {
		t.Errorf("notice hides the real reason: %q", r.h.notice)
	}
}

func TestAgentFoldWithoutATranscriptShowsTheForkReason(t *testing.T) {
	r := newFoldRig(t, false)
	useForkRefuser(r, nil)
	r.h.sources["claude:C1"] = SideSource{Fork: "sess-C1", Folder: r.cwt, ListedPane: "%5"}
	r.h.cursor = r.child.ID
	startFoldAnswered(t, r.st)
	if r.st.AgentFoldOpen() || !strings.Contains(r.h.notice, "Code Mode") || !strings.Contains(r.h.notice, "transcript") {
		t.Errorf("open %v notice %q", r.st.AgentFoldOpen(), r.h.notice)
	}
	if n := r.fake.RequestCount(); n != 1 {
		t.Errorf("requests = %d, want only the fork", n)
	}
}

func TestShipFallsBackToTheTranscriptWhenTheForkFails(t *testing.T) {
	r := newFoldRig(t, true)
	useForkRefuser(r, nil)
	r.ship(t)
	f := r.st.fold
	if f.Summary != foldSummaryText || f.Forked || !f.Tail {
		t.Errorf("ship = summary %q forked %v tail %v", f.Summary, f.Forked, f.Tail)
	}
	view := r.st.AgentFoldView()
	if !strings.Contains(view, "from the end of its transcript") || strings.Contains(view, "no summary was written") {
		t.Errorf("pane:\n%s", view)
	}
}
