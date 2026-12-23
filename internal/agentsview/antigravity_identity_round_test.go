package agentsview

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func agyIdentityRig(t *testing.T) *startRig {
	t.Helper()
	agyOnPath(t)
	r := pinPickerRig(t)
	prompt := filepath.Join(t.TempDir(), "ag.md")
	if err := os.WriteFile(prompt, []byte("You are Ag.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r.h.resolved = tmuxdesk.StartOptions{Program: "agy", PromptFile: prompt}
	p := r.s.agents.Picker
	p.Identities = append(p.Identities, roleChoice(workspace.Role{Name: "Ag", Kind: workspace.RoleAgent, Backend: workspace.BackendAntigravity}))
	p.chooseIdentity(len(p.Identities) - 1)
	r.s.syncPicker(p)
	return r
}

func TestAnAntigravityIdentityPickerShowsTheProgramNotAClaudeModel(t *testing.T) {
	r := agyIdentityRig(t)
	s := r.s
	view := s.pickerView()
	line := func(prefix string) (string, string) {
		t.Helper()
		c := view.Choices[lineIndex(t, s, prefix)]
		return c.Name, c.Detail
	}
	if name, _ := line("Ag"); !strings.HasPrefix(name, "Ag · Antigravity") || strings.Contains(name, "sonnet") {
		t.Errorf("default row %q", name)
	}
	if name, detail := line("Model: "); name != "Model: default" || detail != "Antigravity's own" {
		t.Errorf("model %q / %q", name, detail)
	}
	if name, detail := line("Effort: "); name != "Effort: no levels listed" || detail != "Antigravity" {
		t.Errorf("effort %q / %q", name, detail)
	}
	if _, detail := line("Permissions: "); detail != "skip = --dangerously-skip-permissions" {
		t.Errorf("permissions %q", detail)
	}
}

func TestTheCommandLineSaysWhyAnAntigravityIdentityTakesNoFlags(t *testing.T) {
	r := agyIdentityRig(t)
	p := r.s.agents.Picker
	r.s.openFlagsBox(p)
	if p.Menu != nil || p.Note != "Ag is an Antigravity identity: extra flags are for Claude Code agents only" {
		t.Errorf("menu %v note %q", p.Menu != nil, p.Note)
	}
}

func TestAnAntigravitySpecialistGetsTheProjectLinesInItsOnePromptArgument(t *testing.T) {
	r := newBranchRig(t, tree.RuntimeClaude)
	ws := r.h.ws
	if err := ws.SetProjectLead(r.alpha.ID, "plan"); err != nil {
		t.Fatal(err)
	}
	opts := tmuxdesk.StartOptions{Program: "agy", Name: "ag", Dir: r.alpha.Path, Args: []string{"You are Ag."}}
	r.run(t, r.s.startAgentAs(opts, r.alpha.ID, "", false, "Ag", true))
	got := r.opts[len(r.opts)-1]
	if got.PromptFile != "" || len(got.Args) != 1 {
		t.Fatalf("options %+v", got)
	}
	if arg := got.Args[0]; !strings.HasPrefix(arg, "You are Ag. ") || !strings.Contains(arg, "You are a specialist in") || !strings.Contains(arg, ws.BriefPath(r.alpha.ID)) {
		t.Errorf("argument %q", arg)
	}
}

func TestAnAntigravityRowsDetailNamesItsIdentity(t *testing.T) {
	r := agyIdentityRig(t)
	r.s.agents.Started["ag"] = StartedAgent{Program: "agy", Role: "Ag"}
	d := r.s.basicDetail(r.s.basicRow(CodexPane{Name: "ag", Runtime: "agy"}))
	if !strings.HasPrefix(d.Hint, "An Antigravity agent, started as the identity Ag. ") || !strings.Contains(d.Hint, "trust that folder") {
		t.Errorf("hint %q", d.Hint)
	}
}
