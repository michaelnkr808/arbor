package agentops

import (
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tree"
)

var startedAt = time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)

func liveClaudeRig(t *testing.T, recorded string) (*State, *fakeHost, *tree.Node, AgentEntry) {
	t.Helper()
	st, h := newState(t, newFakeProvider("x"))
	n := ownAgent(t, h, "keen", "term-a", "/p")
	n.ResumeID, n.Process.ClaudeStart, n.AgentModel = "a", "S1", recorded
	n.Process.ProcAt = startedAt.UnixMilli()
	e := listedOwn("keen", "a", "S1", "/p")
	return st, h, n, e
}

func TestAClaudeModelSwitchedInFlightIsWhatTheRecordKeeps(t *testing.T) {
	st, h, n, e := liveClaudeRig(t, "sonnet")
	e.LiveModel, e.LiveModelAt = "claude-opus-4-5-20251101", startedAt.Add(time.Minute)
	polled(h, e)
	st.SyncClaudeNodes(time.Now())
	if n.AgentModel != "claude-opus-4-5-20251101" {
		t.Fatalf("model %q", n.AgentModel)
	}
	saves := h.saves
	syncTimes(st, 3)
	if h.saves != saves || n.AgentModel != "claude-opus-4-5-20251101" {
		t.Errorf("%d more saves, model %q", h.saves-saves, n.AgentModel)
	}
}

func TestAClaudeModelOfTheSameFamilyKeepsTheShortName(t *testing.T) {
	for _, c := range []struct{ recorded, live string }{
		{"opus", "claude-opus-5-5"},
		{"opus[1m]", "claude-opus-5-5"},
		{"opusplan", "claude-sonnet-4-5-20250929"},
		{"claude-haiku-4-5", "claude-haiku-4-5"},
	} {
		st, h, n, e := liveClaudeRig(t, c.recorded)
		e.LiveModel, e.LiveModelAt = c.live, startedAt.Add(time.Minute)
		polled(h, e)
		st.SyncClaudeNodes(time.Now())
		if n.AgentModel != c.recorded {
			t.Errorf("%s with %s running: model %q", c.recorded, c.live, n.AgentModel)
		}
	}
}

func TestAModelReadFromBeforeTheStartIsNotTaken(t *testing.T) {
	st, h, n, e := liveClaudeRig(t, "sonnet")
	e.LiveModel, e.LiveModelAt = "claude-opus-4-5-20251101", startedAt.Add(-time.Minute)
	polled(h, e)
	st.SyncClaudeNodes(time.Now())
	if n.AgentModel != "sonnet" {
		t.Errorf("model %q", n.AgentModel)
	}
}

func TestAStartRecordedThisRunStillFollowsTheSwitch(t *testing.T) {
	st, h, n, e := liveClaudeRig(t, "sonnet")
	e.StartedHere, e.StartedPane, e.StartedPID, e.StartedModel = true, "%1", 100, "sonnet"
	e.LiveModel, e.LiveModelAt = "claude-haiku-4-5", startedAt.Add(time.Minute)
	polled(h, e)
	syncTimes(st, 2)
	saves := h.saves
	syncTimes(st, 3)
	if n.AgentModel != "claude-haiku-4-5" || h.saves != saves {
		t.Errorf("model %q, %d more saves", n.AgentModel, h.saves-saves)
	}
}

func TestAnAgentArborDidNotStartKeepsItsRecord(t *testing.T) {
	st, h, n, e := liveClaudeRig(t, "sonnet")
	n.Process.ProcAt = 0
	e.LiveModel, e.LiveModelAt = "claude-opus-4-5-20251101", startedAt.Add(time.Minute)
	polled(h, e)
	st.SyncClaudeNodes(time.Now())
	if n.AgentModel != "sonnet" {
		t.Errorf("model %q", n.AgentModel)
	}
}

