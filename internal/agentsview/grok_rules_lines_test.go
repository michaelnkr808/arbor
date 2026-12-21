package agentsview

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func TestAGrokIdentityWrittenAsAMarkdownListArrivesAsSeparateLines(t *testing.T) {
	r, prompt := grokIdentityRig(t, false)
	if err := os.WriteFile(prompt, []byte("- first rule: MARKER-GROK\r\n- second rule with \"quotes\" and $HOME\n\n\n## Then\n\tindented   words\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	o := r.startNamed(t, "gk")
	want := "- first rule: MARKER-GROK\n- second rule with \"quotes\" and $HOME\n\n## Then\nindented words"
	if !slices.Equal(o.Args, []string{want}) {
		t.Errorf("args %q, want %q", o.Args, want)
	}
}

func TestAGrokSpecialistKeepsItsLinesAndGetsItsRulesAndProjectLinesAsParagraphs(t *testing.T) {
	r := newBranchRig(t, tree.RuntimeClaude)
	ws := r.h.ws
	if err := ws.SetProjectLead(r.alpha.ID, "plan"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ws.RulesPath(), []byte("- Never push to main.\n- Ask first.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	opts := tmuxdesk.StartOptions{Program: "grok", Name: "gx", Dir: r.alpha.Path, Args: []string{"- one\n- two"}}
	r.run(t, r.s.startAgentAs(opts, r.alpha.ID, "", false, "Gx", true))
	arg := r.opts[len(r.opts)-1].Args[0]
	if !strings.HasPrefix(arg, "- one\n- two\n\n") || !strings.Contains(arg, "\n- Never push to main.\n- Ask first.\n\n") || !strings.Contains(arg, "You are a specialist in") {
		t.Errorf("argument %q", arg)
	}
}

func TestCleanPromptLinesKeepsLinesAndCutsAtTheLimit(t *testing.T) {
	got, cut := tmuxdesk.CleanPromptLinesCut("\n\n- a\x07\n\n\n\n- b   c\xe2\x80\xa8d\n\n")
	if got != "- a\n\n- b c d" || cut {
		t.Errorf("%q %v", got, cut)
	}
	long := strings.Repeat("é", tmuxdesk.MaxSendBytes)
	got, cut = tmuxdesk.CleanPromptLinesCut("- head\n" + long)
	if !cut || len(got) > tmuxdesk.MaxSendBytes || !strings.HasPrefix(got, "- head\né") || !strings.HasSuffix(got, "é") {
		t.Errorf("%d bytes, cut %v, ends %q", len(got), cut, got[len(got)-4:])
	}
}
