package agentops

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tracking"
)

func TestAPausedAdoptedAgentKeepsItsTmuxNameButNoProcess(t *testing.T) {
	st, h, node := adopted(t)
	drain(t, st, st.PauseOrResume())
	drain(t, st, st.StopKey(keyOf("y")))
	if !node.Paused || node.Outside {
		t.Fatalf("node after the stop = %+v", node)
	}
	if node.Process.TmuxSession != "proj" {
		t.Errorf("the paused record holds tmux name %q, want proj", node.Process.TmuxSession)
	}
	if !tracking.HoldsName(node) {
		t.Error("the name book would not count the paused record as holding its name")
	}
	if node.Process.TmuxPane != "" || node.Process.TmuxPID != 0 || node.Process.AgentPID != 0 {
		t.Errorf("the paused record still names a process: %+v", node.Process)
	}
	if h.notice == "" {
		t.Error("no notice")
	}
}

func TestAPausedAdoptedAgentIsResumedAsAnAdoptedOneNotAsOneArborStarted(t *testing.T) {
	st, h, node := adopted(t)
	drain(t, st, st.PauseOrResume())
	drain(t, st, st.StopKey(keyOf("y")))
	h.ws = newWorkspace(t)
	drain(t, st, st.PauseOrResume())
	if len(h.resumes) != 1 || h.resumes[0].ID != "sid-1" || h.resumes[0].Dir != "/work/repo" || h.resumes[0].Skip {
		t.Fatalf("resumes = %+v", h.resumes)
	}
	if node.Paused || node.Process.TmuxPane != "%77" {
		t.Errorf("node after resume = %+v", node)
	}
}

func TestTheNoticeOfAnAdoptedAgentResumedElsewhereSaysOnlyWhatIsTrue(t *testing.T) {
	cases := []struct {
		name         string
		held, runsIn string
		open         bool
		want, not    string
	}{
		{"the held session is still open", "proj", "proj-2", true, "It runs in tmux session proj-2; proj is still open, and Arbor leaves it alone", ""},
		{"the held session is gone and another record holds the name", "proj", "proj-2", false, "It runs in tmux session proj-2", "still open"},
		{"the row name differs from the held session", "work", "planner", false, "It runs in tmux session planner", "still open"},
		{"the held session was a clash name", "proj-2", "proj", false, "It runs in tmux session proj", "still open"},
		{"the same session again", "proj", "proj", true, "continuing its own conversation", "It runs in"},
	}
	for _, c := range cases {
		st, h, node := adopted(t)
		drain(t, st, st.PauseOrResume())
		drain(t, st, st.StopKey(keyOf("y")))
		node.Process.TmuxSession = c.held
		h.ws = newWorkspace(t)
		h.resumeSessionByName = map[string]string{agentName(node): c.runsIn}
		if c.open {
			h.panesNow = []TmuxPane{{Session: c.held, Pane: "%1"}}
		}
		drain(t, st, st.PauseOrResume())
		if node.Paused || node.Process.TmuxSession != c.runsIn {
			t.Fatalf("%s: node after w = %+v", c.name, node.Process)
		}
		if !strings.Contains(h.notice, c.want) || c.not != "" && strings.Contains(h.notice, c.not) {
			t.Errorf("%s: notice %q, want %q and not %q", c.name, h.notice, c.want, c.not)
		}
	}
}
