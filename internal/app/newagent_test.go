package app

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// "New identity..." is the last line of the Identity pop-up in the c picker:
// name, role from the template, editor on its prompt, then back to the picker
// with the new identity chosen. The editor is never run: the test looks at the
// command handed to it and sends the "editor closed" message.

// pickNewIdentity opens the picker and chooses New identity... in the Identity
// pop-up, which opens the name question.
func pickNewIdentity(t *testing.T, m *Model) {
	t.Helper()
	pressC(m)
	if !m.agentPickerOpen() {
		t.Fatalf("c did not open the picker; notice %q", m.notice)
	}
	openMore(m)
	if note := menuPick(t, m, "Identity", "New identity…"); note != "" {
		t.Fatalf("New identity… was refused: %s", note)
	}
}

// makeNewIdentity walks the picker up to the editor and returns the role file.
func makeNewIdentity(t *testing.T, e *deskEnv, name string) string {
	t.Helper()
	pickNewIdentity(t, e.m)
	if e.m.agents.Inner().Prompt.Stage != agentsview.StageNewAgentName {
		t.Fatalf("the name question is not open; notice %q", e.m.notice)
	}
	e.m.agents.Inner().Prompt.Input.SetValue(name)
	pressCmd(e.m, "enter")
	if e.m.agents.PromptOpen() {
		t.Fatalf("the name question stayed open; notice %q", e.m.notice)
	}
	if e.m.lastAgentEdit == nil {
		t.Fatalf("the editor was not started; notice %q", e.m.notice)
	}
	args := e.m.lastAgentEdit.Args
	return args[len(args)-1]
}

func TestMainPickerHasNoNewAgentLine(t *testing.T) {
	e := newDeskEnv(t)
	e.agentRoles(t)
	pressC(e.m)
	for _, label := range pickerLabels(e.m) {
		if strings.HasPrefix(label, "New agent") || strings.HasPrefix(label, "New identity") {
			t.Errorf("the main picker has the line %q", label)
		}
	}
}

func TestIdentityPopupEndsWithNewIdentity(t *testing.T) {
	e := newDeskEnv(t)
	e.writeRole(t, "reviewer.md", "---\nname: Reviewer\nkind: agent\nbackend: claudecode\n---\nReview.\n")
	pressC(e.m)
	openMore(e.m)
	pickerLine(t, e.m, "Identity")
	press(e.m, "enter")
	names := menuNames(t, e.m)
	if len(names) < 3 || names[len(names)-1] != "New identity…" {
		t.Fatalf("pop-up = %v, want it to end with New identity…", names)
	}
	mn := menuView(e.m)
	if got := mn.Choices[len(mn.Choices)-1].Detail; got != "make a new identity and write its prompt" {
		t.Errorf("detail = %q", got)
	}
}

func TestNewIdentityMakesAnAgentRoleAndOpensItsPromptInTheEditor(t *testing.T) {
	e := newDeskEnv(t)
	path := makeNewIdentity(t, e, "Docs Helper")
	if path != e.ws.RolePath("docs-helper.md") {
		t.Errorf("editor opened %q, want the new role file", path)
	}
	text, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if want := workspace.RoleTemplate("Docs Helper", workspace.RoleAgent); string(text) != want {
		t.Errorf("the file is not the agent template:\n%s", text)
	}
	roles, _, _ := e.ws.LoadRoles()
	if len(roles) != 1 || roles[0].Kind != workspace.RoleAgent {
		t.Errorf("roles = %+v", roles)
	}
}

func TestNewIdentityRefusesAnExistingNameAndKeepsTheQuestionOpen(t *testing.T) {
	e := newDeskEnv(t)
	makeNewIdentity(t, e, "Same Name")
	e.m.lastAgentEdit = nil
	pickNewIdentity(t, e.m)
	e.m.agents.Inner().Prompt.Input.SetValue("Same Name")
	pressCmd(e.m, "enter")
	if !strings.Contains(e.m.notice, "already exists") || !e.m.agents.PromptOpen() || e.m.lastAgentEdit != nil {
		t.Errorf("notice %q, prompt open %v", e.m.notice, e.m.agents.PromptOpen())
	}
}

func TestAfterNewIdentityThePickerComesBackWithItChosen(t *testing.T) {
	e := newDeskEnv(t)
	path := makeNewIdentity(t, e, "Fixer")
	if err := os.WriteFile(path, []byte("---\nname: Fixer\nkind: agent\nbackend: claudecode\nmodel: opus\n---\nFix the bugs I name.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	send(e.m, agentsview.NewAgentEditedMsg{})
	if !e.m.agentPickerOpen() {
		t.Fatalf("the picker did not come back; notice %q", e.m.notice)
	}
	labels := pickerLabels(e.m)
	if !slices.Contains(labels, "Identity: Fixer") || !slices.Contains(labels, "Model: opus") {
		t.Errorf("picker = %v, want Identity: Fixer and the role's model", labels)
	}
	if len(e.tmuxCallsNamed(t, "new-session")) != 0 {
		t.Error("a session started without Enter")
	}
	// Enter on the default row starts the new identity: the session name question.
	e.m.agents.Inner().Picker.Cursor = 0
	press(e.m, "enter")
	if e.m.agents.Inner().Prompt.Stage != agentsview.StageAgentName {
		t.Errorf("enter did not ask for the session name; stage %v notice %q", e.m.agents.Inner().Prompt.Stage, e.m.notice)
	}
}

func TestNewIdentityThatCannotBeReadLeavesTheIdentityAsItWas(t *testing.T) {
	e := newDeskEnv(t)
	e.writeRole(t, "reviewer.md", "---\nname: Reviewer\nkind: agent\nbackend: claudecode\n---\nReview.\n")
	pressC(e.m)
	openMore(e.m)
	if note := menuPick(t, e.m, "Identity", "Reviewer"); note != "" {
		t.Fatal(note)
	}
	if note := menuPick(t, e.m, "Identity", "New identity…"); note != "" {
		t.Fatal(note)
	}
	e.m.agents.Inner().Prompt.Input.SetValue("Broken")
	pressCmd(e.m, "enter")
	args := e.m.lastAgentEdit.Args
	if err := os.WriteFile(args[len(args)-1], []byte("no front matter at all\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	send(e.m, agentsview.NewAgentEditedMsg{})
	if !strings.Contains(e.m.notice, "broken.md") {
		t.Errorf("notice %q does not say why", e.m.notice)
	}
	if !e.m.agentPickerOpen() || !slices.Contains(pickerLabels(e.m), "Identity: Reviewer") {
		t.Errorf("identity did not stay Reviewer: picker open %v", e.m.agentPickerOpen())
	}
}

func TestNewIdentityLeftAsThePlaceholderIsRefusedOnStart(t *testing.T) {
	e := newDeskEnv(t)
	makeNewIdentity(t, e, "Lazy") // the file keeps its placeholder prompt
	send(e.m, agentsview.NewAgentEditedMsg{})
	e.m.agents.Inner().Picker.Cursor = 0
	press(e.m, "enter")
	if e.m.agents.Inner().Prompt.Stage == agentsview.StageAgentName || e.m.notice == "" {
		t.Errorf("the placeholder prompt was accepted; notice %q", e.m.notice)
	}
}
