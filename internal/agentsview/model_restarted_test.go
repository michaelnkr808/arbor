package agentsview

import (
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tree"
)

type modelRead struct {
	screen, file string
	fileAt       time.Time
	want         string
}

func TestAnAgentStartedAgainShowsTheModelItWasStartedOn(t *testing.T) {
	answered := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	began := answered.Add(time.Minute)
	later := began.Add(time.Minute)
	for name, c := range map[string]struct {
		id, started string
		reads       []modelRead
	}{
		"OpenCode": {programs.IDOpenCode, "opencode/pear", []modelRead{
			{"", "opencode/quince", answered, "opencode/pear"},
			{"Pear OpenCode", "opencode/quince", answered, "opencode/pear"},
			{"Quince OpenCode", "opencode/quince", answered, "opencode/quince"},
			{"Pear OpenCode", "opencode/quince", answered, "opencode/pear"},
			{"Pear OpenCode", "opencode/pear", later, "opencode/pear"},
			{"Plum OpenCode", "opencode/plum", later.Add(time.Minute), "opencode/plum"},
		}},
		"OpenCode on the conversation's own model": {programs.IDOpenCode, "opencode/pear", []modelRead{
			{"Quince OpenCode", "opencode/quince", answered, "opencode/quince"},
			{"Quince OpenCode", "opencode/quince", answered, "opencode/quince"},
			{"Pear OpenCode", "opencode/quince", answered, "opencode/pear"},
		}},
		"OpenCode, an older conversation": {programs.IDOpenCode, "opencode/pear", []modelRead{
			{"Pear OpenCode", "opencode/quince", answered, "opencode/pear"},
			{"Quince OpenCode", "opencode/quince", later, "opencode/quince"},
			{"Plum OpenCode", "opencode/plum", answered, "opencode/plum"},
			{"Plum OpenCode", "opencode/plum", answered, "opencode/plum"},
		}},
		"OpenCode, an older conversation and the prompt stays": {programs.IDOpenCode, "opencode/pear", []modelRead{
			{"Pear OpenCode", "opencode/quince", answered, "opencode/pear"},
			{"Quince OpenCode", "opencode/quince", later, "opencode/quince"},
			{"Quince OpenCode", "opencode/plum", answered, "Quince OpenCode"},
			{"Quince OpenCode", "opencode/plum", answered, "Quince OpenCode"},
			{"Quince OpenCode", "opencode/quince", later.Add(time.Minute), "opencode/quince"},
		}},
		"OpenCode, a new conversation after a switch": {programs.IDOpenCode, "opencode/pear", []modelRead{
			{"Pear OpenCode", "opencode/pear", later, "opencode/pear"},
			{"Quince OpenCode", "opencode/quince", later.Add(time.Second), "opencode/quince"},
			{"Quince OpenCode", "", time.Time{}, "opencode/quince"},
			{"Plum OpenCode", "", time.Time{}, "Plum OpenCode"},
		}},
		"Codex, an older conversation": {programs.IDCodex, "gpt-6-luna", []modelRead{
			{"gpt-6-luna", "gpt-6-terra", answered, "gpt-6-luna"},
			{"gpt-6-sol", "gpt-6-sol", later, "gpt-6-sol"},
			{"gpt-6-terra", "gpt-6-terra", answered, "gpt-6-terra"},
		}},
		"Codex": {programs.IDCodex, "gpt-6-luna", []modelRead{
			{"gpt-6-luna", "gpt-6-terra", answered, "gpt-6-luna"},
			{"", "gpt-6-terra", answered, "gpt-6-luna"},
			{"gpt-6-luna", "gpt-6-sol", later, "gpt-6-sol"},
		}},
		"Grok Build":  {programs.IDGrok, "grok-5", []modelRead{{"Grok 5", "", time.Time{}, "Grok 5"}}},
		"Muse Code":   {programs.IDMuse, "muse-small", []modelRead{{"muse-small", "", time.Time{}, "muse-small"}}},
		"Antigravity": {programs.IDAntigravity, "Gemini 5", []modelRead{{"Gemini 5", "Gemini 4", answered, "Gemini 5"}}},
	} {
		t.Run(name, func(t *testing.T) {
			s, _, alpha, _ := newState(t)
			k := programs.ByID(c.id)
			s.agents.Started = map[string]StartedAgent{"lit": {At: began, Model: c.started}}
			for i, r := range c.reads {
				p := CodexPane{Name: "lit", PaneID: "%7", Path: alpha.Path, ProjectID: alpha.ID, ProjectName: alpha.Name, Found: true, Runtime: k.Runtime, proc: 70, Created: began, Model: r.screen}
				if got := s.modelAfter(t, k, p, r.file, r.fileAt, began.Add(time.Duration(i)*time.Second)); got != r.want {
					t.Errorf("read %d: the row says %q, want %q", i, got, r.want)
				}
			}
		})
	}
}

