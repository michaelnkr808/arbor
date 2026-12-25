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

func TestAGrokIdentityPickerShowsTheProgramNotAClaudeModel(t *testing.T) {
	r, _ := grokIdentityRig(t, false)
	s := r.s
	view := s.pickerView()
	line := func(prefix string) (string, string) {
		t.Helper()
		c := view.Choices[lineIndex(t, s, prefix)]
		return c.Name, c.Detail
	}
	if name, _ := line("Gx"); !strings.HasPrefix(name, "Gx · Grok Build") || strings.Contains(name, "sonnet") {
		t.Errorf("default row %q", name)
	}
	if name, detail := line("Model: "); name != "Model: default" || detail != "Grok Build's own" {
		t.Errorf("model %q / %q", name, detail)
	}
	if name, detail := line("Effort: "); name != "Effort: default" || detail != "Grok Build's own" {
		t.Errorf("effort %q / %q", name, detail)
	}
	if _, detail := line("Permissions: "); detail != "skip = --always-approve" {
		t.Errorf("permissions %q", detail)
	}
}

func TestTheCommandLineSaysWhyAGrokIdentityTakesNoFlags(t *testing.T) {
	r, _ := grokIdentityRig(t, false)
	p := r.s.agents.Picker
	r.s.openFlagsBox(p)
	if p.Menu != nil || p.Note != "Gx is a Grok Build identity: extra flags are for Claude Code agents only" {
		t.Errorf("menu %v note %q", p.Menu != nil, p.Note)
	}
}

func TestAGrokSpecialistGetsTheProjectLinesInItsOnePromptArgument(t *testing.T) {
	r := newBranchRig(t, tree.RuntimeClaude)
	ws := r.h.ws
	if err := ws.SetProjectLead(r.alpha.ID, "plan"); err != nil {
		t.Fatal(err)
	}
	opts := tmuxdesk.StartOptions{Program: "grok", Name: "gx", Dir: r.alpha.Path, Args: []string{"You are Gx."}}
	r.run(t, r.s.startAgentAs(opts, r.alpha.ID, "", false, "Gx", true))
	got := r.opts[len(r.opts)-1]
	if got.PromptFile != "" || len(got.Args) != 1 {
		t.Fatalf("options %+v", got)
	}
	arg := got.Args[0]
	if !strings.HasPrefix(arg, "You are Gx.\n\n") || !strings.Contains(arg, "You are a specialist in") || !strings.Contains(arg, ws.TeamPath(r.alpha.ID)) {
		t.Errorf("argument %q", arg)
	}
	plain := tmuxdesk.StartOptions{Program: "grok", Name: "gy", Dir: r.alpha.Path}
	r.run(t, r.s.startAgentAs(plain, r.alpha.ID, "", false, "", false))
	if got := r.opts[len(r.opts)-1]; len(got.Args) != 1 || !strings.Contains(got.Args[0], ws.BriefPath(r.alpha.ID)) {
		t.Errorf("a Grok Build start with no identity got %q", got.Args)
	}
}

func TestAGrokRowsDetailNamesItsIdentity(t *testing.T) {
	r, _ := grokIdentityRig(t, false)
	r.s.agents.Started["gk"] = StartedAgent{Program: "grok", Role: "Gx"}
	row := Row{TmuxName: "gk"}
	row.Runtime = "grok"
	if d := r.s.basicDetail(row); !strings.Contains(d.Hint, "started as the identity Gx") {
		t.Errorf("hint %q", d.Hint)
	}
	if got := r.s.IdentityOf(Row{TmuxName: "none"}); got != "" {
		t.Errorf("%q", got)
	}
}

