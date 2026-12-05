package agentops

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/testkit"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// sideRig is a State on a fake host with one Claude agent "lead-one" (id L1)
// and one of its crew workers, a project (so the b menu works) and the Claude
// Code provider selected (so forking is possible).
type sideRig struct {
	st    *State
	h     *fakeHost
	fake  *testkit.FakeProvider
	agent *tree.Node
	work  *tree.Node
}

func newSideRig(t *testing.T, reply string) *sideRig {
	t.Helper()
	fake := newFakeProvider(reply)
	st, h := newState(t, fake)
	h.ws = workspace.Open(t.TempDir())
	h.provider = keys.ClaudeCode
	h.sources = map[string]SideSource{
		"claude:L1":    {Fork: "sess-long-L1", Tail: "User: fix it\nAgent: done, I changed a.go"},
		"worker:L1:w1": {Tail: "User: parse the file\nAgent: parsed"},
		"codex:cx":     {Fork: "thread-cx", Tail: "User: hi\nAgent: hello"},
	}
	polled(h, lead("L1", "lead-one", "idle"), workerOf("L1", "w1", "parser", "working"),
		AgentEntry{Key: "codex:cx", Runtime: tree.RuntimeCodex, ID: "cx", Name: "cx", State: "idle"})
	st.SyncClaudeNodes(time.Now())
	return &sideRig{st: st, h: h, fake: fake, agent: nodeWithKey(t, h, "claude:L1"), work: nodeWithKey(t, h, "worker:L1:w1")}
}

func TestBGoesStraightToTheBranchQuestion(t *testing.T) {
	r := newSideRig(t, "x")
	var hooked *tree.Node
	r.st.AgentBranchHook = func(p *tree.Node) tea.Cmd { hooked = p; return nil }
	r.h.cursor = r.agent.ID
	before := len(r.h.tree.Children(r.agent.ID))
	r.st.BeginAgentBranch()
	if hooked != r.agent {
		t.Errorf("b did not go to the branch question: hook got %v", hooked)
	}
	if len(r.h.tree.Children(r.agent.ID)) != before {
		t.Error("b made a node by itself")
	}
	// A worker can't be branched into an agent.
	hooked = nil
	r.h.cursor = r.work.ID
	r.st.BeginAgentBranch()
	if hooked != nil || !strings.Contains(r.h.notice, "can't be branched") {
		t.Errorf("worker: hooked %v, notice %q", hooked, r.h.notice)
	}
	// The root is not an agent.
	r.h.cursor = tree.RootID
	hooked = nil
	r.st.BeginAgentBranch()
	if hooked != nil || !strings.Contains(r.h.notice, "Only an agent") {
		t.Errorf("root: hooked %v, notice %q", hooked, r.h.notice)
	}
}

func TestBWithoutAHookSaysTheBranchIsNotBuilt(t *testing.T) {
	r := newSideRig(t, "x")
	r.h.cursor = r.agent.ID
	r.st.BeginAgentBranch()
	if !strings.Contains(r.h.notice, "isn't built yet") {
		t.Errorf("notice %q", r.h.notice)
	}
}
