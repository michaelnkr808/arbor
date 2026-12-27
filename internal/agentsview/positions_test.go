package agentsview

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/crew"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// positionsState lists idle agents of these names in alpha and makes lead
// its lead (none when lead is "").
func positionsState(t *testing.T, lead string, names ...string) (*State, *fakeHost, workspace.Project) {
	t.Helper()
	s, h, alpha, _ := newState(t)
	groups := map[string]workspace.Project{}
	var ses []claudecode.Session
	for _, n := range names {
		groups[n] = alpha
		ses = append(ses, session(n, claudecode.StateIdle))
	}
	place(s, groups, ses...)
	if err := h.ws.RenameProject(alpha.ID, alpha.Name); err != nil { // projects.json names it by its folder
		t.Fatal(err)
	}
	if lead != "" {
		if err := h.ws.SetProjectLead(alpha.ID, lead); err != nil {
			t.Fatal(err)
		}
	}
	s.reloadProjectInMemory(alpha.ID)
	return s, h, alpha
}

func storedProject(t *testing.T, ws *workspace.Workspace, id string) workspace.Project {
	t.Helper()
	p, ok, err := ws.ProjectByID(id)
	if err != nil || !ok {
		t.Fatalf("project: %v %v", ok, err)
	}
	return p
}

// :lead on another agent while the project has a lead asks first: y makes
// the new one the lead and the old one a specialist; n or Esc leaves both as
// they were. A project never has two leads.
func TestLeadOnAnotherAgentAsksBeforeTheSwap(t *testing.T) {
	s, h, alpha := positionsState(t, "a", "a", "b")
	s.agents.CursorKey = "claude:a"
	// :lead on the lead asks before taking the lead off: n or Esc keeps it, y removes it.
	for _, key := range []string{"n", "esc"} {
		if got := s.SetProjectLead(); got != "" || s.agents.Prompt.Stage != StageLeadSwap || !strings.Contains(s.agents.Prompt.Question, "Take the lead off a?") {
			t.Fatalf("the lead again: %q, stage %v, question %q", got, s.agents.Prompt.Stage, s.agents.Prompt.Question)
		}
		if p := storedProject(t, h.ws, alpha.ID); p.Lead != "a" {
			t.Fatalf("changed before the answer: %+v", p)
		}
		s.AnswerQuestion(key)
		if p := storedProject(t, h.ws, alpha.ID); p.Lead != "a" || s.agents.Prompt.Stage != StageNone {
			t.Errorf("%s changed something: %+v", key, p)
		}
	}
	s.SetProjectLead()
	s.AnswerQuestion("y")
	if p := storedProject(t, h.ws, alpha.ID); p.Lead != "" || !strings.Contains(h.notice, "alpha has no lead now") {
		t.Errorf("y: %+v notice %q", p, h.notice)
	}
	if err := h.ws.SetProjectLead(alpha.ID, "a"); err != nil {
		t.Fatal(err)
	}
	s.reloadProjectInMemory(alpha.ID)
	s.agents.CursorKey = "claude:b"
	for _, key := range []string{"n", "esc"} {
		if got := s.SetProjectLead(); got != "" {
			t.Fatalf("notice %q instead of a question", got)
		}
		if p := s.agents.Prompt; p.Stage != StageLeadSwap || !p.Stage.IsQuestion() || !strings.Contains(p.Question, "a leads alpha now. Make b the lead and a a specialist?") {
			t.Fatalf("question: %v %q", p.Stage, p.Question)
		}
		if p := storedProject(t, h.ws, alpha.ID); p.Lead != "a" || len(p.Specialists) != 0 {
			t.Fatalf("changed before the answer: %+v", p)
		}
		s.AnswerQuestion(key)
		if p := storedProject(t, h.ws, alpha.ID); p.Lead != "a" || len(p.Specialists) != 0 || s.agents.Prompt.Stage != StageNone {
			t.Errorf("%s changed something: %+v", key, p)
		}
		if !strings.Contains(h.notice, "Nothing changed: a still leads alpha") {
			t.Errorf("%s notice %q", key, h.notice)
		}
	}
	s.SetProjectLead()
	s.AnswerQuestion("y")
	p := storedProject(t, h.ws, alpha.ID)
	if p.Lead != "b" || !slices.Equal(p.Specialists, []string{"a"}) {
		t.Fatalf("after y: %+v", p)
	}
	if !s.IsLead(findRow(t, s, "claude:b")) || !s.IsSpecialist(findRow(t, s, "claude:a")) || s.IsLead(findRow(t, s, "claude:a")) {
		t.Error("the list does not show the swap")
	}
	if !strings.Contains(h.notice, "b is now the lead of alpha and a a specialist") {
		t.Errorf("notice %q", h.notice)
	}
}

