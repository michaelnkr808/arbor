package app

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestYStartsASpecialistOnTheProgramAndModelItWasAskedFor(t *testing.T) {
	sc := requestScene(t)
	sc.desk.CodexBin = sc.bin
	m := sc.m
	r, err := m.ws.AskSpecialist(workspace.SpecialistAsk{ProjectID: sc.a.ID, Lead: "boss", Craft: "Literature", Name: "lit", Why: "we need the related work", Program: workspace.BackendCodex, Model: "gpt-5.5"}, m.oneNow())
	if err != nil {
		t.Fatal(err)
	}
	openOn(m, "request:"+r.ID)
	if screen := oneScreenText(m); !strings.Contains(screen, "on Codex · model gpt-5.5") {
		t.Errorf("the request's line does not name the program:\n%s", screen)
	}
	settleInbox(m, pressCmd(m, "y"))
	if !strings.HasPrefix(m.notice, "Started lit as a specialist") {
		t.Fatalf("notice %q", m.notice)
	}
	calls := sc.tmuxCallsNamed(t, "new-session")
	if len(calls) != 1 {
		t.Fatalf("new-session calls = %v", calls)
	}
	args := strings.Join(calls[0], " ")
	for _, want := range []string{"-m gpt-5.5", "--sandbox workspace-write"} {
		if !strings.Contains(args, want) {
			t.Errorf("tmux args lack %q:\n%s", want, args)
		}
	}
	for _, bad := range []string{"--permission-mode", "--model opus"} {
		if strings.Contains(args, bad) {
			t.Errorf("tmux args have %q:\n%s", bad, args)
		}
	}
}

func TestAClaudeIdentityStartsOnCodexWithItsCodexLine(t *testing.T) {
	e := codexRoleEnv(t)
	e.writeRole(t, "lit.md", "---\nname: Lit\nkind: agent\nbackend: claudecode\nmodel: opus\neffort: high\npermission: plan\nmodel.codex: gpt-5.5\neffort.codex: xhigh\n---\nYou read papers.\n")
	got, problem := e.m.resolveAgentStartOn("Lit", workspace.BackendCodex)
	if problem != "" {
		t.Fatal(problem)
	}
	if got.Program != tmuxdesk.ProgramCodex || got.Model != "gpt-5.5" || got.Effort != "xhigh" || got.Permission != "" || got.Sandbox != "workspace-write" || got.PromptFile != e.ws.RolePath(".prompts/lit.md") || len(got.Args) != 0 {
		t.Errorf("options %+v", got)
	}
	own, problem := e.m.resolveAgentStart("Lit")
	if problem != "" || own.Program != "" || own.Model != "opus" || own.Permission != "plan" {
		t.Errorf("own program: %q %+v", problem, own)
	}
}

func TestACodexIdentityStartsOnClaudeCodeWithoutItsCodexModel(t *testing.T) {
	e := codexRoleEnv(t)
	e.writeRole(t, "cx.md", "---\nname: Cx\nkind: agent\nbackend: codex\nmodel: gpt-5.5\neffort: low\nmodel.claudecode: sonnet\n---\nYou are Cx.\n")
	got, problem := e.m.resolveAgentStartOn("Cx", workspace.BackendClaudeCode)
	if problem != "" {
		t.Fatal(problem)
	}
	if got.Program != "" || got.Model != "sonnet" || got.Effort != "" || got.Sandbox != "" || len(got.Args) != 0 || got.PromptFile == "" || got.ExtraEnv["ARBOR_LEAD_PROMPT"] == "" {
		t.Errorf("options %+v", got)
	}
}

func TestAnIdentityWhosePermissionIsClaudesOnlyStillStartsOnOpenCode(t *testing.T) {
	e := codexRoleEnv(t)
	e.writeRole(t, "lit.md", "---\nname: Lit\nkind: agent\nbackend: claudecode\neffort: high\npermission: plan\nskip_permissions: true\nmodel.opencode: opencode/big-pickle\n---\nYou read papers.\n")
	got, problem := e.m.checkAgentStartOn("Lit", workspace.BackendOpenCode)
	if problem != "" || got.Program != tmuxdesk.ProgramOpenCode || got.Model != "opencode/big-pickle" || got.SkipPermissions || got.Permission != "" {
		t.Errorf("problem %q options %+v", problem, got)
	}
}

func TestAnIdentityOfAnyProgramIsRefusedUntilAProgramIsPicked(t *testing.T) {
	e := codexRoleEnv(t)
	e.writeRole(t, "any.md", "---\nname: Anyone\nkind: agent\nbackend: any\nmodel.codex: gpt-5.5\n---\nYou help.\n")
	if _, problem := e.m.resolveAgentStart("Anyone"); !strings.Contains(problem, "runs on any program and none was picked") {
		t.Errorf("no program picked: %q, want a refusal", problem)
	}
	if _, problem := e.m.checkAgentStart("Anyone"); !strings.Contains(problem, "runs on any program and none was picked") {
		t.Errorf("dry run with no program picked: %q, want a refusal", problem)
	}
	got, problem := e.m.resolveAgentStartOn("Anyone", workspace.BackendCodex)
	if problem != "" || got.Program != tmuxdesk.ProgramCodex || got.Model != "gpt-5.5" {
		t.Errorf("codex: %q %+v", problem, got)
	}
}

func TestAnIdentityStillRefusesWhatItsOwnProgramRefuses(t *testing.T) {
	e := codexRoleEnv(t)
	e.writeRole(t, "cx.md", "---\nname: Cx\nkind: agent\nbackend: codex\npermission: plan\n---\nYou are Cx.\n")
	if _, problem := e.m.resolveAgentStart("Cx"); !strings.Contains(problem, "permission is a Claude Code setting") {
		t.Errorf("own program: %q", problem)
	}
	if _, problem := e.m.resolveAgentStartOn("Cx", workspace.BackendClaudeCode); problem != "" {
		t.Errorf("on Claude Code: %q", problem)
	}
}