func TestACodexModelSwitchedInFlightIsWhatTheRecordKeeps(t *testing.T) {
	r := newFoldRig(t, true)
	codexChild(r)
	r.child.AgentModel, r.child.Process.ProcAt = "gpt-5.4", startedAt.UnixMilli()
	if r.child.Process.TmuxSession == "" {
		r.child.Process.TmuxSession = "add-b"
	}
	e := codexListed("add-b", r.cwt)
	e.LiveModel, e.LiveModelAt = "gpt-5.5", startedAt.Add(time.Minute)
	polled(r.h, e)
	syncTimes(r.st, 2)
	if r.child.AgentModel != "gpt-5.5" {
		t.Errorf("model %q", r.child.AgentModel)
	}
}

func TestAnOpenCodeModelSwitchedInFlightIsWhatTheRecordKeeps(t *testing.T) {
	r := newFoldRig(t, true)
	ocChild(r)
	r.child.Process.ProcAt = startedAt.UnixMilli()
	if r.child.Process.TmuxSession == "" {
		r.child.Process.TmuxSession = "add-b"
	}
	e := AgentEntry{Key: "opencode:add-b", Runtime: "opencode", ID: "add-b", Name: "add-b", State: "idle", TmuxName: "add-b", Worktree: r.cwt, SessionBegan: sessionBegan}
	r.child.AgentModel = "opencode/big-pickle#high"
	e.LiveModel, e.LiveModelAt = "opencode/big-pickle", startedAt.Add(time.Minute)
	polled(r.h, e)
	syncTimes(r.st, 2)
	if r.child.AgentModel != "opencode/big-pickle#high" {
		t.Fatalf("the same model with its variant: %q", r.child.AgentModel)
	}
	e.LiveModel = "anthropic/claude-sonnet-4-5"
	polled(r.h, e)
	syncTimes(r.st, 2)
	if r.child.AgentModel != "anthropic/claude-sonnet-4-5" {
		t.Errorf("model %q", r.child.AgentModel)
	}
}

func TestAClaudeAgentOnItsProgramsOwnModelIsNotPinned(t *testing.T) {
	st, h, n, e := liveClaudeRig(t, "")
	e.LiveModel, e.LiveModelAt = "claude-opus-4-5-20251101", startedAt.Add(time.Minute)
	polled(h, e)
	syncTimes(st, 2)
	if n.AgentModel != "" {
		t.Errorf("model %q", n.AgentModel)
	}
	st, h, n, e = liveClaudeRig(t, "")
	e.StartedHere, e.StartedPane, e.StartedPID = true, "%1", 100
	e.LiveModel, e.LiveModelAt = "claude-opus-4-5-20251101", startedAt.Add(time.Minute)
	polled(h, e)
	syncTimes(st, 2)
	if n.AgentModel != "" {
		t.Errorf("a start recorded this run: model %q", n.AgentModel)
	}
}

func TestACodexAgentOnItsProgramsOwnModelIsNotPinned(t *testing.T) {
	r := newFoldRig(t, true)
	codexChild(r)
	r.child.AgentModel, r.child.Process.ProcAt = "", startedAt.UnixMilli()
	if r.child.Process.TmuxSession == "" {
		r.child.Process.TmuxSession = "add-b"
	}
	e := codexListed("add-b", r.cwt)
	e.LiveModel, e.LiveModelAt = "gpt-5.5", startedAt.Add(time.Minute)
	polled(r.h, e)
	syncTimes(r.st, 2)
	if r.child.AgentModel != "" {
		t.Errorf("model %q", r.child.AgentModel)
	}
}

func TestAnOpenCodeAgentOnItsProgramsOwnModelIsNotPinned(t *testing.T) {
	r := newFoldRig(t, true)
	ocChild(r)
	r.child.AgentModel, r.child.Process.ProcAt = "", startedAt.UnixMilli()
	if r.child.Process.TmuxSession == "" {
		r.child.Process.TmuxSession = "add-b"
	}
	e := AgentEntry{Key: "opencode:add-b", Runtime: "opencode", ID: "add-b", Name: "add-b", State: "idle", TmuxName: "add-b", Worktree: r.cwt, SessionBegan: sessionBegan}
	e.LiveModel, e.LiveModelAt = "opencode/big-pickle", startedAt.Add(time.Minute)
	polled(r.h, e)
	syncTimes(r.st, 2)
	if r.child.AgentModel != "" {
		t.Errorf("model %q", r.child.AgentModel)
	}
}
