package agentsview

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestACodexSpecialistGetsTheProjectLinesInItsFirstMessage(t *testing.T) {
	r := newBranchRig(t, tree.RuntimeClaude)
	ws := r.h.ws
	if err := ws.SetProjectLead(r.alpha.ID, "plan"); err != nil {
		t.Fatal(err)
	}
	opts := tmuxdesk.StartOptions{Program: tmuxdesk.ProgramCodex, Name: "cx", Dir: r.alpha.Path}
	msg, ok := r.s.startAgentAs(opts, r.alpha.ID, "You are Cx.", false, "Cx", true)().(AgentStartedMsg)
	if !ok || msg.Err != nil {
		t.Fatalf("message %+v", msg)
	}
	first := msg.FirstMessage
	if !strings.HasPrefix(first, "You are Cx. ") || !strings.Contains(first, "You are a specialist in") || !strings.Contains(first, ws.TeamPath(r.alpha.ID)) || strings.Contains(first, "\n") {
		t.Errorf("first message %q", first)
	}
	if got := r.opts[len(r.opts)-1]; got.PromptFile != "" || len(got.Args) != 0 {
		t.Errorf("a Codex start was handed %q and %q", got.PromptFile, got.Args)
	}
	plain := tmuxdesk.StartOptions{Program: tmuxdesk.ProgramCodex, Name: "cy", Dir: r.alpha.Path}
	if msg, _ := r.s.startAgentAs(plain, r.alpha.ID, "", false, "", false)().(AgentStartedMsg); !strings.Contains(msg.FirstMessage, ws.BriefPath(r.alpha.ID)) {
		t.Errorf("a Codex start with no identity is to be told its project's brief, got %q", msg.FirstMessage)
	}
}

func TestACodexStartNearTheLimitSaysItsProjectLinesWereCut(t *testing.T) {
	r := newBranchRig(t, tree.RuntimeClaude)
	ws := r.h.ws
	if err := ws.SetProjectLead(r.alpha.ID, "plan"); err != nil {
		t.Fatal(err)
	}
	identity := "You are Cx. " + strings.Repeat("a", tmuxdesk.MaxSendBytes-200)
	opts := tmuxdesk.StartOptions{Program: tmuxdesk.ProgramCodex, Name: "cx", Dir: r.alpha.Path}
	msg, _ := r.s.startAgentAs(opts, r.alpha.ID, identity, false, "Cx", false)().(AgentStartedMsg)
	if msg.LinesCut != cutLines || !strings.HasPrefix(msg.FirstMessage, identity+" ") || len(msg.FirstMessage) > tmuxdesk.MaxSendBytes {
		t.Errorf("cut %q, first message of %d bytes", msg.LinesCut, len(msg.FirstMessage))
	}
	r.s.HandleAgentStarted(msg)
	r.s.HandlePromptSent(PromptSentMsg{Name: msg.Name, Cut: msg.PromptCut, LinesCut: msg.LinesCut})
	if want := "Sent the identity prompt to cx as its first message, but the end of its project lines did not fit"; r.h.notice != want {
		t.Errorf("bottom line %q, want %q", r.h.notice, want)
	}
	r.s.HandlePromptSent(PromptSentMsg{Name: "cx", Cut: true, LinesCut: cutRulesAndLines})
	if want := fmt.Sprintf("Sent the identity prompt to cx as its first message (cut at %d characters), without its %s", tmuxdesk.MaxSendBytes, cutRulesAndLines); r.h.notice != want {
		t.Errorf("bottom line %q, want %q", r.h.notice, want)
	}
	r.s.HandlePromptSent(PromptSentMsg{Name: "cx"})
	if want := "Sent the identity prompt to cx as its first message"; r.h.notice != want {
		t.Errorf("bottom line %q, want %q", r.h.notice, want)
	}
}

