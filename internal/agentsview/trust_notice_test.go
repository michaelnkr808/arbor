package agentsview

import (
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func TestTheTrustQuestionReplacesTheStartedNotice(t *testing.T) {
	s, h, _, _ := newState(t)
	s.agents.Started = map[string]StartedAgent{"ag1": {At: time.Now().Add(-6 * time.Second), Pane: "%7", PID: 4242, Program: tmuxdesk.ProgramClaude, ProjectID: s.host.Project().ID}}
	h.SetNotice(StartedNotice(AgentStartedMsg{Name: "ag1"}))
	s.handleTrustProbe(TrustProbeMsg{Name: "ag1", Trust: true})
	got := h.Notice()
	if strings.Contains(got, "stuck?") || !strings.Contains(got, "ag1 is waiting for you to trust the folder") {
		t.Errorf("notice = %q", got)
	}
}

func TestTheTrustQuestionLeavesAnotherNoticeAlone(t *testing.T) {
	s, h, _, _ := newState(t)
	s.agents.Started = map[string]StartedAgent{"ag1": {At: time.Now().Add(-6 * time.Second), Pane: "%7", PID: 4242, Program: tmuxdesk.ProgramClaude, ProjectID: s.host.Project().ID}}
	h.SetNotice("Closed other: it starts again as a new conversation")
	s.handleTrustProbe(TrustProbeMsg{Name: "ag1", Trust: true})
	if got := h.Notice(); got != "Closed other: it starts again as a new conversation" {
		t.Errorf("notice = %q", got)
	}
}

func TestTheTrustQuestionNeverReplacesAnotherAgentsStartedNotice(t *testing.T) {
	s, h, _, _ := newState(t)
	s.agents.Started = map[string]StartedAgent{"ag1": {At: time.Now().Add(-6 * time.Second), Pane: "%7", PID: 4242, Program: tmuxdesk.ProgramClaude, ProjectID: s.host.Project().ID}}
	notice := StartedNotice(AgentStartedMsg{Name: "ag10"})
	h.SetNotice(notice)
	s.handleTrustProbe(TrustProbeMsg{Name: "ag1", Trust: true})
	if got := h.Notice(); got != notice {
		t.Errorf("notice = %q", got)
	}
}

func TestTheTrustLineKeepsWhatFollowsTheStuckLine(t *testing.T) {
	s, h, _, _ := newState(t)
	s.agents.Started = map[string]StartedAgent{"ag1": {At: time.Now().Add(-6 * time.Second), Pane: "%7", PID: 4242, Program: tmuxdesk.ProgramClaude, ProjectID: s.host.Project().ID}}
	h.SetNotice(StartedNotice(AgentStartedMsg{Name: "ag1"}) + ". ag1 started without your rules: 2 lines")
	s.handleTrustProbe(TrustProbeMsg{Name: "ag1", Trust: true})
	got := h.Notice()
	if !strings.Contains(got, "ag1 is waiting for you to trust the folder") || !strings.HasSuffix(got, ". ag1 started without your rules: 2 lines") {
		t.Errorf("notice = %q", got)
	}
}

func TestTheTrustLineIsNotSaidForCodex(t *testing.T) {
	s, h, _, _ := newState(t)
	s.agents.Started = map[string]StartedAgent{"cx1": {At: time.Now().Add(-6 * time.Second), Pane: "%7", PID: 4242, Program: tmuxdesk.ProgramCodex, ProjectID: s.host.Project().ID}}
	notice := StartedNotice(AgentStartedMsg{Name: "cx1"})
	h.SetNotice(notice)
	s.handleTrustProbe(TrustProbeMsg{Name: "cx1", Trust: true})
	if got := h.Notice(); got != notice {
		t.Errorf("notice = %q", got)
	}
}
