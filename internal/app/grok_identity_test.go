package app

import (
	"reflect"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func TestAGrokRoleResolvesToGrokBuildWithItsPromptFile(t *testing.T) {
	e, _ := roleEnv(t)
	e.writeRole(t, "gx.md", "---\nname: Gx\nkind: agent\nbackend: grok\nskip_permissions: true\n---\nYou are Gx.\n")
	got, problem := e.m.resolveAgentStart("Gx")
	if problem != "" {
		t.Fatal(problem)
	}
	want := tmuxdesk.StartOptions{Program: "grok", SkipPermissions: true, PromptFile: e.ws.RolePath(".prompts/gx.md")}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("\n got %+v\nwant %+v", got, want)
	}
}

func TestAGrokRoleTakesAModelAndRefusesAPermission(t *testing.T) {
	for line, want := range map[string]string{"model: grok-4": "", "effort: ultra": "ultra is not one of Grok Build's levels", "model: has space": "not a model name", "permission: plan": "a Grok Build identity takes no permission line"} {
		e, _ := roleEnv(t)
		e.writeRole(t, "gx.md", "---\nname: Gx\nkind: agent\nbackend: grok\n"+line+"\n---\nYou are Gx.\n")
		opts, problem := e.m.resolveAgentStart("Gx")
		if want == "" && (problem != "" || opts.Model != "grok-4") || !strings.Contains(problem, want) {
			t.Errorf("%s: model %q problem %q", line, opts.Model, problem)
		}
	}
}

func TestAGrokRoleIsOnlyAnAgent(t *testing.T) {
	for _, kind := range []string{"headless", "review"} {
		e, _ := roleEnv(t)
		e.writeRole(t, "gx.md", "---\nname: Gx\nkind: "+kind+"\nbackend: grok\n---\nYou are Gx.\n")
		if _, problem := e.m.resolveAgentStart("Gx"); !strings.Contains(problem, "was not found") {
			t.Errorf("%s: %q", kind, problem)
		}
		_, problems, err := e.ws.LoadRoles()
		found := false
		for _, p := range problems {
			found = found || p.File == "gx.md" && strings.Contains(p.Reason, "only runs agents")
		}
		if err != nil || !found {
			t.Errorf("%s: problems %v err %v", kind, problems, err)
		}
	}
}
