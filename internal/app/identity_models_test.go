package app

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func modelRole(k programs.Kind, model, effort string) string {
	return "---\nname: Anyone\nkind: agent\nbackend: any\nmodel." + k.ID + ": " + model + "\neffort." + k.ID + ": " + effort + "\n---\nYou help.\n"
}

func listing(t *testing.T, program, lines string) {
	t.Helper()
	path, err := exec.LookPath(program)
	if err != nil || !strings.HasPrefix(path, os.TempDir()) {
		t.Fatalf("%s is not the test's own (%q %v)", program, path, err)
	}
	if err := os.WriteFile(path, []byte("#!/bin/sh\n[ \"$1\" = models ] || exit 3\nprintf '"+lines+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

const agyLines = "gemini-4-hydrogen-high\\tGemini 4 Hydrogen (High)\\ngemini-4-hydrogen-low\\tGemini 4 Hydrogen (Low)\\n"

func TestAnIdentitysModelAndEffortReachTheStartCommandOnEveryProgram(t *testing.T) {
	for _, c := range []struct {
		id, model, effort string
		want              []string
		never             string
	}{
		{programs.IDClaudeCode, "opus", "high", []string{"--model opus", "--effort high"}, ""},
		{programs.IDCodex, "gpt-5.5", "high", []string{"gpt-5.5", "model_reasoning_effort=high"}, ""},
		{programs.IDGrok, "grok-4", "high", []string{"--model grok-4", "--reasoning-effort high"}, ""},
		{programs.IDAntigravity, "gemini-4-hydrogen-high", "low", []string{"--model gemini-4-hydrogen-low"}, "--effort low"},
		{programs.IDMuse, "meta/muse-large", "ultra", []string{"--model meta/muse-large", "--reasoning-effort ultra"}, ""},
	} {
		k := programs.ByID(c.id)
		t.Run(k.Name, func(t *testing.T) {
			sc := pickScene(t, modelRole(k, c.model, c.effort))
			listing(t, "agy", agyLines)
			pickProgram(t, sc.m, k)
			screen := oneScreenText(sc.m)
			if !strings.Contains(screen, "▶ "+c.model+" (from Anyone)") || !strings.Contains(screen, "Effort on "+k.Name+": "+c.effort+" (from Anyone)") {
				t.Errorf("the question does not show the identity's model and effort:\n%s", screen)
			}
			settlePick(sc.m, pressCmd(sc.m, "enter"))
			args := startedArgs(t, sc)
			for _, w := range c.want {
				if !strings.Contains(args, w) {
					t.Errorf("no %q in\n%s", w, args)
				}
			}
			if c.never != "" && strings.Contains(args, c.never) {
				t.Errorf("%q in\n%s", c.never, args)
			}
		})
	}
}

func TestAnApprovedRequestIsRefusedWhenTheListedModelLacksTheLevel(t *testing.T) {
	k := programs.ByID(programs.IDAntigravity)
	sc := pickScene(t, modelRole(k, "gemini-4-hydrogen-high", "max"))
	listing(t, "agy", agyLines)
	pickProgram(t, sc.m, k)
	settlePick(sc.m, pressCmd(sc.m, "enter"))
	if calls := sc.tmuxCallsNamed(t, "new-session"); len(calls) != 0 {
		t.Fatalf("it started: %v", calls)
	}
	reqs, _, err := sc.m.ws.ListRequests()
	if err != nil || len(reqs) != 1 {
		t.Fatalf("requests %+v %v", reqs, err)
	}
	if said := sc.m.notice + reqs[0].Note; !strings.Contains(said, "Gemini 4 Hydrogen doesn't take effort max; its levels are low, high") {
		t.Errorf("notice %q note %q state %v", sc.m.notice, reqs[0].Note, reqs[0].State)
	}
	if reqs[0].State != workspace.RequestWaiting {
		t.Errorf("state %v", reqs[0].State)
	}
}

func TestAnIdentityFixedToEachProgramTakesPlainModelAndEffortLines(t *testing.T) {
	for id, effort := range map[string]string{programs.IDGrok: "minimal", programs.IDAntigravity: "low", programs.IDMuse: "ultra"} {
		k := programs.ByID(id)
		e, _ := roleEnv(t)
		e.writeRole(t, "fx.md", "---\nname: Fx\nkind: agent\nbackend: "+id+"\nmodel: some-model\neffort: "+effort+"\n---\nHi.\n")
		opts, problem := e.m.resolveAgentStart("Fx")
		if problem != "" || opts.Program != k.Program || opts.Model != "some-model" || opts.Effort != effort {
			t.Errorf("%s: %+v %q", k.Name, opts, problem)
		}
		e.writeRole(t, "fx.md", "---\nname: Fx\nkind: agent\nbackend: "+id+"\neffort: enormous\n---\nHi.\n")
		if _, problem := e.m.resolveAgentStart("Fx"); !strings.Contains(problem, "enormous is not one of "+k.Name+"'s levels") {
			t.Errorf("%s: a made-up level: %q", k.Name, problem)
		}
	}
}

func TestPickingDefaultForAnAntigravityIdentityDropsTheEffortThatGoesWithItsModel(t *testing.T) {
	k := programs.ByID(programs.IDAntigravity)
	sc := pickScene(t, modelRole(k, "gemini-4-hydrogen-high", "low"))
	listing(t, "agy", agyLines)
	pickProgram(t, sc.m, k)
	pickTo(t, sc.m, "default")
	settlePick(sc.m, pressCmd(sc.m, "enter"))
	if args := startedArgs(t, sc); strings.Contains(args, "gemini-4") || strings.Contains(args, "--effort low") {
		t.Errorf("args\n%s", args)
	}
}
