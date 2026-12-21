package agentsview

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestAMuseCodeIdentityWrittenAsAMarkdownListArrivesAsSeparateLines(t *testing.T) {
	museOnPath(t)
	r := pinPickerRig(t)
	prompt := filepath.Join(t.TempDir(), "mu.md")
	if err := os.WriteFile(prompt, []byte("You are Mu. MARKER-MUSE\r\n- list item one\n- list item two with \"quotes\"\n\n\n## Then\n\tindented   words\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r.h.resolved = tmuxdesk.StartOptions{Program: "muse", PromptFile: prompt}
	p := r.s.agents.Picker
	p.Identities = append(p.Identities, roleChoice(workspace.Role{Name: "Mu", Kind: workspace.RoleAgent, Backend: workspace.BackendMuse}))
	p.chooseIdentity(len(p.Identities) - 1)
	r.s.syncPicker(p)
	o := r.startNamed(t, "mu")
	want := "You are Mu. MARKER-MUSE\n- list item one\n- list item two with \"quotes\"\n\n## Then\nindented words"
	if o.Program != "muse" || !slices.Equal(o.Args, []string{want}) {
		t.Errorf("args %q, want %q", o.Args, want)
	}
}

func TestAMuseCodeSpecialistKeepsItsLinesAndGetsItsRulesAndProjectLinesAsParagraphs(t *testing.T) {
	r := newBranchRig(t, tree.RuntimeClaude)
	ws := r.h.ws
	if err := ws.SetProjectLead(r.alpha.ID, "plan"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ws.RulesPath(), []byte("- Never push to main.\n- Ask first.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	opts := tmuxdesk.StartOptions{Program: "muse", Name: "mx", Dir: r.alpha.Path, Args: []string{"- one\n- two"}}
	r.run(t, r.s.startAgentAs(opts, r.alpha.ID, "", false, "Mx", true))
	arg := r.opts[len(r.opts)-1].Args[0]
	if !strings.HasPrefix(arg, "- one\n- two\n\n") || !strings.Contains(arg, "\n- Never push to main.\n- Ask first.\n\n") || !strings.Contains(arg, "You are a specialist in") {
		t.Errorf("argument %q", arg)
	}
}
