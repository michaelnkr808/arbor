package agentsview

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/claudecode"
)

func TestAgentNamePrefersClaudeNameOverSharedTmuxSession(t *testing.T) {
	m := &State{}
	m.agents.TmuxNames = map[string]string{"a": "arbor-2", "b": "arbor-2", "c": "arbor-2"}
	a := claudecode.Session{ID: "a", Name: "planner"}
	b := claudecode.Session{ID: "b", Name: "worker-a"}
	c := claudecode.Session{ID: "c"}
	m.agents.Sessions = []claudecode.Session{a, b, c}
	if got := m.agentName(a); got != "planner" {
		t.Errorf("a = %q", got)
	}
	if got := m.agentName(b); got != "worker-a" {
		t.Errorf("b = %q", got)
	}
	if got := m.agentName(c); got != "arbor-2" {
		t.Errorf("unnamed session = %q, want its tmux name", got)
	}
}

func TestAgentNameLoneNamedSessionKeepsItsTmuxName(t *testing.T) {
	m := &State{}
	m.agents.TmuxNames = map[string]string{"a": "arbor-2"}
	a := claudecode.Session{ID: "a", Name: "claude-chose-this"}
	m.agents.Sessions = []claudecode.Session{a}
	if got := m.agentName(a); got != "arbor-2" {
		t.Errorf("got %q, want the tmux name", got)
	}
}

func TestAgentNameLoneSessionWithUserGivenNameShowsIt(t *testing.T) {
	m := &State{}
	m.agents.TmuxNames = map[string]string{"a": "arbor-2"}
	a := claudecode.Session{ID: "a", Name: "my-rename", NameByUser: true}
	m.agents.Sessions = []claudecode.Session{a}
	if got := m.agentName(a); got != "my-rename" {
		t.Errorf("got %q, want the name the owner gave", got)
	}
}

func TestApplyCardsMarksOnlyUserGivenNames(t *testing.T) {
	for source, want := range map[string]bool{"user": true, "derived": false, "auto": false, "collision": false, "": false} {
		cards := map[int]claudecode.Card{7: {PID: 7, SessionID: "s", NameSource: source}}
		list := []claudecode.Session{{ID: "a", PID: 7, Name: "n", Kind: claudecode.KindInteractive}}
		applyCards(list, cards)
		if list[0].NameByUser != want {
			t.Errorf("nameSource %q: NameByUser = %v, want %v", source, list[0].NameByUser, want)
		}
		m := &State{}
		m.agents.TmuxNames = map[string]string{"a": "arbor-2"}
		wantName := "arbor-2"
		if want {
			wantName = "n"
		}
		if got := m.agentName(list[0]); got != wantName {
			t.Errorf("nameSource %q: row shows %q, want %q", source, got, wantName)
		}
	}
}
