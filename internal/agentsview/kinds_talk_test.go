package agentsview

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestAListedRowOfAnotherProgramIsNeverClaudes(t *testing.T) {
	m, _, _, _ := newState(t)
	m.agents.MCPPrints = map[string]mcpRecord{"a": {Print: "old"}}
	m.mcpOld.look.Now = map[string]string{"a": "new"}
	for word, reason := range map[string]string{
		"opencode": "Arbor can't tell which pane that OpenCode agent is in",
		"zzz":      "Arbor doesn't know this program, so it does nothing with it",
	} {
		r := Row{Key: "tmux:x", TmuxName: "x", Rank: RankIdle, Session: &claudecode.Session{ID: "a", PID: 42}}
		r.Runtime, r.State, r.Name = word, StartingState, "x"
		if _, why := m.answerTargetOf(r); why != reason {
			t.Errorf("%s: reply %q, want %q", word, why, reason)
		}
		if IsStartingRow(r) || treeState(Row{AgentRow: r.AgentRow, Rank: RankIdle}) != "" || m.MCPOutOfDate(r) {
			t.Errorf("%s: starting %v, state %q, old MCP %v", word, IsStartingRow(r), treeState(r), m.MCPOutOfDate(r))
		}
		r.Session = nil
		if l := m.listingOf(nil, whoFacts{}, r); l.Program != programs.Shown(word) {
			t.Errorf("%s: listing program %q", word, l.Program)
		}
		if d := m.UnlistedDetail(r); d.Hint == m.CodexRowDetail(r).Hint {
			t.Errorf("%s: a Codex detail", word)
		}
	}
}