func (m *State) modelAfter(t *testing.T, k programs.Kind, p CodexPane, file string, fileAt, now time.Time) string {
	t.Helper()
	key := k.RowKey(p.Name)
	msg := ClaudePollMsg{At: now, TokensRead: true, Models: map[string]string{}, ModelsAt: map[string]time.Time{}}
	if file != "" {
		msg.Models[key], msg.ModelsAt[key] = file, fileAt
	}
	msg.Codex, msg.OpenCode, msg.Basic = CodexResult{Ok: true}, CodexResult{Ok: true}, CodexResult{Ok: true}
	switch {
	case k.IsCodex():
		msg.Codex.Panes = []CodexPane{p}
	case k.IsOpenCode():
		msg.OpenCode.Panes = []CodexPane{p}
	default:
		msg.Basic.Panes = []CodexPane{p}
	}
	m.handlePoll(msg)
	for _, r := range m.AgentRows() {
		if r.Key == key {
			return r.ShownModel
		}
	}
	t.Fatal("no row")
	return ""
}

func TestACodexSwitchInANewConversationWithNoFileShows(t *testing.T) {
	s, _, alpha, _ := newState(t)
	k := programs.ByID(programs.IDCodex)
	began := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	answered := began.Add(time.Minute)
	for i, r := range []modelRead{
		{"gpt-6-terra", "gpt-6-terra", answered, "gpt-6-terra"},
		{"gpt-6-luna", "gpt-6-terra", answered, "gpt-6-luna"},
		{"", "gpt-6-terra", answered, "gpt-6-luna"},
		{"gpt-6-luna", "gpt-6-luna", answered.Add(4 * time.Minute), "gpt-6-luna"},
		{"gpt-6-luna", "gpt-6-sol", answered.Add(5 * time.Minute), "gpt-6-sol"},
	} {
		p := CodexPane{Name: "lit", PaneID: "%7", Path: alpha.Path, ProjectID: alpha.ID, ProjectName: alpha.Name, Found: true, Runtime: k.Runtime, proc: 70, Created: began, Model: r.screen}
		if got := s.modelAfter(t, k, p, r.file, r.fileAt, answered.Add(time.Duration(i+1)*time.Second)); got != r.want {
			t.Errorf("read %d: the row says %q, want %q", i, got, r.want)
		}
	}
}

func TestAClaudeRowStartedOnAnotherModelShowsItUntilAnAnswer(t *testing.T) {
	answered := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	began := answered.Add(time.Minute)
	for name, c := range map[string]struct {
		started, file, said string
		fileAt, setAt       time.Time
		want                string
	}{
		"another model":              {"haiku", "claude-opus-5-6", "", answered, time.Time{}, "haiku"},
		"the same one by its family": {"opus", "claude-opus-5-6", "", answered, time.Time{}, "claude-opus-5-6"},
		"the one picked before":      {"opus", "claude-fable-5-2", "Opus 5.6", answered, answered.Add(time.Second), "Opus 5.6"},
		"with 1M context":            {"claude-opus-5-6[1m]", "claude-opus-5-6", "", answered, time.Time{}, "claude-opus-5-6"},
		"an answer since":            {"haiku", "claude-opus-5-6", "", began.Add(time.Minute), time.Time{}, "claude-opus-5-6"},
		"a switch since":             {"haiku", "claude-opus-5-6", "Fable 5.2", answered, began.Add(time.Minute), "Fable 5.2"},
		"no model named":             {"", "claude-opus-5-6", "", answered, time.Time{}, "claude-opus-5-6"},
	} {
		s, _, _, _ := newState(t)
		key := programs.ClaudeKey("a")
		s.agents.Started = map[string]StartedAgent{"lit": {At: began, Model: c.started}}
		s.agents.Models, s.agents.ModelsAt = map[string]string{key: c.file}, map[string]time.Time{key: c.fileAt}
		s.agents.Sessions, s.agents.TmuxNames = []claudecode.Session{{ID: "a", SessionID: "one"}}, map[string]string{"a": "lit"}
		s.agents.ModelsSaid, s.agents.ModelsSet = map[string]string{key: c.said}, map[string]setModel{key: {name: c.said, at: c.setAt}}
		row := Row{Key: key, TmuxName: "lit"}
		row.Runtime = tree.RuntimeClaude
		s.holdStartModels()
		s.markTokens(&row)
		if row.ShownModel != c.want {
			t.Errorf("%s: the row says %q, want %q", name, row.ShownModel, c.want)
		}
	}
}