// :specialist, with every refusal (no lead, the lead itself, a worker) and
// the fold: on a specialist it takes the mark back.
func TestSpecialistCommandMarksAndRefuses(t *testing.T) {
	s, h, alpha := positionsState(t, "", "a", "b", "c")
	s.agents.CursorKey = "claude:b"
	if got := s.SetProjectSpecialist(); !strings.Contains(got, "has no lead yet") {
		t.Errorf("no lead: %q", got)
	}
	if err := h.ws.SetProjectLead(alpha.ID, "a"); err != nil {
		t.Fatal(err)
	}
	s.reloadProjectInMemory(alpha.ID)
	s.agents.CursorKey = "claude:a"
	if got := s.SetProjectSpecialist(); !strings.Contains(got, "is the lead of alpha") {
		t.Errorf("the lead: %q", got)
	}
	s.agents.CursorKey = "claude:b"
	if got := s.SetProjectSpecialist(); !strings.Contains(got, "b is now a specialist of alpha under a") {
		t.Errorf("mark: %q", got)
	}
	if p := storedProject(t, h.ws, alpha.ID); !slices.Equal(p.Specialists, []string{"b"}) {
		t.Errorf("stored %q", p.Specialists)
	}
	s.agents.CursorKey = "claude:c"
	s.agents.Crews = map[string]crew.Lead{"c": {Workers: []crew.Worker{worker("w1", "task", false, crew.Report{})}}}
	openCrew(s, "claude:c")
	s.agents.CursorKey = "worker:c:w1"
	if got := s.SetProjectSpecialist(); !strings.Contains(got, "A worker belongs") {
		t.Errorf("a worker: %q", got)
	}
	s.agents.CursorKey = "claude:b"
	if got := s.SetProjectSpecialist(); !strings.Contains(got, "b is no longer a specialist") {
		t.Errorf("unmark: %q", got)
	}
	if p := storedProject(t, h.ws, alpha.ID); len(p.Specialists) != 0 || s.IsSpecialist(findRow(t, s, "claude:b")) {
		t.Errorf("still a specialist: %+v", p)
	}
}

// The list nests by position: the lead first, its specialists one step in
// under it (each with its own workers further in), then the rest one step in too.
func TestListNestsSpecialistsUnderTheLead(t *testing.T) {
	s, h, alpha := positionsState(t, "lead", "aplain", "crew", "lead", "spec1", "spec2", "zed")
	for _, n := range []string{"spec2", "spec1"} {
		if err := h.ws.AddSpecialist(alpha.ID, n); err != nil {
			t.Fatal(err)
		}
	}
	s.reloadProjectInMemory(alpha.ID)
	s.agents.Crews = map[string]crew.Lead{
		"spec1": {Workers: []crew.Worker{worker("w1", "run it", false, crew.Report{})}},
		"crew":  {Workers: []crew.Worker{worker("w2", "other", false, crew.Report{})}},
	}
	openCrew(s, "claude:spec1")
	openCrew(s, "claude:crew")
	var got []string
	for _, r := range s.AgentRows() {
		if r.ProjectID == alpha.ID && !r.Head && r.Key != "" {
			got = append(got, r.Indent+"|"+r.Key)
		}
	}
	want := []string{
		"|claude:lead",
		"  |claude:spec1",
		"    ↳ |" + workersKey("claude:spec1"),
		"    ↳ |worker:spec1:w1",
		"  |claude:spec2",
		"  |claude:aplain",
		"  |claude:crew",
		"    ↳ |" + workersKey("claude:crew"),
		"    ↳ |worker:crew:w2",
		"  |claude:zed",
	}
	if len(got) != len(want) {
		t.Fatalf("list:\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("line %d: %q, want %q", i+1, got[i], want[i])
		}
	}
}

