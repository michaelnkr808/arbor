package agentsview

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tree"
)

func TestACodexFoldOrBranchNeverTakesAnotherAgentsConversation(t *testing.T) {
	home, dir := t.TempDir(), t.TempDir()
	t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))
	start := time.Now().Add(-time.Hour)
	codexThreadFile(t, home, dir, "the-others", start.Add(time.Minute), 10000, "")
	m, _, _, _ := newState(t)
	m.agents.CodexPanes = []CodexPane{{Name: "a", Path: dir, PaneID: "%1", Created: start}, {Name: "b", Path: dir, PaneID: "%2", Created: start}}
	src := m.SideSource("codex:a", 2000)
	if src.Fork != "" || src.Tail != "" || src.Why == "" {
		t.Errorf("fold source %+v", src)
	}
	if got := m.BranchSource("codex:a"); got.Runtime != tree.RuntimeCodex || got.Fork != "" || got.Why == "" {
		t.Errorf("branch source %+v", got)
	}
	if _, thread, ok := m.AgentIdentity("codex:a", true); !ok || thread != "" {
		t.Errorf("identity %q %v", thread, ok)
	}
}

func TestACodexAgentWithTwoConversationsInItsFolderIsNotGuessed(t *testing.T) {
	home, dir := t.TempDir(), t.TempDir()
	t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))
	start := time.Now().Add(-time.Hour)
	codexThreadFile(t, home, dir, "one", start.Add(time.Minute), 10000, "")
	codexThreadFile(t, home, dir, "two", start.Add(2*time.Minute), 10000, "")
	m, _, _, _ := newState(t)
	m.agents.CodexPanes = []CodexPane{{Name: "a", Path: dir, PaneID: "%1", Created: start}}
	if src := m.SideSource("codex:a", 2000); src.Fork != "" {
		t.Errorf("guessed %q", src.Fork)
	}
}
