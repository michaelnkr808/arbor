package app

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tree"
)

// These tests run the whole program with the fake claude and the fake tmux:
// the one screen shows the project's agents as nodes, and the
// keys on an agent node go to the same answering, jumping and stopping code as
// the Agents view. Nothing here touches a real tmux server or session.

const (
	treePermScreen = ` Bash command
 ls -la
╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌

 Do you want to proceed?
 ❯ 1. Yes
   2. Yes, and always allow access to /tmp/x from this project
   3. No
 Esc to cancel · Tab to amend
`
	treeIdleScreen = "\n────────────────────────────────\n❯ \n────────────────────────────────\n  ? for shortcuts\n"
)

// treeNode finds the agent node with this title.
func treeNode(t *testing.T, m *Model, title string) *tree.Node {
	t.Helper()
	for _, n := range m.tree.State().Nodes {
		if n.Type.IsAgent() && n.Title == title {
			return n
		}
	}
	titles := []string{}
	for _, n := range m.tree.State().Nodes {
		titles = append(titles, n.Title)
	}
	t.Fatalf("no agent node %q among %q", title, titles)
	return nil
}

// answerable tells the fake tmux that pane %400 (arbor-live-one) runs claude,
// which is what the checks before typing ask it.
func (e *previewEnv) answerable(t *testing.T) {
	t.Helper()
	t.Setenv("FAKE_TMUX_PANEINFO", "arbor-live-one\tclaude\t400\tclaude")
}

// onNode puts the Tree cursor on a node the way moving to it does, and
// delivers what the move started (the screen capture) like Bubbletea would.
func (e *previewEnv) onNode(n *tree.Node) {
	e.m.cursorID = n.ID
	feed(e.m, e.m.agentsAfterKey())
}

// sent is the typing calls the fake tmux saw (answers and replies).
func (e *previewEnv) sent(t *testing.T) []string {
	t.Helper()
	var out []string
	for _, name := range []string{"send-keys", "set-buffer", "paste-buffer"} {
		for _, c := range e.tmuxCallsNamed(t, name) {
			out = append(out, strings.Join(c, " "))
		}
	}
	return out
}

// Enter on an agent is the live view. Outside tmux it only says
// how to start Arbor inside tmux, and moves nothing.
func TestEnterOutsideTmuxSaysHowToStartInTheAgentsView(t *testing.T) {
	e := newPreviewEnv(t)
	const want = "start Arbor inside tmux for the live view (tmux new -s desk, then arbor)"
	e.pick(t, "arbor-live-one")
	press(e.m, "enter")
	if e.m.notice != want {
		t.Errorf("Agents view: notice = %q, want %q", e.m.notice, want)
	}
	for _, c := range e.tmuxCalls(t) {
		switch c[0] {
		case "swap-pane", "join-pane", "break-pane", "split-window", "kill-pane", "respawn-pane":
			t.Errorf("Enter outside tmux made tmux call %q", c)
		}
	}
}

func TestOnlyTheLinkIsSavedForAnAgentNode(t *testing.T) {
	e := newPreviewEnv(t)
	e.setScreen("SCREEN TEXT THAT MUST NOT BE SAVED\n")
	one := treeNode(t, e.m, "arbor-live-one")
	e.onNode(one)
	kid, _ := e.m.tree.AddAgentNode(one.ID, "kept-kid", tree.NodeAgent, "") // keeps its link
	kid.ClaudeID, kid.AgentRuntime, kid.Kept = "k0000001", tree.RuntimeClaude, true
	e.m.persist()
	state, err := tree.Load(e.m.savePath)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range state.Nodes {
		if n.Type.IsAgent() && n.Title != "arbor-live-one" && n.Title != "kept-kid" {
			t.Errorf("an agent node with nothing to keep it was saved: %+v", n)
		}
		if n.Type == tree.NodeAgent && (n.ClaudeState != "" || n.Summary != "") {
			t.Errorf("more than the link was saved: %+v", n)
		}
	}
	saved := state.Nodes[one.ID]
	if saved == nil || saved.ClaudeID != "i0000001" || saved.AgentRuntime != tree.RuntimeClaude || len(saved.ChildrenIDs) != 1 {
		t.Errorf("the link = %+v", saved)
	}
}

// The question that starts a session puts it under the nearest saved node when
// the cursor is on a worker (which is never saved).
func TestStartingASessionFromAWorkerNodeUsesTheLeadAsParent(t *testing.T) {
	e := newPreviewEnv(t)
	lead := treeNode(t, e.m, "arbor-live-one")
	worker, err := e.m.tree.AddAgentNode(lead.ID, "a worker", tree.NodeCrewWorker, "worker:x:y")
	if err != nil {
		t.Fatal(err)
	}
	e.m.cursorID = worker.ID
	e.m.openClaudePrompt(0, "")
	if got := e.m.agents.Prompt().ParentID; got != lead.ID {
		t.Errorf("parent = %s, want the lead %s", got, lead.ID)
	}
}