func TestCodexFreshStartTypesItsProjectLinesAndSaysWhatWasCut(t *testing.T) {
	r := newBranchRig(t, tree.RuntimeClaude)
	ws := r.h.ws
	if err := ws.SetProjectLead(r.alpha.ID, "boss"); err != nil {
		t.Fatal(err)
	}
	var typed []string
	r.s.SetCodexPromptTyper(func(_ context.Context, _, text string) error {
		typed = append(typed, text)
		return nil
	})
	prompt := filepath.Join(t.TempDir(), "cx.md")
	write := func(text string) {
		if err := os.WriteFile(prompt, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("You are Cx.\n")
	r.h.resolved = tmuxdesk.StartOptions{Program: tmuxdesk.ProgramCodex, PromptFile: prompt}
	r.s.roles.mu.Lock()
	r.s.roles.by = map[string]roleRecord{"cx": {Role: "Cx", Project: r.alpha.ID}}
	r.s.roles.mu.Unlock()
	ctx := context.Background()

	out, err := r.s.StartCodexFresh(ctx, r.alpha.Path, "cx", false, "", "")
	if err != nil || len(typed) != 1 {
		t.Fatalf("start %v, typed %q", err, typed)
	}
	if !strings.HasPrefix(typed[0], "You are Cx. ") || !strings.Contains(typed[0], ws.BriefPath(r.alpha.ID)) || !out.Prompted || out.Greeted || out.PromptCut || out.LinesCut != "" {
		t.Errorf("typed %q, out %+v", typed[0], out)
	}

	typed = nil
	out, err = r.s.StartCodexFresh(ctx, r.alpha.Path, "plain", false, "", "")
	if err != nil || len(typed) != 1 || !strings.Contains(typed[0], ws.BriefPath(r.alpha.ID)) || out.Prompted || out.PromptCut || out.LinesCut != "" {
		t.Errorf("a Codex agent with no identity and no greeting: err %v, typed %q, out %+v", err, typed, out)
	}

	typed = nil
	greet := "Read your brief."
	out, err = r.s.StartCodexFresh(ctx, r.alpha.Path, "boss", false, "", greet)
	if err != nil || len(typed) != 1 {
		t.Fatalf("lead start %v, typed %q", err, typed)
	}
	if !strings.HasPrefix(typed[0], "You are this project's lead") || !strings.HasSuffix(typed[0], " "+greet) || out.Prompted || !out.Greeted || out.PromptCut || out.LinesCut != "" {
		t.Errorf("lead typed %q, out %+v", typed[0], out)
	}

	typed = nil
	identity := "You are Cx. " + strings.Repeat("a", tmuxdesk.MaxSendBytes-200)
	write(identity)
	out, err = r.s.StartCodexFresh(ctx, r.alpha.Path, "cx", false, "", greet)
	if err != nil || len(typed) != 1 {
		t.Fatalf("long start %v, typed %q", err, typed)
	}
	if !strings.HasPrefix(typed[0], identity+" ") || !strings.HasSuffix(typed[0], " "+greet) || len(typed[0]) > tmuxdesk.MaxSendBytes || out.PromptCut || out.LinesCut != cutLines {
		t.Errorf("long: %d bytes, out %+v", len(typed[0]), out)
	}
	if got, want := FirstMessageCut(out.PromptCut, out.LinesCut), "the end of its project lines did not fit"; got != want {
		t.Errorf("cut words %q, want %q", got, want)
	}
}

func TestACodexIdentityInANewWorktreeGetsTheProjectLinesInItsFirstMessage(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "codex"), []byte("#!/bin/sh\nexit 3\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+"/usr/bin"+string(os.PathListSeparator)+"/bin")
	r := newBranchRig(t, tree.RuntimeClaude)
	ws := r.h.ws
	if err := ws.SetProjectLead(r.alpha.ID, "plan"); err != nil {
		t.Fatal(err)
	}
	prompt := filepath.Join(t.TempDir(), "cx.md")
	if err := os.WriteFile(prompt, []byte("You are Cx.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r.h.resolved = tmuxdesk.StartOptions{Program: tmuxdesk.ProgramCodex, PromptFile: prompt}
	c := AgentChoice{Kind: choiceRole, Role: workspace.Role{Name: "Cx", Kind: workspace.RoleAgent, Backend: workspace.BackendCodex}, Target: startTarget{Id: r.alpha.ID, Name: r.alpha.Name, Dir: r.alpha.Path}}
	cmd := r.s.startAgentInWorktree(&wherePlan{Choice: c, Name: "cx", Base: "main"})
	if cmd == nil {
		t.Fatalf("no start: %q", r.h.notice)
	}
	msg, ok := cmd().(AgentStartedMsg)
	if !ok || msg.Err != nil {
		t.Fatalf("message %+v", msg)
	}
	if !strings.HasPrefix(msg.FirstMessage, "You are Cx. ") || !strings.Contains(msg.FirstMessage, ws.BriefPath(r.alpha.ID)) {
		t.Errorf("first message %q", msg.FirstMessage)
	}
}

func TestACodexLeadsFirstMessageAfterACloseCarriesItsLinesWithoutAnIdentity(t *testing.T) {
	r := newBranchRig(t, tree.RuntimeClaude)
	ws := r.h.ws
	if err := ws.SetProjectLead(r.alpha.ID, "boss"); err != nil {
		t.Fatal(err)
	}
	opts := tmuxdesk.StartOptions{Program: tmuxdesk.ProgramCodex, Name: "boss", Dir: r.alpha.Path}
	text, _, cut := r.s.typedBriefed(opts, "", "", false, true)
	if cut != "" || !strings.HasPrefix(text, "You are this project's lead") || !strings.Contains(text, ws.BriefPath(r.alpha.ID)) {
		t.Errorf("lead's lines %q (cut %q)", text, cut)
	}
	if text, _, _ := r.s.typedBriefed(opts, "", "", false, false); text != "" {
		t.Errorf("no first message and no greeting typed %q", text)
	}
	claude := tmuxdesk.StartOptions{Name: "boss", Dir: r.alpha.Path}
	if text, _, _ := r.s.typedBriefed(claude, "hi", "", false, true); text != "hi" {
		t.Errorf("a Claude start's first message changed to %q", text)
	}
}
