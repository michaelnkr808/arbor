package agentsview

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// r with the cursor's row gone (its agent changed a moment ago and
// the list has not caught up) did nothing and said nothing, so the reply
// typed next ran as list keys. r says why it did nothing.
func TestRWithTheCursorsRowGoneSaysWhy(t *testing.T) {
	s, h, _, _ := newState(t)
	pid := s.host.Project().ID
	s.agents.Started = map[string]StartedAgent{"ag1": {At: time.Now(), ProjectID: pid}, "other": {At: time.Now(), ProjectID: pid}}
	s.PointAgentsAt("tmux:ag1")
	if row, ok := s.CursorRow(); !ok || row.Key != "tmux:ag1" {
		t.Fatalf("cursor on %q (%v)", row.Key, ok)
	}
	delete(s.agents.Started, "ag1")
	h.notice = ""
	if _, used := s.handleAgentsKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("r")}); !used {
		t.Fatal("r was not used")
	}
	if !strings.Contains(h.notice, "changed a moment ago") {
		t.Errorf("r with the cursor's row gone: notice %q", h.notice)
	}
}
