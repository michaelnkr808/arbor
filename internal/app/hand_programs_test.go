package app

import (
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tree"
)

func TestOnlyAClaudeCodeAgentStartedByHandIsPausedAndTheOthersAreLeftRunning(t *testing.T) {
	eachCutProgram(t, func(t *testing.T, r *cutRig) {
		if r.k.IsClaudeCode() {
			t.Skip("hand_settings_test.go")
		}
		r.tmux("new-session", "-d", "-s", "hand", "-x", "160", "-y", "40", "-c", r.a.Path, r.k.Process())
		time.Sleep(300 * time.Millisecond)
		r.polls(3)
		oneOnAt(r.m, 160, 40)
		key := ""
		for _, row := range r.m.agents.AgentRows() {
			if row.TmuxName == "hand" && row.NodeID == "" {
				key = row.Key
			}
		}
		if key == "" {
			t.Fatalf("no row for the agent started by hand: %+v", r.m.agents.AgentRows())
		}
		for _, way := range []func(){
			func() { press(r.m, "w") },
			func() { command(r.m, "restart hand") },
			func() { command(r.m, "close hand") },
		} {
			r.m.agents.SetCursorKey(key)
			r.m.View()
			r.m.notice = ""
			way()
			if r.m.notice == "" || r.m.tv.StopPending() || r.m.tv.AgentFoldOpen() || r.m.closing.phase != closeNone {
				t.Errorf("notice %q, a question is open", r.m.notice)
			}
		}
		if !strings.Contains(strings.Join(r.agents(), "\n"), "hand ") {
			t.Errorf("it was stopped: %q", r.agents())
		}
		for _, n := range onDisk(t, r.ws, r.a).State().Nodes {
			if n.Type == tree.NodeAgent && n.Process.TmuxSession == "hand" && n.Paused {
				t.Errorf("a paused record of it: %+v", n)
			}
		}
	})
}
