package agentsview

import (
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// An agent Arbor started that sits on a startup question has no conversation
// yet. It keeps its row, the row says it needs the owner, its pane can be
// answered, and its node is not counted as missing.
func TestAgentOnTheCodeModeQuestionKeepsItsRecordAndNeedsYou(t *testing.T) {
	s, h, _, _ := newState(t)
	d := tmuxdesk.New()
	d.TmuxBin = "/usr/bin/true"
	s.EnableDesk(d)
	s.agents.Started = map[string]StartedAgent{"ag1": {At: time.Now().Add(-time.Minute), Pane: "%7", PID: 4242, Program: tmuxdesk.ProgramClaude, ProjectID: s.host.Project().ID}}
	n, err := h.tree.AddAgentNode(tree.RootID, "ag1", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.Kept, n.ClaudeID, n.Process.TmuxSession = true, "C1", "ag1"

	// Before the pane is known to show a question, a missing node counts up.
	if s.OnStartupPromptNode(h.tree, "C1") {
		t.Fatal("a node whose pane shows no question counts as on a startup question")
	}

	// The read of the pane found the Code Mode question.
	s.handleTrustProbe(TrustProbeMsg{Name: "ag1", Startup: true})
	if !s.OnStartupPromptNode(h.tree, "C1") {
		t.Fatal("a node on a startup question would be counted missing: it would be removed")
	}
	if !s.OnStartupPrompt("ag1") {
		t.Error("OnStartupPrompt = false")
	}

	row := s.unlistedRows()[s.host.Project().ID][0]
	if row.TmuxName != "ag1" || !row.Warn || row.Rank != RankNeedsYou || row.State != startupRowState {
		t.Errorf("row = %+v", row)
	}
	det := s.UnlistedDetail(row)
	if !strings.Contains(det.Reason, "Code Mode") || !strings.Contains(det.Hint, "1 (start without Code Mode) or 2 (turn on Code Mode)") {
		t.Errorf("detail = %+v", det)
	}
	tgt, why := s.answerTargetFor(row)
	if why != "" || tgt.Pane.PaneID != "%7" || tgt.Pane.PID != 4242 || tgt.Program != tmuxdesk.ProgramClaude {
		t.Errorf("target = %+v, %q", tgt, why)
	}

	// Answered: the next read shows no question, the agent is an ordinary one
	// again, and a missing node counts up as before.
	s.handleTrustProbe(TrustProbeMsg{Name: "ag1"})
	if s.OnStartupPrompt("ag1") {
		t.Error("still on the startup prompt after it cleared")
	}
	if _, why := s.answerTargetFor(row); why == "" {
		t.Error("an unlisted agent with no question is answerable")
	}
	if s.OnStartupPromptNode(h.tree, "C1") {
		t.Error("a missing node is not counted after the question was answered")
	}
	// A failed read keeps what was known.
	s.handleTrustProbe(TrustProbeMsg{Name: "ag1", Trust: true})
	s.handleTrustProbe(TrustProbeMsg{Name: "ag1", Failed: true})
	if !s.OnStartupPrompt("ag1") {
		t.Error("a failed read cleared the flag")
	}
}

// The trust question keeps the record the same way.
func TestAgentOnTheTrustDialogIsNotCountedMissing(t *testing.T) {
	s, h, _, _ := newState(t)
	s.agents.Started = map[string]StartedAgent{"ag2": {At: time.Now(), Pane: "%8", PID: 99, Trust: true}}
	n, err := h.tree.AddAgentNode(tree.RootID, "ag2", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.Kept, n.LiveKey, n.Process.TmuxSession = true, "tmux:ag2", "ag2"
	if !s.OnStartupPromptNode(h.tree, "tmux:ag2") {
		t.Fatal("a node on the trust dialog would be counted missing")
	}
}