func TestAClaudeRowInAnotherConversationNoLongerShowsTheStartModel(t *testing.T) {
	answered := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	began := answered.Add(time.Minute)
	type look struct {
		conversation, file string
		fileAt             time.Time
		want               string
	}
	for name, looks := range map[string][]look{
		"after a switch": {
			{"one", "claude-fable-5-2", answered, "haiku"},
			{"one", "claude-opus-5-6", began.Add(time.Minute), "claude-opus-5-6"},
			{"two", "claude-opus-5-6", answered, "claude-opus-5-6"},
			{"one", "claude-fable-5-2", answered, "claude-fable-5-2"},
		},
		"with no switch": {
			{"one", "claude-fable-5-2", answered, "haiku"},
			{"two", "claude-opus-5-6", answered, "claude-opus-5-6"},
		},
		"from a conversation with no answer": {
			{"one", "", time.Time{}, ""},
			{"two", "claude-opus-5-6", answered, "claude-opus-5-6"},
		},
	} {
		s, _, alpha, _ := newState(t)
		s.agents.Started = map[string]StartedAgent{"lit": {At: began, Model: "haiku"}}
		for i, l := range looks {
			msg := ClaudePollMsg{At: began.Add(time.Duration(i) * time.Second), TokensRead: true, Models: map[string]string{}, ModelsAt: map[string]time.Time{}}
			msg.Sessions = []claudecode.Session{{ID: "a" + l.conversation, SessionID: l.conversation, State: claudecode.StateIdle}}
			msg.Tmux.Ok, msg.Tmux.Names, msg.Tmux.Live = true, map[string]string{"a" + l.conversation: "lit"}, map[string]bool{"lit": true}
			msg.Groups = map[string]SessionGroup{"a" + l.conversation: {ProjectID: alpha.ID, ProjectName: alpha.Name, Found: true}}
			key := programs.ClaudeKey("a" + l.conversation)
			if l.file != "" {
				msg.Models[key], msg.ModelsAt[key] = l.file, l.fileAt
			}
			s.handlePoll(msg)
			got := "no row"
			for _, r := range s.AgentRows() {
				if r.Key == key {
					got = r.ShownModel
				}
			}
			if got != l.want {
				t.Errorf("%s, look %d: the row says %q, want %q", name, i, got, l.want)
			}
		}
	}
}

func TestAPickBackToTheConversationsModelAfterAStartReachesTheRecord(t *testing.T) {
	s, _, alpha, _ := newState(t)
	k := programs.ByID(programs.IDOpenCode)
	answered := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	began := answered.Add(time.Minute)
	s.agents.Started = map[string]StartedAgent{"lit": {At: began, Model: "opencode/pear"}}
	for i, c := range []struct {
		screen, file string
		fileAt       time.Time
		picked       string
	}{
		{"Pear OpenCode", "opencode/quince", answered, ""},
		{"Quince OpenCode", "opencode/quince", answered, "Quince OpenCode"},
		{"Quince OpenCode", "opencode/quince", answered, "Quince OpenCode"},
		{"Quince OpenCode", "opencode/quince", began.Add(time.Minute), ""},
	} {
		p := CodexPane{Name: "lit", PaneID: "%7", Path: alpha.Path, ProjectID: alpha.ID, ProjectName: alpha.Name, Found: true, Runtime: k.Runtime, proc: 70, Created: began, Model: c.screen}
		s.modelAfter(t, k, p, c.file, c.fileAt, began.Add(time.Duration(i)*time.Second))
		if got, _, _ := s.pickedOnScreen(k.RowKey("lit")); got != c.picked {
			t.Errorf("read %d: the record is given %q, want %q", i, got, c.picked)
		}
	}
}
