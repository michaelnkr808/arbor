package app

import (
	"reflect"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func TestAnOpenCodeRoleResolvesToOpenCodeWithItsPromptFileAndModel(t *testing.T) {
	e, _ := roleEnv(t)
	e.writeRole(t, "ox.md", "---\nname: Ox\nkind: agent\nbackend: opencode\nmodel: opencode/big-pickle\n---\nYou are Ox.\n")
	got, problem := e.m.resolveAgentStart("Ox")
	if problem != "" {
		t.Fatal(problem)
	}
	want := tmuxdesk.StartOptions{Program: "opencode", Model: "opencode/big-pickle", PromptFile: e.ws.RolePath(".prompts/ox.md")}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("\n got %+v\nwant %+v", got, want)
	}
}

func TestAnOpenCodeRoleWithNoModelStartsOnOpenCodesOwn(t *testing.T) {
	e, _ := roleEnv(t)
	e.writeRole(t, "ox.md", "---\nname: Ox\nkind: agent\nbackend: opencode\n---\nYou are Ox.\n")
	got, problem := e.m.resolveAgentStart("Ox")
	if problem != "" || got.Program != "opencode" || got.Model != "" || got.PromptFile == "" || len(got.ExtraEnv) != 0 || got.SkipPermissions {
		t.Errorf("%+v %q", got, problem)
	}
}

func TestAnOpenCodeRoleRefusesWhatOpenCodeCantHonour(t *testing.T) {
	for line, want := range map[string]string{
		"effort: high":           "takes no effort, permission or skip_permissions line",
		"permission: plan":       "takes no effort, permission or skip_permissions line",
		"skip_permissions: true": "takes no effort, permission or skip_permissions line",
		"model: big-pickle":      "Ox: ",
	} {
		e, _ := roleEnv(t)
		e.writeRole(t, "ox.md", "---\nname: Ox\nkind: agent\nbackend: opencode\n"+line+"\n---\nYou are Ox.\n")
		if _, problem := e.m.resolveAgentStart("Ox"); !strings.Contains(problem, want) {
			t.Errorf("%s: %q", line, problem)
		}
	}
}

func TestAnOpenCodeRoleIsOnlyAnAgent(t *testing.T) {
	for _, kind := range []string{"headless", "review"} {
		e, _ := roleEnv(t)
		e.writeRole(t, "ox.md", "---\nname: Ox\nkind: "+kind+"\nbackend: opencode\n---\nYou are Ox.\n")
		if _, problem := e.m.resolveAgentStart("Ox"); !strings.Contains(problem, "not an agent") {
			t.Errorf("%s: %q", kind, problem)
		}
	}
}