// The team file marks the lead and the specialists.
func TestTeamFileMarksEachPosition(t *testing.T) {
	s, h, alpha := positionsState(t, "boss", "boss", "exp", "other")
	if err := h.ws.AddSpecialist(alpha.ID, "exp"); err != nil {
		t.Fatal(err)
	}
	s.reloadProjectInMemory(alpha.ID)
	s.team.members = map[string][]teamAgent{alpha.ID: {{Name: "boss", Message: "boss-msg"}, {Name: "exp"}, {Name: "other"}}}
	text := s.teamText(alpha.ID)
	for _, want := range []string{"- boss [lead] (message it as boss-msg): ", "- exp [specialist] (message it as exp): ", "- other (message it as other): "} {
		if !strings.Contains(text, want+workspace.NoDescription+"\n") {
			t.Errorf("team file lacks %q:\n%s", want, text)
		}
	}
}

// A start gets its position's text through the view: the lead gets the lead
// prompt from the setting (once, also when its identity loads that file or is
// a variant of it); a specialist and a plain agent never do.
func TestStartsGetTheLeadPromptOnlyAsLead(t *testing.T) {
	r := newBranchRig(t, tree.RuntimeClaude)
	ws := r.h.ws
	r.h.home = t.TempDir()
	leadPrompt := filepath.Join(r.h.home, ".claude", "lead-prompt.md")
	if err := os.MkdirAll(filepath.Dir(leadPrompt), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(leadPrompt, []byte("LEAD PROMPT WORDS\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ws.SetProjectLead(r.alpha.ID, "plan"); err != nil {
		t.Fatal(err)
	}
	if err := ws.AddSpecialist(r.alpha.ID, "spec"); err != nil {
		t.Fatal(err)
	}
	start := func(opts tmuxdesk.StartOptions) string {
		t.Helper()
		opts.Dir = r.alpha.Path
		r.run(t, r.s.startAgentWith(opts, r.alpha.ID, "", false, ""))
		return readText(t, r.opts[len(r.opts)-1].PromptFile)
	}
	if got := start(tmuxdesk.StartOptions{Name: "plan"}); strings.Count(got, "LEAD PROMPT WORDS") != 1 || !strings.Contains(got, "You are this project's lead") {
		t.Errorf("lead:\n%s", got)
	}
	if got := start(tmuxdesk.StartOptions{Name: "plan", PromptFile: leadPrompt}); strings.Count(got, "LEAD PROMPT WORDS") != 1 {
		t.Errorf("lead whose identity loads the file:\n%s", got)
	}
	// A variant of the Lead identity: its copy in roles/.prompts holds the
	// lead prompt already.
	if err := os.MkdirAll(filepath.Dir(ws.RolePromptCopy("lead.md")), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ws.RolePath("lead.md"), []byte("---\nname: Lead\nkind: agent\nbackend: claudecode\nprompt_file: ~/.claude/lead-prompt.md\n---\nMore.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ws.RolePromptCopy("lead.md"), []byte("LEAD PROMPT WORDS\n\nMore.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := start(tmuxdesk.StartOptions{Name: "plan", PromptFile: ws.RolePromptCopy("lead.md")}); strings.Count(got, "LEAD PROMPT WORDS") != 1 {
		t.Errorf("lead variant:\n%s", got)
	}
	if got := start(tmuxdesk.StartOptions{Name: "spec"}); strings.Contains(got, "LEAD PROMPT WORDS") || !strings.Contains(got, "You are a specialist in") {
		t.Errorf("specialist:\n%s", got)
	}
	if got := start(tmuxdesk.StartOptions{Name: "other"}); strings.Contains(got, "LEAD PROMPT WORDS") || strings.Contains(got, "specialist in") {
		t.Errorf("plain:\n%s", got)
	}
	// The setting names another file: that one is added.
	other := filepath.Join(t.TempDir(), "mine.md")
	if err := os.WriteFile(other, []byte("MY OWN LEAD WORDS\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws.Home(), "settings.json"), []byte(`{"lead_prompt_file": "`+other+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := start(tmuxdesk.StartOptions{Name: "plan"}); !strings.Contains(got, "MY OWN LEAD WORDS") || strings.Contains(got, "LEAD PROMPT WORDS") {
		t.Errorf("lead with the setting changed:\n%s", got)
	}
}

// :restart hands back the composed file of a Lead-variant lead, and this
// window may have no record of its identity (another project's agent): the
// lead prompt is still added once, not twice (the review's repro).
func TestVariantLeadRestartWithoutARecordGetsTheLeadPromptOnce(t *testing.T) {
	r := newBranchRig(t, tree.RuntimeClaude)
	ws := r.h.ws
	r.h.home = t.TempDir()
	leadPrompt := filepath.Join(r.h.home, ".claude", "lead-prompt.md")
	if err := os.MkdirAll(filepath.Dir(leadPrompt), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(leadPrompt, []byte("LEAD PROMPT WORDS\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ws.SetProjectLead(r.alpha.ID, "plan"); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(ws.RolePromptCopy("lead.md")), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ws.RolePath("lead.md"), []byte("---\nname: Lead\nkind: agent\nbackend: claudecode\nprompt_file: ~/.claude/lead-prompt.md\n---\nMore.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ws.RolePromptCopy("lead.md"), []byte("LEAD PROMPT WORDS\n\nMore.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	r.run(t, r.s.startAgentWith(tmuxdesk.StartOptions{Name: "plan", Dir: r.alpha.Path, PromptFile: ws.RolePromptCopy("lead.md")}, r.alpha.ID, "", false, ""))
	first := r.opts[len(r.opts)-1].PromptFile
	if got := readText(t, first); strings.Count(got, "LEAD PROMPT WORDS") != 1 {
		t.Fatalf("start:\n%s", got)
	}
	again := optsOf(r.s.briefed(tmuxdesk.StartOptions{Program: tmuxdesk.ProgramClaude, Name: "plan", PromptFile: first, Resume: "x", Dir: r.alpha.Path}, ""))
	if got := readText(t, again.PromptFile); strings.Count(got, "LEAD PROMPT WORDS") != 1 || !strings.Contains(got, "More.") {
		t.Errorf("restart:\n%s", got)
	}
	// The same agent made a specialist: position wins, only its own lines stay.
	if err := ws.SwapProjectLead(r.alpha.ID, "boss", "plan"); err != nil {
		t.Fatal(err)
	}
	spec := optsOf(r.s.briefed(tmuxdesk.StartOptions{Program: tmuxdesk.ProgramClaude, Name: "plan", PromptFile: again.PromptFile, Resume: "x", Dir: r.alpha.Path}, ""))
	if got := readText(t, spec.PromptFile); strings.Contains(got, "LEAD PROMPT WORDS") || !strings.HasPrefix(got, "More.\n\nYou are a specialist in") {
		t.Errorf("demoted lead:\n%s", got)
	}
}

// y after another window changed the lead changes nothing and says why.
func TestLeadSwapRefusedWhenTheLeadChangedMeanwhile(t *testing.T) {
	s, h, alpha := positionsState(t, "a", "a", "b", "c")
	s.agents.CursorKey = "claude:b"
	s.SetProjectLead()
	if err := h.ws.SetProjectLead(alpha.ID, "c"); err != nil { // another window
		t.Fatal(err)
	}
	s.AnswerQuestion("y")
	if p := storedProject(t, h.ws, alpha.ID); p.Lead != "c" || len(p.Specialists) != 0 {
		t.Errorf("changed: %+v", p)
	}
	if !strings.Contains(h.notice, "changed since you were asked (c leads it now)") {
		t.Errorf("notice %q", h.notice)
	}
}

// With the lead's row not on the list, the specialists are not indented.
func TestSpecialistsNotIndentedWithoutTheLeadRow(t *testing.T) {
	s, h, alpha := positionsState(t, "gone", "spec", "zed")
	if err := h.ws.AddSpecialist(alpha.ID, "spec"); err != nil {
		t.Fatal(err)
	}
	s.reloadProjectInMemory(alpha.ID)
	if row := findRow(t, s, "claude:spec"); row.Indent != "" {
		t.Errorf("indent %q", row.Indent)
	}
}
