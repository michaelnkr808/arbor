package agentsview

import (
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

func runHistoryCmd(t *testing.T, s *State, cmd tea.Cmd) {
	t.Helper()
	if cmd == nil {
		return
	}
	switch msg := cmd().(type) {
	case tea.BatchMsg:
		for _, c := range msg {
			runHistoryCmd(t, s, c)
		}
	case HistoryDoneMsg:
		if msg.Err != nil {
			t.Fatalf("append: %v", msg.Err)
		}
		s.HandleHistoryDone(msg)
	}
}

func pollPanes(t *testing.T, s *State, codex, openCode, basic []CodexPane) {
	t.Helper()
	live := map[string]bool{}
	for _, p := range append(append(append([]CodexPane{}, codex...), openCode...), basic...) {
		live[p.Name] = true
	}
	s.handlePoll(ClaudePollMsg{
		At:       time.Now(),
		Tmux:     tmuxResult{Ok: true, Live: live},
		Codex:    CodexResult{Ok: true, Panes: codex},
		OpenCode: CodexResult{Ok: true, Panes: openCode},
		Basic:    CodexResult{Ok: true, Panes: basic},
	})
	runHistoryCmd(t, s, s.FlushHistory())
}

func historyByName(t *testing.T, s *State) map[string][]workspace.HistoryRecord {
	t.Helper()
	recs, err := s.host.Workspace().ReadHistory(s.HistoryNow().Format(workspace.DayLayout))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][]workspace.HistoryRecord{}
	for _, r := range recs {
		out[r.Name] = append(out[r.Name], r)
	}
	return out
}

func TestEveryPaneProgramGetsARecentLineWhenItEnds(t *testing.T) {
	s, _, alpha, _ := newState(t)
	born := time.Now().Add(-5 * time.Minute)
	codex := []CodexPane{{Name: "cx", State: CodexIdle, Created: born, Path: alpha.Path, ProjectID: alpha.ID, ProjectName: alpha.Name, Found: true, Runtime: "codex"}}
	openCode := []CodexPane{{Name: "oc", Created: born, Path: alpha.Path, ProjectID: alpha.ID, ProjectName: alpha.Name, Found: true, Runtime: "opencode"}}
	basic := []CodexPane{{Name: "gk", Created: born, Path: alpha.Path, ProjectID: alpha.ID, ProjectName: alpha.Name, Found: true, Runtime: "grok"}}
	pollPanes(t, s, codex, openCode, basic)
	pollPanes(t, s, codex, openCode, basic)
	for range MissesToRemove + 2 {
		pollPanes(t, s, nil, nil, nil)
	}
	got := historyByName(t, s)
	for name, runtime := range map[string]string{"cx": "codex", "oc": "opencode", "gk": "grok"} {
		recs := got[name]
		if len(recs) != 1 {
			t.Errorf("%s (%s) has %d Recent lines, want 1: %+v", name, runtime, len(recs), recs)
			continue
		}
		r := recs[0]
		if r.Runtime != runtime || r.HowItEnded != workspace.EndedVanished || r.Project != alpha.Name || !r.Started.Equal(born) {
			t.Errorf("%s's line = %+v, want runtime %s, vanished, project %s, started at its tmux session's creation", name, r, runtime, alpha.Name)
		}
	}
	if len(s.history.Today) != 3 {
		t.Errorf("Recent lists %d lines, want 3", len(s.history.Today))
	}
}

func TestAReusedPaneProgramNameGetsALineForEachRun(t *testing.T) {
	s, _, alpha, _ := newState(t)
	first := []CodexPane{{Name: "oc", Created: time.Now().Add(-time.Hour), Path: alpha.Path, Runtime: "opencode"}}
	second := []CodexPane{{Name: "oc", Created: time.Now().Add(-time.Minute), Path: alpha.Path, Runtime: "opencode"}}
	pollPanes(t, s, nil, first, nil)
	pollPanes(t, s, nil, first, nil)
	for range MissesToRemove + 1 {
		pollPanes(t, s, nil, nil, nil)
	}
	pollPanes(t, s, nil, second, nil)
	pollPanes(t, s, nil, second, nil)
	for range MissesToRemove + 1 {
		pollPanes(t, s, nil, nil, nil)
	}
	if recs := historyByName(t, s)["oc"]; len(recs) != 2 || recs[0].Started.Equal(recs[1].Started) {
		t.Fatalf("oc run twice has lines %+v, want two with their own starts", recs)
	}
}

func TestAPaneProgramMissingForOnePollIsNotEnded(t *testing.T) {
	s, _, alpha, _ := newState(t)
	panes := []CodexPane{{Name: "gk", Created: time.Now(), Path: alpha.Path, Runtime: "grok"}}
	pollPanes(t, s, nil, nil, panes)
	pollPanes(t, s, nil, nil, panes)
	pollPanes(t, s, nil, nil, nil)
	for range MissesToRemove + 2 {
		pollPanes(t, s, nil, nil, panes)
	}
	if recs := historyByName(t, s)["gk"]; len(recs) != 0 {
		t.Fatalf("a grok agent that was back after one poll got lines %+v", recs)
	}
}
