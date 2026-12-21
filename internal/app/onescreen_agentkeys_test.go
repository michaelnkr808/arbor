package app

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/llm"
	"github.com/michaelnkr808/arbor/internal/testkit"
)

// The one screen runs b, u, P and w on the selected agent by calling the
// action itself (agentops), with no view switch. Each case pins what the key
// did before that change: the same notice, the same question or pane, the
// same refusal, and the one screen stays the view.
func TestOneScreenAgentActionsKeepTheirNoticesPromptsAndRefusals(t *testing.T) {
	for _, c := range []struct {
		name                  string
		merged, session, tmux bool
		on                    string // "child" or "head" (the project heading)
		key                   string
		notice                string // the notice starts with this
		fold, prompt          bool   // a fold, ship or pause pane is open; the branch question is open
		header                string // the branch question's header
	}{
		{name: "b opens the branch question", session: true, on: "child", key: "b", prompt: true,
			header: "Branch child into a new worktree from arbor/child; uncommitted work is included. Enter starts, Esc cancels."},
		{name: "b refuses without a conversation", on: "child", key: "b",
			notice: "Arbor can't find that agent's conversation yet, so it can't be branched"},
		{name: "u opens the finish pane of a merged fold", merged: true, session: true, on: "child", key: "u", fold: true,
			notice: "Stop child and remove its worktree and branch arbor/child? y/n (folder "},
		{name: "u asks before anything is written", session: true, on: "child", key: "u", fold: true,
			notice: "Fold child into parent? y/n (commits its changes and writes a summary; the merge asks again)"},
		{name: "P opens the ship pane", on: "child", key: "P", fold: true,
			notice: "No summary was written (Arbor can't find the agent's session or transcript to summarize). Ship arbor/child? y/n (commits, pushes that branch, opens a pull request; e edits the message)"},
		{name: "w opens the pause pane", tmux: true, on: "child", key: "w", fold: true,
			notice: "Pause child? y/n (commits its changes; the folder and branch stay)"},
		{name: "w refuses an agent Arbor did not start in tmux", on: "child", key: "w",
			notice: "Arbor didn't start this agent in tmux, so it can't stop it to pause it"},
		{name: "b on a heading", on: "head", key: "b", notice: "Move onto an agent first"},
		{name: "u on a heading", on: "head", key: "u", notice: "Move onto an agent first"},
		{name: "P on a heading", on: "head", key: "P", notice: "Move onto an agent first"},
		{name: "w on a heading asks about the whole project (pause_project_test.go)", on: "head", key: "w"},
	} {
		t.Run(c.name, func(t *testing.T) {
			setClaudeAvailable(t, false) // what each key did then: u and P can't copy the session
			s := newFoldScene(t, c.merged, c.session, c.tmux)
			if c.on == "head" {
				s.m.agents.SetCursorKey("head:" + s.m.project.ID)
			}
			// The summary model is a fake, so whether claude is installed on
			// this machine does not decide the notice: u and P reach their
			// own check (no session or transcript to summarize) everywhere.
			s.m.tv.Factory = func(string, string, string) (llm.Provider, error) {
				return &testkit.FakeProvider{Chunks: []string{"unused"}}, nil
			}
			s.m.View()
			s.key(c.key)
			if s.m.view != common.ViewAgents || !s.m.oneShowing() {
				t.Fatalf("%s left the one screen: view %v", c.key, s.m.view)
			}
			if c.notice == "" && s.m.notice != "" || !strings.HasPrefix(s.m.notice, c.notice) {
				t.Errorf("notice %q, want it to start with %q", s.m.notice, c.notice)
			}
			if got := s.m.tv.AgentFoldOpen(); got != c.fold {
				t.Errorf("pane open %v, want %v", got, c.fold)
			}
			if c.fold && !strings.HasSuffix(s.m.notice, s.m.tv.ConfirmHint()) {
				t.Errorf("the pane's question %q is not the notice's %q", s.m.tv.ConfirmHint(), s.m.notice)
			}
			p := s.m.agents.Prompt()
			if got := s.m.agents.PromptOpen(); got != c.prompt || p.Header != c.header {
				t.Errorf("question open %v header %q, want %v %q", got, p.Header, c.prompt, c.header)
			}
			if c.fold || c.prompt {
				// the pane is drawn in the one screen's panel, the same text as before
				screen := strings.Join(strings.Fields(screenOf(s.m)), " ")
				want := c.header
				if c.fold {
					want = s.m.tv.ConfirmHint()
				}
				if first := strings.Fields(want); len(first) > 3 && !strings.Contains(screen, strings.Join(first[:3], " ")) {
					t.Errorf("the panel does not show %q:\n%s", want, screenOf(s.m))
				}
				if s.m.view != common.ViewAgents {
					t.Errorf("drawing the panel left the view at %v", s.m.view)
				}
			}
		})
	}
}

// :restart runs the restart planner from the one screen: here every agent is
// skipped, so it says why in the same words as before and stays on the one
// screen. (Its pane is drawn by the same panel code as the u, P and w panes
// above.)
func TestOneScreenRestartRefusesInItsOwnWordsWithoutLeavingTheView(t *testing.T) {
	e := ownScene(t)
	e.m.agents.SetCursorKey("claude:a0000001")
	e.m.View()
	command(e.m, "restart")
	if want := "No agent can be restarted right now (3 agents skipped, for example alpha: working right now)"; e.m.notice != want {
		t.Errorf("notice %q, want %q", e.m.notice, want)
	}
	if e.m.project.ID != e.a.ID {
		t.Errorf(":restart opened %q", e.m.project.Name)
	}
	if e.m.tv.AgentFoldOpen() || e.m.view != common.ViewAgents || !e.m.oneShowing() {
		t.Errorf("pane open %v, view %v", e.m.tv.AgentFoldOpen(), e.m.view)
	}
}
