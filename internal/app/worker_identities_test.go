package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestASavedWorkerKeepsTheOwnersApprovalRules(t *testing.T) {
	sc := requestScene(t)
	gitRepoAt(t, sc.a.Path)
	m := sc.m
	if err := os.MkdirAll(m.ws.RolesDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(m.ws.RolePath("lit.md"), []byte("---\nname: Lit search\nkind: worker\nwhen: finding papers\n---\nFind papers.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ask := func(name, program string) workspace.Request {
		r, err := m.ws.AskWorker(workspace.WorkerAsk{ProjectID: sc.a.ID, Asker: "boss", Name: name, Craft: "Lit search", Program: program, Task: "x", Proven: true}, m.oneNow())
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	first := ask("w1", workspace.BackendClaudeCode)
	refreshRequests(m)
	if got, _, _ := m.ws.ReadRequest(first.ID); got.State != workspace.RequestWaiting {
		t.Errorf("it did not wait for the owner: %+v", got)
	}
	m.keys.settings.LeadsStartWorkers = true
	oc := ask("w2", workspace.BackendOpenCode)
	refreshRequests(m)
	if got, _, _ := m.ws.ReadRequest(first.ID); got.State != workspace.RequestStarted {
		t.Errorf("the setting did not start it: %+v (notice %q)", got, m.notice)
	}
	if got, _, _ := m.ws.ReadRequest(oc.ID); got.State != workspace.RequestWaiting {
		t.Errorf("an OpenCode worker started alone: %+v", got)
	}
	for _, c := range sc.tmuxCallsNamed(t, "new-session") {
		if strings.Contains(strings.Join(c, " "), "Find papers.") {
			t.Errorf("the prompt is on the command line: %v", c)
		}
	}
}

func TestAWorkerIdentityGivesEveryProgramItsPromptModelAndEffort(t *testing.T) {
	e := codexRoleEnv(t)
	bin := t.TempDir()
	for _, name := range []string{"claude", "codex", "opencode", "grok", "agy", "antigravity", "muse"} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	e.writeRole(t, "lit.md", "---\nname: Lit search\nkind: worker\nwhen: finding papers\nmodel.claudecode: opus\nmodel.codex: gpt-5.5\neffort.codex: xhigh\nmodel.opencode: opencode/big-pickle\nmodel.grok: grok-4\nmodel.muse: muse-large\n---\nFind papers.\n")
	want := map[string]string{"claudecode": "opus", "codex": "gpt-5.5", "opencode": "opencode/big-pickle", "grok": "grok-4", "antigravity": "", "muse": "muse-large"}
	for _, id := range workspace.RoleBackends() {
		model, listed := want[id]
		got, problem := e.m.resolveAgentStartOn("Lit search", id)
		if problem != "" || !listed {
			t.Errorf("%s: %q", id, problem)
			continue
		}
		if ran := programs.ByProgram(got.Program).ID; ran != id && (got.Program != "" || id != workspace.BackendClaudeCode) || got.Model != model || got.PromptFile != e.ws.RolePath(".prompts/lit.md") || (got.Effort == "xhigh") != (id == "codex") {
			t.Errorf("%s: %+v", id, got)
		}
	}
	if _, problem := e.m.resolveAgentStart("Lit search"); !strings.Contains(problem, "none was picked") {
		t.Errorf("no program was picked: %q", problem)
	}
}
