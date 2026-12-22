package app

import (
	"github.com/michaelnkr808/arbor/internal/agentsview"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// These tests cover how a role becomes tmux start options (resolveAgentStart),
// the refusals, and the order of the c picker. tmux and claude are the fakes of newDeskEnv.

// writeRole saves a role file in the test workspace.
func (d *deskEnv) writeRole(t *testing.T, file, text string) {
	t.Helper()
	if err := os.MkdirAll(d.ws.RolesDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(d.ws.RolePath(file), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// leadPrompt writes the lead prompt file in the pretend home and returns its path.
func (d *deskEnv) leadPrompt(t *testing.T) string {
	t.Helper()
	path := filepath.Join(d.userHome, ".claude", "lead-prompt.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("be a lead"), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// roleEnv is a desk environment with the built-in roles written.
func roleEnv(t *testing.T) (*deskEnv, string) {
	t.Helper()
	e := newDeskEnv(t)
	prompt := e.leadPrompt(t)
	if _, err := e.ws.WriteRoleExamples("~/.claude/lead-prompt.md"); err != nil {
		t.Fatal(err)
	}
	return e, prompt
}

func TestTheLeadRoleGetsItsPrompt(t *testing.T) {
	e, prompt := roleEnv(t)
	got, problem := e.m.resolveAgentStart("Lead")
	want := tmuxdesk.StartOptions{PromptFile: prompt, ExtraEnv: map[string]string{"ARBOR_LEAD_PROMPT": prompt}}
	if problem != "" || !reflect.DeepEqual(got, want) {
		t.Errorf("problem %q\n got %+v\nwant %+v", problem, got, want)
	}
}

func TestRoleSuppliesModelEffortPermissionSkipAndPrompt(t *testing.T) {
	e := newDeskEnv(t)
	e.writeRole(t, "full.md", "---\nname: Full\nkind: agent\nbackend: claudecode\nmodel: opus\neffort: high\npermission: plan\nskip_permissions: true\n---\nYou are the full role.\n")
	got, problem := e.m.resolveAgentStart("full") // the name is matched ignoring case
	if problem != "" {
		t.Fatal(problem)
	}
	promptCopy := e.ws.RolePath(".prompts/full.md")
	want := tmuxdesk.StartOptions{
		Model: "opus", Permission: "plan", SkipPermissions: true,
		Args: []string{"--effort", "high"}, PromptFile: promptCopy,
		ExtraEnv: map[string]string{"ARBOR_LEAD_PROMPT": promptCopy},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("\n got %+v\nwant %+v", got, want)
	}
	// A prompt that is the role's body is passed as a file holding just the body.
	if data, _ := os.ReadFile(promptCopy); strings.TrimSpace(string(data)) != "You are the full role." {
		t.Errorf("prompt copy = %q", data)
	}
}

func TestResolutionRefusals(t *testing.T) {
	e, _ := roleEnv(t)
	e.writeRole(t, "codex-agent.md", "---\nname: Codex agent\nkind: agent\nbackend: codex\n---\n")
	e.writeRole(t, "broken.md", "---\nkind: review\n---\n")
	e.writeRole(t, "headless-codex.md", "---\nname: Headless codex\nkind: headless\nbackend: codex\n---\n")
	cases := []struct{ role, want string }{
		{"Headless codex", "is a headless Codex identity, not an agent"},
		{"Reviewer", "is a review identity, not an agent"},
		{"Nobody", "The identity Nobody was not found"},
	}
	for _, c := range cases {
		_, problem := e.m.resolveAgentStart(c.role)
		if !strings.Contains(problem, c.want) {
			t.Errorf("role %q: problem %q, want it to contain %q", c.role, problem, c.want)
		}
	}
	// A role file that can't load is mentioned when the role is missing.
	_, problem := e.m.resolveAgentStart("Nobody")
	if !strings.Contains(problem, "1 identity file(s) can't be used") {
		t.Errorf("problem = %q", problem)
	}
}

func TestPickerListsTheShapingLinesAndTheIdentityPopupHasTheRoles(t *testing.T) {
	e, _ := roleEnv(t)
	e.writeRole(t, "codex-agent.md", "---\nname: Codex agent\nkind: agent\nbackend: codex\n---\n")
	pressC(e.m)
	// The full list is the lines that shape the default row.
	want := []string{
		"Claude Code · sonnet · new worktree", "Identity: none", "Program: Claude Code", "Model: sonnet", "Effort: default", "Permissions: ask", "Command",
	}
	if got := pickerLabels(e.m); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("picker = %v\nwant     %v", got, want)
	}
	// The Identity pop-up has "none", then the agent roles
	// and the Claude Code headless ones (Worker), but not
	// Reviewer or Fold, in file order, and "New identity…" last. A role whose
	// backend can't run agents is dim and says so.
	pickerLine(t, e.m, "Identity")
	press(e.m, "enter")
	wantRoles := []string{"none (plain Claude Code)", "Codex agent", "Lead", "Worker", "New identity…"}
	if got := menuNames(t, e.m); strings.Join(got, "|") != strings.Join(wantRoles, "|") {
		t.Errorf("identity pop-up = %v\nwant           %v", got, wantRoles)
	}
	for _, c := range menuView(e.m).Choices {
		name := strings.TrimLeft(c.Name, " └")
		if name == "Lead" && (c.Dim || strings.Contains(c.Detail, "can't")) {
			t.Errorf("Lead: dim %v, detail %q", c.Dim, c.Detail)
		}
	}
}

func TestStartingARoleThroughThePickerPassesItsPromptAndEffort(t *testing.T) {
	e, prompt := roleEnv(t)
	e.writeRole(t, "careful.md", "---\nname: Careful\nkind: agent\nbackend: claudecode\neffort: high\nprompt_file: ~/.claude/lead-prompt.md\n---\n")
	pickAgent(t, e.m, "Start Careful")
	started := only[agentsview.AgentStartedMsg](t, nameAndStart(t, e.m, "careful-one"))
	if started.Err != nil {
		t.Fatal(started.Err)
	}
	calls := e.tmuxCallsNamed(t, "new-session")
	if len(calls) != 1 {
		t.Fatalf("new-session calls = %v", calls)
	}
	args := strings.Join(calls[0], " ")
	for _, want := range []string{"ARBOR_LEAD_PROMPT=" + prompt, "--append-system-prompt-file " + prompt, "--effort high"} {
		if !strings.Contains(args, want) {
			t.Errorf("tmux args lack %q:\n%s", want, args)
		}
	}
}

func TestACodexRoleWithoutCodexOnPathRefusesAndStartsNothing(t *testing.T) {
	e, _ := roleEnv(t)
	e.desk.CodexBin = "/no/such/codex"
	e.writeRole(t, "codex-agent.md", "---\nname: Codex agent\nkind: agent\nbackend: codex\n---\n")
	pressC(e.m)
	openMore(e.m)
	// The Identity pop-up shows the role dim, can't pick it, and says why.
	note := menuPick(t, e.m, "Identity", "Codex agent")
	if !strings.Contains(note, "Codex wasn't found on PATH") {
		t.Errorf("note = %q", note)
	}
	if menuView(e.m) == nil || e.m.claudePromptOpen() {
		t.Error("the pop-up closed, or the name question opened, for a role that can't start")
	}
	press(e.m, "esc") // back to the picker, nothing changed
	if e.m.agents.PickerView().Choices[1].Name != "Identity: none" {
		t.Errorf("the identity changed: %q", e.m.agents.PickerView().Choices[1].Name)
	}
	if len(e.tmuxCallsNamed(t, "new-session")) != 0 {
		t.Error("tmux was asked to start a Codex agent")
	}
}

// ---- review fixes ----

func TestSkipTagComesFromTheResolvedOptions(t *testing.T) {
	e := newDeskEnv(t)
	e.writeRole(t, "skipper.md", "---\nname: Skipper\nkind: agent\nbackend: claudecode\nskip_permissions: true\n---\nA real prompt.\n")
	e.writeRole(t, "careful.md", "---\nname: Careful\nkind: agent\nbackend: claudecode\nskip_permissions: false\n---\nA real prompt.\n")
	pressC(e.m)
	openMore(e.m)
	// A role that skips gives the default row the tag once it is the identity;
	// a role that does not, or no role, does not.
	want := map[string]bool{"Skipper": true, "Careful": false}
	for name, skip := range want {
		if note := menuPick(t, e.m, "Identity", name); note != "" {
			t.Fatalf("%s can't be picked: %s", name, note)
		}
		if first := e.m.agents.PickerView().Choices[0]; first.Skip != skip {
			t.Errorf("%s: default row %q has Skip = %v, want %v", name, first.Name, first.Skip, skip)
		}
	}
	// The plain default row has no tag.
	if note := menuPick(t, e.m, "Identity", "none (plain Claude Code)"); note != "" {
		t.Fatalf("none can't be picked: %s", note)
	}
	if first := e.m.agents.PickerView().Choices[0]; first.Skip {
		t.Error("the plain default row has the skip tag")
	}
	if note := menuPick(t, e.m, "Identity", "Skipper"); note != "" {
		t.Fatalf("Skipper can't be picked: %s", note)
	}
	if first := e.m.agents.PickerView().Choices[0]; first.Name != "Skipper · sonnet · new worktree" || !first.Skip {
		t.Errorf("default row = %q skip %v", first.Name, first.Skip)
	}
}

func TestMissingRolePromptFileIsAStartTimeRefusal(t *testing.T) {
	e := newDeskEnv(t)
	// No lead prompt file in the pretend home.
	if _, err := e.ws.WriteRoleExamples("~/.claude/lead-prompt.md"); err != nil {
		t.Fatal(err)
	}
	roles, problems, _ := e.ws.LoadRoles()
	if len(problems) != 0 || len(roles) != 4 {
		t.Fatalf("the Lead role should still load: roles %d problems %v", len(roles), problems)
	}
	_, problem := e.m.resolveAgentStart("Lead")
	if !strings.Contains(problem, "Lead identity's prompt file ~/.claude/lead-prompt.md was not found") {
		t.Errorf("problem = %q", problem)
	}
}

func TestBodyPromptCopyIsWrittenOnlyWhenUsed(t *testing.T) {
	e := newDeskEnv(t)
	e.writeRole(t, "body.md", "---\nname: Body\nkind: agent\nbackend: claudecode\n---\nThe body prompt.\n")
	copyPath := e.ws.RolePromptCopy("body.md")
	exists := func() bool { _, err := os.Stat(copyPath); return err == nil }

	// The picker (a dry run) writes nothing.
	pressC(e.m)
	if exists() {
		t.Fatal("opening the picker wrote the prompt copy")
	}
	// Asking for the name still checks, but writes nothing.
	openMore(e.m)
	if note := menuPick(t, e.m, "Identity", "Body"); note != "" {
		t.Fatalf("Body can't be picked: %s", note)
	}
	e.m.agents.Inner().Picker.Cursor = 0
	press(e.m, "enter")
	if exists() {
		t.Fatal("the pre-name check wrote the prompt copy")
	}
	// Starting for real writes it.
	if _, problem := e.m.resolveAgentStart("Body"); problem != "" || !exists() {
		t.Fatalf("starting did not write the copy (problem %q)", problem)
	}
}

func TestAnUneditedAgentTemplateIsRefused(t *testing.T) {
	e := newDeskEnv(t)
	e.writeRole(t, "fresh.md", workspace.RoleTemplate("Fresh", workspace.RoleAgent))
	_, problem := e.m.resolveAgentStart("Fresh")
	if !strings.Contains(problem, "edit the identity's prompt first") {
		t.Errorf("problem = %q", problem)
	}
}

func TestAHeadlessTemplateTurnedIntoAnAgentIsRefusedToo(t *testing.T) {
	e := newDeskEnv(t)
	// The headless template, with kind changed to agent in the Identities form.
	e.writeRole(t, "fresh.md", workspace.RoleTemplate("Fresh", workspace.RoleHeadless))
	if _, err := e.ws.SetRoleField("fresh.md", "kind", "agent"); err != nil {
		t.Fatal(err)
	}
	_, problem := e.m.resolveAgentStart("Fresh")
	if !strings.Contains(problem, "edit the identity's prompt first") {
		t.Errorf("problem = %q", problem)
	}
}

func TestStartupNoticeForRoleProblems(t *testing.T) {
	e := newDeskEnv(t)
	e.writeRole(t, "broken.md", "junk")
	e.m.CheckRoles()
	if !strings.Contains(e.m.startNotice, "1 identity file(s) can't be used") {
		t.Errorf("startNotice = %q", e.m.startNotice)
	}
}

// A headless Claude Code role (Worker) starts as a normal interactive agent
// with its model, effort, permission mode and prompt; Fold and review roles
// are not offered.
func TestAHeadlessClaudeCodeRoleStartsAsAnInteractiveAgent(t *testing.T) {
	e, _ := roleEnv(t)
	got, problem := e.m.resolveAgentStart("Worker")
	if problem != "" {
		t.Fatalf("Worker can't start: %s", problem)
	}
	if got.Model != "sonnet" || got.PromptFile == "" {
		t.Errorf("Worker options = %+v", got)
	}
	pressC(e.m)
	openMore(e.m)
	pickerLine(t, e.m, "Identity")
	press(e.m, "enter")
	names := menuNames(t, e.m)
	for _, n := range names {
		if s := strings.TrimLeft(n, " ▸▾└"); s == "Fold" || s == "Reviewer" {
			t.Errorf("%s is listed in the identity pop-up: %v", s, names)
		}
	}
	if !slices.Contains(names, "  Worker") && !slices.Contains(names, "Worker") {
		t.Errorf("Worker is not listed: %v", names)
	}
}
