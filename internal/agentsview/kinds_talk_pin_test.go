package agentsview

import (
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tokens"
)

func TestPinListedRowsByTheirWord(t *testing.T) {
	m, _, _, _ := newState(t)
	for word, want := range map[string]bool{"": true, "claude": true, "codex": false} {
		r := Row{Key: "tmux:st", TmuxName: "st"}
		r.State, r.Runtime = StartingState, word
		if IsStartingRow(r) != want {
			t.Errorf("starting row of %q: %v, want %v", word, !want, want)
		}
	}
	for _, c := range []struct {
		word string
		rank agentRank
		want string
	}{{"codex", RankIdle, "idle"}, {"codex", RankWorking, "working"}, {"claude", RankIdle, ""}, {"", RankIdle, ""}, {"", RankWorking, ""}} {
		r := Row{Rank: c.rank}
		r.Runtime = c.word
		if got := treeState(r); got != c.want {
			t.Errorf("tree state of %q rank %d: %q, want %q", c.word, c.rank, got, c.want)
		}
	}
	for word, want := range map[string]string{"": tmuxdesk.ProgramClaude, "claude": tmuxdesk.ProgramClaude, "codex": tmuxdesk.ProgramCodex} {
		if got := programOf(word); got != want {
			t.Errorf("programOf(%q) = %q, want %q", word, got, want)
		}
	}
	m.agents.Tokens = map[string]tokens.Figure{
		programs.ClaudeKey("a"): {Tokens: 1000, LastActive: time.Now(), Asked: true},
		programs.CodexKey("b"):  {Tokens: 1000, LastActive: time.Now(), Asked: true},
	}
	for _, c := range []struct {
		key, word string
		asked     bool
	}{{programs.ClaudeKey("a"), "claude", true}, {programs.CodexKey("b"), "codex", false}} {
		r := Row{Key: c.key, Rank: RankIdle}
		r.Runtime = c.word
		m.markTokens(&r)
		if r.Asked != c.asked || (r.State == "asked?") != c.asked {
			t.Errorf("%s: asked %v state %q", c.key, r.Asked, r.State)
		}
	}
	m.agents.MCPPrints = map[string]mcpRecord{"a": {Print: "old"}}
	m.mcpOld.look.Now = map[string]string{"a": "new"}
	for word, want := range map[string]bool{"claude": true, "codex": false} {
		r := Row{Key: programs.ClaudeKey("a"), Session: &claudecode.Session{ID: "a"}}
		r.Runtime = word
		if m.MCPOutOfDate(r) != want {
			t.Errorf("old MCP mark of a %q row: %v, want %v", word, !want, want)
		}
	}
	codexRow := Row{Key: programs.CodexKey("cx"), TmuxName: "cx"}
	codexRow.Runtime, codexRow.Name, codexRow.State = "codex", "cx", "idle"
	if got, want := m.UnlistedDetail(codexRow), m.CodexRowDetail(codexRow); got.Hint != want.Hint || !strings.HasPrefix(got.Hint, "A Codex agent.") {
		t.Errorf("a Codex row's detail: %q", got.Hint)
	}
	tmuxRow := Row{Key: "tmux:st", TmuxName: "st"}
	tmuxRow.Name, tmuxRow.State = "st", "starting"
	if got := m.UnlistedDetail(tmuxRow); strings.HasPrefix(got.Hint, "A Codex agent.") {
		t.Errorf("a started row's detail: %q", got.Hint)
	}
	if l := m.listingOf(nil, whoFacts{}, codexRow); l.Program != "codex" || l.Origin != "" || !l.Agent {
		t.Errorf("a Codex row's listing: %+v", l)
	}
	if l := m.listingOf(nil, whoFacts{}, tmuxRow); l.Program != "claude" || !l.Agent {
		t.Errorf("a started row's listing: %+v", l)
	}
	session := Row{Key: programs.ClaudeKey("s1"), Session: &claudecode.Session{ID: "s1", PID: 42}}
	session.Runtime = "claude"
	record := Row{Key: "node:p:n", NodeID: "n", ProjectID: "p"}
	for _, c := range []struct {
		name string
		row  Row
		want string
	}{
		{"codex row with no pane", codexRow, "Arbor can't tell which pane that Codex agent is in"},
		{"a record's row", record, "Select an agent in a tmux session first"},
		{"a started row", tmuxRow, "Arbor can't tell which pane that agent is in"},
		{"a session with no tmux", session, "That's one of your own terminals; Arbor only answers agents it found in tmux"},
	} {
		if _, why := m.answerTargetOf(c.row); why != c.want {
			t.Errorf("%s: %q, want %q", c.name, why, c.want)
		}
	}
}
