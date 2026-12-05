package agentsview

import (
	"context"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// startRig is a State with a fake git and a fake start, over the answer rig's
// fake tmux and host: the setup the picker tests share. Its starts are kept in
// opts instead of running.
type startRig struct {
	*answerRig
	g      *fakeGit
	opts   []tmuxdesk.StartOptions
	parent *tree.Node
}

func newStartRig(t *testing.T) *startRig {
	t.Helper()
	r := &startRig{answerRig: newAnswerRig(t, idleClaudeScreen), g: &fakeGit{}}
	r.s.desk.ClaudeBin = "/usr/bin/true"
	r.h.home = t.TempDir()
	cwd := r.h.project.Path
	sess := &r.s.agents.Sessions[0]
	sess.SessionID, sess.Cwd = "sess-start", cwd
	r.s.agents.Ctx = context.Background()
	r.s.agents.Started = map[string]StartedAgent{}
	r.s.SetBranchOps(r.g, func(_ context.Context, o tmuxdesk.StartOptions) (tmuxdesk.Started, error) {
		r.g.calls = append(r.g.calls, "start")
		r.opts = append(r.opts, o)
		return tmuxdesk.Started{Name: o.Name, Pane: "%8", PID: 4343}, nil
	})
	p, err := r.h.tree.AddAgentNode(tree.RootID, "parent", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	p.Kept, p.BaseBranch, p.AgentRuntime, p.ClaudeID = true, "main", tree.RuntimeClaude, "s1"
	r.parent = p
	return r
}