func TestAGrokStartNearTheLimitCutsTheProjectLinesAndSaysSo(t *testing.T) {
	r := newBranchRig(t, tree.RuntimeClaude)
	ws := r.h.ws
	if err := ws.SetProjectLead(r.alpha.ID, "plan"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ws.RulesPath(), []byte("Never push to main.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	identity := "You are Gx. " + strings.Repeat("a", tmuxdesk.MaxSendBytes-200)
	opts := tmuxdesk.StartOptions{Program: "grok", Name: "gx", Dir: r.alpha.Path, Args: []string{identity}}
	r.run(t, r.s.startAgentAs(opts, r.alpha.ID, "", false, "Gx", true))
	arg := r.opts[len(r.opts)-1].Args[0]
	if !strings.HasPrefix(arg, identity+"\n\n"+workspace.RulesHeading+"\nNever push to main.\n\n") || len(arg) > tmuxdesk.MaxSendBytes || strings.Contains(arg, ws.TeamPath(r.alpha.ID)) {
		t.Errorf("argument starts %q and ends %q (%d bytes)", arg[:20], arg[len(identity):], len(arg))
	}
	notice := StartedNotice(AgentStartedMsg{Name: "gx", LinesCut: cutLines})
	if !strings.Contains(notice, "its whole identity prompt, but the end of its project lines did not fit") || strings.Contains(notice, "only the start of its identity's prompt") {
		t.Errorf("notice %q", notice)
	}
	if text, cut := joinPromptParts(identity, "", "lines "+strings.Repeat("b", 400)); cut != cutLines || !strings.HasPrefix(text, identity) {
		t.Errorf("cut %q", cut)
	}
	if _, cut := joinPromptParts(identity, "rules "+strings.Repeat("r", 400), "lines"); cut != cutRulesAndLines {
		t.Errorf("cut %q", cut)
	}
	if _, cut := joinPromptParts(identity, "rules "+strings.Repeat("r", 400), ""); cut != cutRules {
		t.Errorf("rules only: cut %q", cut)
	}
	if _, cut := joinPromptParts("short", "rules", "lines"); cut != "" {
		t.Errorf("cut %q", cut)
	}
	for cut, want := range map[string]string{
		cutLines:         "but the end of its project lines did not fit",
		cutRules:         "but the end of its rules did not fit",
		cutRulesAndLines: "but the end of its rules and all of its project lines did not fit",
	} {
		if notice := StartedNotice(AgentStartedMsg{Name: "gx", LinesCut: cut}); !strings.Contains(notice, want) {
			t.Errorf("%s: notice %q", cut, notice)
		}
	}
}

func TestAGrokIdentityInANewWorktreeSaysWhenItsProjectLinesWereCut(t *testing.T) {
	grokOnPath(t, true)
	r := newBranchRig(t, tree.RuntimeClaude)
	ws := r.h.ws
	if err := ws.SetProjectLead(r.alpha.ID, "plan"); err != nil {
		t.Fatal(err)
	}
	prompt := filepath.Join(t.TempDir(), "gx.md")
	if err := os.WriteFile(prompt, []byte("You are Gx. "+strings.Repeat("a", tmuxdesk.MaxSendBytes-200)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r.h.resolved = tmuxdesk.StartOptions{Program: "grok", PromptFile: prompt}
	c := AgentChoice{Kind: choiceRole, Role: workspace.Role{Name: "Gx", Kind: workspace.RoleAgent, Backend: workspace.BackendGrok}, Target: startTarget{Id: r.alpha.ID, Name: r.alpha.Name, Dir: r.alpha.Path}}
	cmd := r.s.startAgentInWorktree(&wherePlan{Choice: c, Name: "gx", Base: "main"})
	if cmd == nil {
		t.Fatalf("no start: %q", r.h.notice)
	}
	msg, ok := cmd().(AgentStartedMsg)
	if !ok || msg.Err != nil {
		t.Fatalf("message %+v", msg)
	}
	if msg.LinesCut != cutLines {
		t.Errorf("a cut worktree start says %q was cut", msg.LinesCut)
	}
	got := r.opts[len(r.opts)-1]
	if len(got.Args) != 1 || !strings.HasPrefix(got.Args[0], "You are Gx. ") || len(got.Args[0]) > tmuxdesk.MaxSendBytes {
		t.Errorf("worktree start args are %d bytes", len(got.Args[0]))
	}
}

func TestAPlainPickerOnCodexNamesCodexsOwnModel(t *testing.T) {
	r := pinPickerRig(t)
	s := r.s
	toProgram(t, s, "Codex")
	if got := s.agents.Picker.Choices[0].Label(); strings.Contains(got, "sonnet") || !strings.HasPrefix(got, "Codex · ") || !strings.Contains(got, " · default") {
		t.Errorf("summary %q", got)
	}
	view := s.pickerView()
	if m := view.Choices[lineIndex(t, s, "Model: ")]; m.Name != "Model: default" || m.Detail != "Codex's own" {
		t.Errorf("model %q / %q", m.Name, m.Detail)
	}
}

func TestAGrokIdentityInANewWorktreeGetsTheProjectLinesToo(t *testing.T) {
	grokOnPath(t, true)
	r := newBranchRig(t, tree.RuntimeClaude)
	ws := r.h.ws
	if err := ws.SetProjectLead(r.alpha.ID, "plan"); err != nil {
		t.Fatal(err)
	}
	prompt := filepath.Join(t.TempDir(), "gx.md")
	if err := os.WriteFile(prompt, []byte("You are Gx.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r.h.resolved = tmuxdesk.StartOptions{Program: "grok", PromptFile: prompt}
	c := AgentChoice{Kind: choiceRole, Role: workspace.Role{Name: "Gx", Kind: workspace.RoleAgent, Backend: workspace.BackendGrok}, Target: startTarget{Id: r.alpha.ID, Name: r.alpha.Name, Dir: r.alpha.Path}}
	r.run(t, r.s.startAgentInWorktree(&wherePlan{Choice: c, Name: "gx", Base: "main"}))
	if len(r.opts) == 0 {
		t.Fatalf("no start: %q", r.h.notice)
	}
	got := r.opts[len(r.opts)-1]
	if len(got.Args) != 1 || !strings.HasPrefix(got.Args[0], "You are Gx.\n\n") || !strings.Contains(got.Args[0], ws.BriefPath(r.alpha.ID)) {
		t.Errorf("worktree start args %q", got.Args)
	}
}

func TestACodexIdentityPickerNamesCodexNotAClaudeModel(t *testing.T) {
	r := pinPickerRig(t)
	s, p := r.s, r.s.agents.Picker
	p.chooseIdentity(len(p.Identities) - 1)
	s.syncPicker(p)
	view := s.pickerView()
	row := view.Choices[0].Name
	model := view.Choices[lineIndex(t, s, "Model: ")]
	if !strings.HasPrefix(row, "Cx · Codex") || strings.Contains(row, "sonnet") || model.Name != "Model: default" || model.Detail != "Codex's own" {
		t.Errorf("row %q model %q / %q", row, model.Name, model.Detail)
	}
	p.Identities = append(p.Identities, roleChoice(workspace.Role{Name: "Cm", Kind: workspace.RoleAgent, Backend: workspace.BackendCodex, Model: "gpt-6-luna"}))
	p.chooseIdentity(len(p.Identities) - 1)
	s.syncPicker(p)
	view = s.pickerView()
	if row := view.Choices[0].Name; !strings.HasPrefix(row, "Cm · gpt-6-luna") {
		t.Errorf("row %q", row)
	}
}
