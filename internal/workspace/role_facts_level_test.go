package workspace

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestRequestLinesShowTheOneLevelTheStartUses(t *testing.T) {
	for _, c := range []struct{ program, model, effort, want string }{
		{BackendAntigravity, "gemini-4-hydrogen-low", "medium", "model gemini-4-hydrogen · effort medium"},
		{BackendAntigravity, "gemini-4-hydrogen-xhigh", "low", "model gemini-4-hydrogen · effort low"},
		{BackendAntigravity, "gemini-4-hydrogen-low", "", "model gemini-4-hydrogen-low"},
		{BackendAntigravity, "gemini-4-hydrogen", "high", "model gemini-4-hydrogen · effort high"},
		{BackendClaudeCode, "some-low", "medium", "model some-low · effort medium"},
		{BackendCodex, "some-low", "medium", "model some-low · effort medium"},
		{BackendOpenCode, "some/some-low", "", "model some/some-low"},
		{BackendGrok, "some-low", "medium", "model some-low · effort medium"},
		{BackendMuse, "some-low", "medium", "model some-low · effort medium"},
	} {
		name := programs.ByID(c.program).Name
		own := Role{Name: "Fx", Kind: RoleAgent, Backend: c.program, Model: c.model, Effort: c.effort}
		suffix := " · on " + name
		if c.program == BackendClaudeCode {
			suffix = ""
		}
		if got := requestFacts(Request{Kind: RequestSpecialist}, own); got != c.want+suffix {
			t.Errorf("%s, its own program: %q, want %q", name, got, c.want+suffix)
		}
		any := Role{Name: "Fx", Kind: RoleAgent, Models: map[string]string{c.program: c.model}, Efforts: map[string]string{c.program: c.effort}}
		if got, want := requestFacts(Request{Kind: RequestSpecialist, Program: c.program}, any), "on "+name+" · "+c.want; got != want {
			t.Errorf("%s, a specialist request: %q, want %q", name, got, want)
		}
		worker := Request{Kind: RequestWorker, Program: c.program, Model: c.model, Effort: c.effort}
		want := "on " + name + " · " + c.want + " · in a worktree of its own"
		if got := workerFacts(worker, Role{}, false); got != want {
			t.Errorf("%s, a worker request: %q, want %q", name, got, want)
		}
		if got := workerFacts(Request{Kind: RequestWorker, Program: c.program}, any, true); got != want {
			t.Errorf("%s, a worker with an identity: %q, want %q", name, got, want)
		}
	}
}
