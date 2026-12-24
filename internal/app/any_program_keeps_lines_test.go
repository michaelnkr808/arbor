package app

import (
	"os"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestAnyProgramKeepsAnIdentitysModelAndEffortAndGivesTheFileBack(t *testing.T) {
	for _, c := range []struct {
		id, model, effort string
		want              []string
	}{
		{programs.IDClaudeCode, "opus", "high", []string{"--model opus", "--effort high"}},
		{programs.IDCodex, "gpt-5.5", "high", []string{"gpt-5.5", "model_reasoning_effort=high"}},
		{programs.IDOpenCode, "opencode/big-pickle", "", nil},
		{programs.IDGrok, "grok-4", "high", []string{"--model grok-4", "--reasoning-effort high"}},
		{programs.IDAntigravity, "gemini-4-hydrogen-high", "low", []string{"--model gemini-4-hydrogen-low"}},
		{programs.IDMuse, "muse-large", "ultra", []string{"--model muse-large", "--reasoning-effort ultra"}},
	} {
		k := programs.ByID(c.id)
		t.Run(k.Name, func(t *testing.T) {
			text := "---\nname: Anyone\nkind: agent\nbackend: " + c.id + "\nmodel: " + c.model + "\n"
			if c.effort != "" {
				text += "effort: " + c.effort + "\n"
			}
			text += "---\nYou help.\n"
			e, _ := roleEnv(t)
			e.writeRole(t, "anyone.md", text)
			switchTo := func(backend string) string {
				if _, err := e.ws.SetRoleField("anyone.md", "backend", backend); err != nil {
					t.Fatalf("to %s: %v", backend, err)
				}
				data, err := os.ReadFile(e.ws.RolePath("anyone.md"))
				if err != nil {
					t.Fatal(err)
				}
				return string(data)
			}
			onAny := switchTo(workspace.BackendAny)
			if k.IsOpenCode() {
				opts, problem := e.m.resolveAgentStartOn("Anyone", c.id)
				if problem != "" || opts.Program != k.Program || opts.Model != c.model || opts.Effort != "" {
					t.Errorf("start %+v %q", opts, problem)
				}
			}
			if got := switchTo(c.id); got != text {
				t.Errorf("the file came back as\n%s\nwant\n%s", got, text)
			}
			if k.IsOpenCode() {
				return
			}
			sc := pickScene(t, onAny)
			listing(t, "agy", agyLines)
			pickProgram(t, sc.m, k)
			settlePick(sc.m, pressCmd(sc.m, "enter"))
			args := startedArgs(t, sc)
			for _, w := range c.want {
				if !strings.Contains(args, w) {
					t.Errorf("no %q in\n%s", w, args)
				}
			}
		})
	}
}
