package workspace

import (
	"errors"
	"os"
	"strings"
	"testing"
)

const leadText = "---\nname: Lead\nkind: agent\nbackend: claudecode\nprompt_file: ~/p.md\n---\n"

func TestVariantOfIsParsedAndAVariantOfAVariantPointsAtItsSource(t *testing.T) {
	w := newWS(t)
	writeRole(t, w, "lead.md", leadText)
	if err := w.CreateRoleVariant("lead.md", "a.md", "Alpha"); err != nil {
		t.Fatal(err)
	}
	if err := w.CreateRoleVariant("a.md", "b.md", "Beta"); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(w.RolePath("b.md"))
	if got := string(data); strings.Count(got, "variant_of:") != 1 || !strings.Contains(got, "variant_of: Alpha\n") {
		t.Errorf("variant of a variant:\n%s", got)
	}
	roles, problems, _ := w.LoadRoles()
	if len(problems) != 0 {
		t.Fatal(problems)
	}
	if b, _ := FindRole(roles, "Beta"); b.VariantOf != "Alpha" {
		t.Errorf("VariantOf = %q", b.VariantOf)
	}
}

func arrangedNames(roles []Role) []string {
	var out []string
	for _, s := range ArrangeRoles(roles) {
		out = append(out, strings.Repeat(">", s.Depth)+roles[s.Index].Name)
	}
	return out
}

func TestArrangeRolesNestsVariantsAndListsAMissingParentOnItsOwn(t *testing.T) {
	roles := []Role{
		{Name: "Aaa", Kind: RoleAgent, VariantOf: "Lead"},
		{Name: "Lead", Kind: RoleAgent},
		{Name: "Orphan", Kind: RoleAgent, VariantOf: "Nobody"},
		{Name: "Zed", Kind: RoleAgent, VariantOf: "aaa"},
		{Name: "Loop1", Kind: RoleAgent, VariantOf: "Loop2"},
		{Name: "Loop2", Kind: RoleAgent, VariantOf: "Loop1"},
	}
	got := strings.Join(arrangedNames(roles), ",")
	want := "Lead,>Aaa,>>Zed,Orphan,Loop1,>Loop2"
	if got != want {
		t.Errorf("order = %s, want %s", got, want)
	}
}

func TestArrangeRolesRecognisesAnOldVariantByItsSharedPromptFile(t *testing.T) {
	roles := []Role{
		{Name: "Lead", Kind: RoleAgent, PromptFile: "/p.md"},
		{Name: "Old", Kind: RoleAgent, PromptFile: "/p.md", Prompt: "extra"},
		{Name: "Other", Kind: RoleAgent, PromptFile: "/q.md", Prompt: "extra"},
	}
	if got := strings.Join(arrangedNames(roles), ","); got != "Lead,>Old,Other" {
		t.Errorf("order = %s", got)
	}
	// Two possible bases: not clear, so the role stays on its own.
	roles = append(roles, Role{Name: "Lead2", Kind: RoleAgent, PromptFile: "/p.md"})
	if got := strings.Join(arrangedNames(roles), ","); got != "Lead,Old,Other,Lead2" {
		t.Errorf("two bases: order = %s", got)
	}
}

func TestRenameRoleMovesTheFileAndFollowsVariants(t *testing.T) {
	w := newWS(t)
	writeRole(t, w, "lead.md", leadText)
	if err := w.CreateRoleVariant("lead.md", "alpha.md", "Alpha"); err != nil {
		t.Fatal(err)
	}
	if err := w.writePromptCopy(w.RolePromptCopy("lead.md"), "copy\n"); err != nil {
		t.Fatal(err)
	}
	if err := w.RenameRole("lead.md", "boss.md", "Boss"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(w.RolePath("lead.md")); !os.IsNotExist(err) {
		t.Error("the old file is still there")
	}
	if _, err := os.Stat(w.RolePromptCopy("lead.md")); !os.IsNotExist(err) {
		t.Error("the old prompt copy is still there")
	}
	if got := readFile(t, w.RolePath("boss.md")); got != strings.Replace(leadText, "name: Lead", "name: Boss", 1) {
		t.Errorf("boss.md =\n%s", got)
	}
	if got := readFile(t, w.RolePath("alpha.md")); !strings.Contains(got, "variant_of: Boss\n") {
		t.Errorf("variant =\n%s", got)
	}
	roles, problems, _ := w.LoadRoles()
	if len(problems) != 0 || len(roles) != 2 {
		t.Errorf("roles %+v problems %+v", roles, problems)
	}
}

func TestRenameRoleRefusesATakenOrEmptyNameOrFile(t *testing.T) {
	w := newWS(t)
	writeRole(t, w, "lead.md", leadText)
	writeRole(t, w, "other.md", "---\nname: Other\nkind: agent\nbackend: claudecode\n---\n")
	if err := w.RenameRole("lead.md", "x.md", "OTHER"); !errors.Is(err, ErrRoleNameTaken) {
		t.Errorf("taken: %v", err)
	}
	if err := w.RenameRole("lead.md", "x.md", "  "); err == nil {
		t.Error("empty name accepted")
	}
	if err := w.RenameRole("lead.md", "other.md", "Fresh"); !errors.Is(err, ErrRoleExists) {
		t.Errorf("file taken: %v", err)
	}
	if got := readFile(t, w.RolePath("lead.md")); got != leadText {
		t.Errorf("a refused rename changed the file:\n%s", got)
	}
	// Changing only the case keeps the file and is allowed.
	if err := w.RenameRole("lead.md", "lead.md", "LEAD"); err != nil {
		t.Errorf("case change: %v", err)
	}
}

func TestARenamedBuiltInIsNotWrittenAgain(t *testing.T) {
	w := newWS(t)
	if _, err := w.WriteRoleExamples(""); err != nil {
		t.Fatal(err)
	}
	if err := w.RenameRole("worker.md", "grunt.md", "Grunt"); err != nil {
		t.Fatal(err)
	}
	wrote, err := w.WriteRoleExamples("")
	if err != nil || wrote {
		t.Fatalf("wrote %v err %v", wrote, err)
	}
	if _, err := os.Stat(w.RolePath("worker.md")); !os.IsNotExist(err) {
		t.Error("worker.md came back")
	}
}
