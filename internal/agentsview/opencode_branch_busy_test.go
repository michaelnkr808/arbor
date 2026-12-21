package agentsview

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func TestABusyOpenCodeAgentIsNotBranched(t *testing.T) {
	for why, want := range map[string]string{
		tmuxdesk.OpenCodeWorkingWhy: "OpenCode is working right now, so the agent is not branched; branch it once it is idle",
		tmuxdesk.OpenCodeAsksWhy:    "The agent is not branched while it is not idle at its box (" + tmuxdesk.OpenCodeAsksWhy + "); branch it once it is idle",
	} {
		r := ocBranchRig(t)
		r.s.agents.OpenCodePanes[0].NotIdle = why
		if cmd := r.s.BeginAgentBranch(r.s.host.Project(), r.parent); cmd != nil || r.s.agents.Prompt.branch != nil {
			t.Errorf("%s: a branch question opened", why)
		}
		if r.h.notice != want || len(r.opts) != 0 {
			t.Errorf("%s: notice %q starts %d", why, r.h.notice, len(r.opts))
		}
	}
}

func TestAnOpenCodeAgentThatStartsWorkingBeforeEnterIsNotBranched(t *testing.T) {
	r := ocBranchRig(t)
	r.ask(t)
	r.s.agents.OpenCodePanes[0].NotIdle = tmuxdesk.OpenCodeWorkingWhy
	r.enter(t, "try the other way")
	if len(r.opts) != 0 || !strings.Contains(r.h.notice, "working right now") {
		t.Errorf("starts %d, notice %q", len(r.opts), r.h.notice)
	}
}

func TestAnOpenCodeBranchNamesItsParentsPaneForTheIdleCheck(t *testing.T) {
	r := ocBranchRig(t)
	r.s.agents.OpenCodePanes[0].NotIdle = tmuxdesk.OpenCodeDraftWhy
	r.branch(t, "try the other way")
	if len(r.opts) != 1 || r.opts[0].Fork == nil || r.opts[0].Fork.Pane != "%2" {
		t.Fatalf("opts %+v, notice %q", r.opts, r.h.notice)
	}
}

func TestAFailedOpenCodeBranchLeavesNoComposedPrompt(t *testing.T) {
	for _, fail := range []bool{false, true} {
		r := ocBranchRig(t)
		prompt := filepath.Join(t.TempDir(), "ox.md")
		if err := os.WriteFile(prompt, []byte("You are Ox.\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(r.s.host.Workspace().RulesPath(), []byte("Keep it short.\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		r.parent.AgentRole = "Ox"
		r.h.resolved = tmuxdesk.StartOptions{Program: "opencode", PromptFile: prompt}
		var used []string
		r.s.SetBranchOps(r.g, func(_ context.Context, o tmuxdesk.StartOptions) (tmuxdesk.Started, error) {
			r.opts = append(r.opts, o)
			used = append(used, o.PromptFile)
			if fail {
				return tmuxdesk.Started{}, tmuxdesk.NothingStarted(errors.New("tmux said no"))
			}
			return tmuxdesk.Started{Name: o.Name, Pane: "%7", PID: 4242}, nil
		})
		r.branch(t, "try the other way")
		if len(r.opts) != 1 {
			t.Fatalf("fail %v: starts %d, notice %q", fail, len(r.opts), r.h.notice)
		}
		composed := r.s.host.Workspace().BriefPromptPath(r.s.host.Project().ID, r.opts[0].Name)
		if used[0] != composed {
			t.Fatalf("fail %v: prompt %q, want the composed %q", fail, used[0], composed)
		}
		_, err := os.Stat(composed)
		if fail != os.IsNotExist(err) {
			t.Errorf("fail %v: composed prompt there: %v", fail, err == nil)
		}
	}
}
