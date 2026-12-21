package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// projectOf reads a project back from projects.json.
func projectOf(t *testing.T, w *Workspace, id string) Project {
	t.Helper()
	p, ok, err := w.ProjectByID(id)
	if err != nil || !ok {
		t.Fatalf("project %s: %v %v", id, ok, err)
	}
	return p
}

// A project has one lead: a swap makes the new agent the lead and the old
// lead a specialist, in one save, and swapping back moves them again.
func TestSwapProjectLeadKeepsOneLead(t *testing.T) {
	w, p := briefProject(t)
	if err := w.SwapProjectLead(p.ID, "first", ""); err != nil { // no lead yet: just the lead
		t.Fatal(err)
	}
	if got := projectOf(t, w, p.ID); got.Lead != "first" || len(got.Specialists) != 0 {
		t.Fatalf("first lead: %+v", got)
	}
	if err := w.SwapProjectLead(p.ID, "second", "first"); err != nil {
		t.Fatal(err)
	}
	got := projectOf(t, w, p.ID)
	if got.Lead != "second" || !slices.Equal(got.Specialists, []string{"first"}) {
		t.Fatalf("after the swap: lead %q, specialists %q", got.Lead, got.Specialists)
	}
	if err := w.SwapProjectLead(p.ID, "first", "second"); err != nil {
		t.Fatal(err)
	}
	got = projectOf(t, w, p.ID)
	if got.Lead != "first" || !slices.Equal(got.Specialists, []string{"second"}) {
		t.Errorf("swapped back: lead %q, specialists %q", got.Lead, got.Specialists)
	}
	// SetProjectLead on a specialist takes it off the specialists: one position each.
	if err := w.SetProjectLead(p.ID, "second"); err != nil {
		t.Fatal(err)
	}
	if got = projectOf(t, w, p.ID); got.Lead != "second" || len(got.Specialists) != 0 {
		t.Errorf("a specialist made lead is still listed: %+v", got)
	}
}

// Marking a specialist is refused without a lead and on the lead itself; a
// second mark changes nothing; names follow SameAgentName and survive a
// reload; taking one back that is not a specialist is refused.
func TestSpecialistMarkingAndRefusals(t *testing.T) {
	w, p := briefProject(t)
	if err := w.AddSpecialist(p.ID, "exp"); err == nil || !strings.Contains(err.Error(), "no lead") {
		t.Errorf("no lead: %v", err)
	}
	if err := w.SetProjectLead(p.ID, "boss"); err != nil {
		t.Fatal(err)
	}
	if err := w.AddSpecialist(p.ID, "boss"); err == nil || !strings.Contains(err.Error(), "is the lead") {
		t.Errorf("the lead itself: %v", err)
	}
	if err := w.AddSpecialist(p.ID, "lit.search"); err != nil {
		t.Fatal(err)
	}
	if err := w.AddSpecialist(p.ID, "lit-search"); err != nil { // the same agent by the name rules
		t.Fatal(err)
	}
	got := projectOf(t, w, p.ID)
	if !slices.Equal(got.Specialists, []string{"lit.search"}) || !got.IsSpecialist("lit-search") || got.IsSpecialist("boss") || got.IsSpecialist("other") {
		t.Fatalf("specialists %q", got.Specialists)
	}
	if err := w.AddSpecialist(PersonalID, "x"); err == nil {
		t.Error("Personal took a specialist")
	}
	if err := w.RemoveSpecialist(p.ID, "other"); err == nil || !strings.Contains(err.Error(), "not a specialist") {
		t.Errorf("not a specialist: %v", err)
	}
	if err := w.RemoveSpecialist(p.ID, "lit-search"); err != nil {
		t.Fatal(err)
	}
	if got := projectOf(t, w, p.ID); len(got.Specialists) != 0 {
		t.Errorf("still listed: %q", got.Specialists)
	}
	// Without a lead a listed name counts for nothing.
	if (Project{Specialists: []string{"a"}}).IsSpecialist("a") {
		t.Error("a project without a lead has a specialist")
	}
}

// The prompt text of each position: the lead gets the lead prompt once, its
// specialists named by the team file, the identities with their files, its
// rulebook and the report shape; a specialist gets its own lines and never
// the lead prompt; anyone else keeps the reader's line.
func TestPositionPromptText(t *testing.T) {
	w, p := briefProject(t)
	writeRole(t, w, "exp.md", "---\nname: Experimenter\nkind: agent\nbackend: claudecode\n---\nRun experiments.\n")
	writeRole(t, w, "lit.md", "---\nname: Literature\nkind: headless\nbackend: claudecode\n---\nRead papers.\n")
	writeRole(t, w, "rev.md", "---\nname: Reviewer\nkind: review\nbackend: claudecode\n---\nReview.\n")
	leadPrompt := filepath.Join(t.TempDir(), "lead-prompt.md")
	if err := os.WriteFile(leadPrompt, []byte("LEAD PROMPT WORDS\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	role := filepath.Join(t.TempDir(), "role.md")
	if err := os.WriteFile(role, []byte("Role words.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := w.SetProjectLead(p.ID, "boss"); err != nil {
		t.Fatal(err)
	}
	if err := w.AddSpecialist(p.ID, "exp"); err != nil {
		t.Fatal(err)
	}
	pos := Positions{LeadPrompt: leadPrompt}
	compose := func(agent, base string, pos Positions) string {
		t.Helper()
		path, changed, err := w.ComposeAgentPromptWith(p.ID, agent, base, true, pos)
		if err != nil || !changed {
			t.Fatalf("%s: %v %v", agent, changed, err)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}

	lead := compose("boss", role, pos)
	for _, want := range []string{
		"Role words.\n\nLEAD PROMPT WORDS\n\nYou are this project's lead",
		"Your specialists are the agents marked [specialist] in the team file at " + w.TeamPath(p.ID) + "; message each by the name on its line (read the file again when a message does not reach it).",
		"- Experimenter: " + w.RolePath("exp.md"),
		"- Literature: " + w.RolePath("lit.md"),
		"read that identity's file first",
		"Follow the \"Rules for the lead\" section of your brief.",
		"DONE or BLOCKED, what changed, the check output, where the files are; at most about ten lines",
		"You are the owner's one contact for this project.",
		"Never send the owner to another agent's window.",
		"specialists own the records of their own work",
		"propose changes by pull request, never edit them directly",
	} {
		if !strings.Contains(lead, want) {
			t.Errorf("lead text lacks %q:\n%s", want, lead)
		}
	}
	if strings.Count(lead, "LEAD PROMPT WORDS") != 1 || strings.Contains(lead, "Reviewer") || strings.Contains(lead, "Your rules:") {
		t.Errorf("lead text:\n%s", lead)
	}
	// The identity already loads the lead prompt (as its own file, or as the
	// prompt_file of a variant): not added a second time.
	if got := compose("boss", leadPrompt, pos); strings.Count(got, "LEAD PROMPT WORDS") != 1 {
		t.Errorf("lead prompt as the identity's file, doubled:\n%s", got)
	}
	variant := pos
	variant.IdentityPrompt = leadPrompt
	if got := compose("boss", role, variant); strings.Contains(got, "LEAD PROMPT WORDS") {
		t.Errorf("lead prompt added over an identity that loads it:\n%s", got)
	}
	// A lead prompt that can't be read is left out, and the lead still starts.
	gone := pos
	gone.LeadPrompt = filepath.Join(t.TempDir(), "missing.md")
	if got := compose("boss", role, gone); !strings.Contains(got, "You are this project's lead") {
		t.Errorf("missing lead prompt: %s", got)
	}

	spec := compose("exp", role, pos)
	for _, want := range []string{
		"You are a specialist in " + p.Name + ". Your lead is the agent marked [lead] in the team file at " + w.TeamPath(p.ID) + "; message it by the name on that line, and read the file again whenever a message does not reach it (the name changes when an agent restarts).",
		"report results to it",
		"Ask the lead first",
		"Anything you need from the owner goes to your lead, not to the owner",
		"counts as the owner's, unless the project's CLAUDE.md says otherwise",
		"propose changes through the lead",
		"own worker subagents",
		"When the owner talks to you directly",
		"never edit it",
		w.BriefPath(p.ID),
	} {
		if !strings.Contains(spec, want) {
			t.Errorf("specialist text lacks %q:\n%s", want, spec)
		}
	}
	if strings.Contains(spec, "LEAD PROMPT WORDS") || strings.Contains(spec, "You are this project's lead") || strings.Contains(spec, "shared brief at") {
		t.Errorf("specialist text:\n%s", spec)
	}

	plain := compose("plain", "", pos)
	if !strings.HasPrefix(plain, "This project has a shared brief at ") || strings.Contains(plain, "LEAD PROMPT WORDS") || strings.Contains(plain, "specialist in") {
		t.Errorf("plain text:\n%s", plain)
	}
}

// The default rulebook: a new brief carries it under its own heading; an
// existing brief is never rewritten, and a brief without the section gives
// the lead the default text in its lines instead.
func TestLeadRulebookDefaultOnlyWithoutTheSection(t *testing.T) {
	w, p := briefProject(t)
	if err := w.SetProjectLead(p.ID, "boss"); err != nil {
		t.Fatal(err)
	}
	b, err := w.ReadBrief(p.ID)
	if err != nil || !strings.Contains(b.Text, "## Rules for the lead\n\n"+DefaultLeadRules) || b.Written {
		t.Fatalf("new brief: written %v, %q, %v", b.Written, b.Text, err)
	}
	leadText := func() string {
		t.Helper()
		path, _, err := w.ComposeAgentPromptWith(p.ID, "boss", "", false, Positions{})
		if err != nil {
			t.Fatal(err)
		}
		data, _ := os.ReadFile(path)
		return string(data)
	}
	if got := leadText(); strings.Contains(got, DefaultLeadRules) || !strings.Contains(got, "\"Rules for the lead\" section") {
		t.Errorf("with the section:\n%s", got)
	}
	// The default is conservative: pull requests are opened, never merged
	// without the owner's OK; a project's brief may carry its own rules.
	for _, want := range []string{"Open pull requests", "never merge one without the owner's OK", "Ask the owner first about scope changes, anything that costs money, and deleting data"} {
		if !strings.Contains(DefaultLeadRules, want) {
			t.Errorf("default rules lack %q", want)
		}
	}
	if strings.Contains(strings.ToLower(DefaultLeadRules), "research") || strings.Contains(DefaultLeadRules, "Merge a pull request yourself") {
		t.Errorf("the default still has the old policy: %q", DefaultLeadRules)
	}
	old := "# Brief\n\n## Goal\n\nShip it.\n"
	if err := os.WriteFile(w.BriefPath(p.ID), []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := leadText(); !strings.Contains(got, "Your rules: "+DefaultLeadRules) {
		t.Errorf("without the section:\n%s", got)
	}
	if data, _ := os.ReadFile(w.BriefPath(p.ID)); string(data) != old {
		t.Errorf("the brief was rewritten: %q", data)
	}
	own := old + "\n## Rules for the lead\n\nAsk me about everything.\n"
	if err := os.WriteFile(w.BriefPath(p.ID), []byte(own), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := leadText(); strings.Contains(got, DefaultLeadRules) {
		t.Errorf("the default over the owner's own rules:\n%s", got)
	}
	// Nobody else gets a rulebook.
	path, _, _ := w.ComposeAgentPromptWith(p.ID, "plain", "", false, Positions{})
	if data, _ := os.ReadFile(path); strings.Contains(string(data), "Rules for the lead") || strings.Contains(string(data), DefaultLeadRules) {
		t.Errorf("a plain agent got the rules: %s", data)
	}
}

// The team file marks each line's position, and the owner's edit is read
// back by the same marked start.
func TestTeamFileMarksPositions(t *testing.T) {
	ms := []TeamMember{
		{Name: "boss", Message: "boss-msg", Line: "runs it", Position: PositionLead},
		{Name: "exp", Message: "exp-msg", Line: "experiments", Position: PositionSpecialist},
		{Name: "plain", Line: "helps"},
		{Name: "odd", Line: "x", Position: "]injected["},
	}
	text := RenderTeam("alpha", ms)
	lines := strings.Split(text, "\n")
	var got []string
	for _, l := range lines {
		if strings.HasPrefix(l, "- ") {
			got = append(got, l)
		}
	}
	want := []string{
		"- boss [lead] (message it as boss-msg): runs it",
		"- exp [specialist] (message it as exp-msg): experiments",
		"- odd (message it as odd): x",
		"- plain (message it as plain): helps",
	}
	if !slices.Equal(got, want) {
		t.Errorf("lines:\n%q\nwant\n%q", got, want)
	}
	edited := strings.Replace(text, "runs it", "leads the work", 1)
	if back := ParseTeamEdit(edited, ms); back["boss"] != "leads the work" || back["exp"] != "experiments" {
		t.Errorf("read back %q", back)
	}
}

// The swap applies only while the lead is still the one the owner was asked
// about: another window's change in between leaves everything as it is.
func TestSwapRefusedWhenTheLeadChangedSinceTheQuestion(t *testing.T) {
	w, p := briefProject(t)
	if err := w.SetProjectLead(p.ID, "a"); err != nil {
		t.Fatal(err)
	}
	if err := w.SetProjectLead(p.ID, "c"); err != nil { // another window, after the question about a
		t.Fatal(err)
	}
	if err := w.SwapProjectLead(p.ID, "b", "a"); !errors.Is(err, ErrLeadChanged) {
		t.Fatalf("err %v", err)
	}
	if got := projectOf(t, w, p.ID); got.Lead != "c" || len(got.Specialists) != 0 {
		t.Errorf("changed: %+v", got)
	}
	if err := w.ClearProjectLead(p.ID); err != nil {
		t.Fatal(err)
	}
	if err := w.SwapProjectLead(p.ID, "b", "c"); !errors.Is(err, ErrLeadChanged) {
		t.Errorf("unled since: %v", err)
	}
	if got := projectOf(t, w, p.ID); got.Lead != "" {
		t.Errorf("changed: %+v", got)
	}
	if err := w.SwapProjectLead(p.ID, "b", ""); err != nil || projectOf(t, w, p.ID).Lead != "b" {
		t.Errorf("no lead as asked: %v", err)
	}
}

// Position text never carries a message name (they change when an agent
// restarts, and the prompt is only composed at a start): it points at the team
// file, which must exist when the text is composed, with or without the team
// lines.
func TestPositionTextPointsToTheTeamFileNotMessageNames(t *testing.T) {
	w, p := briefProject(t)
	if err := w.SetProjectLead(p.ID, "boss"); err != nil {
		t.Fatal(err)
	}
	if err := w.AddSpecialist(p.ID, "exp"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(w.TeamPath(p.ID)); err == nil {
		t.Fatal("the team file exists before anything is composed")
	}
	for _, team := range []bool{false, true} {
		for _, agent := range []string{"boss", "exp"} {
			os.Remove(w.TeamPath(p.ID))
			path, changed, err := w.ComposeAgentPromptWith(p.ID, agent, "", team, Positions{})
			if err != nil || !changed {
				t.Fatalf("%s team=%v: %v %v", agent, team, changed, err)
			}
			if _, err := os.Stat(w.TeamPath(p.ID)); err != nil {
				t.Errorf("%s team=%v: the team file is missing when the text is composed: %v", agent, team, err)
			}
			// The file says the current message names; none of them may be in the text.
			if err := w.WriteTeam(p.ID, RenderTeam(p.Name, []TeamMember{
				{Name: "boss", Message: "boss-fd", Line: "leads", Position: PositionLead},
				{Name: "exp", Message: "exp-fc", Line: "runs", Position: PositionSpecialist},
			})); err != nil {
				t.Fatal(err)
			}
			data, _ := os.ReadFile(path)
			got := string(data)
			if !strings.Contains(got, w.TeamPath(p.ID)) {
				t.Errorf("%s team=%v: no team file path:\n%s", agent, team, got)
			}
			for _, name := range []string{"boss-fd", "exp-fc", "ListAgents", "message it as boss", "message it as exp"} {
				if strings.Contains(got, name) {
					t.Errorf("%s team=%v: text has %q:\n%s", agent, team, name, got)
				}
			}
		}
	}
}

// Position wins over identity: a specialist whose identity loads the lead
// prompt (directly, or as a variant's prompt_file) gets the identity's own
// lines only; the lead prompt is read at most 64 KiB; the Lead and Fold
// identities are never asked for as specialists.
func TestSpecialistDropsTheLeadPromptOfItsIdentity(t *testing.T) {
	w, p := briefProject(t)
	writeRole(t, w, "lead.md", "---\nname: Lead\nkind: agent\nbackend: claudecode\n---\nx\n")
	writeRole(t, w, "fold.md", "---\nname: Fold\nkind: headless\nbackend: claudecode\n---\nx\n")
	writeRole(t, w, "exp.md", "---\nname: Experimenter\nkind: agent\nbackend: claudecode\n---\nx\n")
	dir := t.TempDir()
	leadPrompt := filepath.Join(dir, "lead-prompt.md")
	if err := os.WriteFile(leadPrompt, []byte("LEAD PROMPT WORDS\n"+strings.Repeat("y", 100<<10)+"END\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	variantCopy := filepath.Join(dir, "variant.md")
	if err := os.WriteFile(variantCopy, []byte("LEAD PROMPT WORDS\n\nOwn lines.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := w.SetProjectLead(p.ID, "boss"); err != nil {
		t.Fatal(err)
	}
	if err := w.AddSpecialist(p.ID, "exp"); err != nil {
		t.Fatal(err)
	}
	read := func(agent, base string, pos Positions) string {
		t.Helper()
		pos.LeadPrompt = leadPrompt
		path, _, err := w.ComposeAgentPromptWith(p.ID, agent, base, false, pos)
		if err != nil {
			t.Fatal(err)
		}
		data, _ := os.ReadFile(path)
		return string(data)
	}
	if got := read("exp", leadPrompt, Positions{}); strings.Contains(got, "LEAD PROMPT WORDS") || !strings.HasPrefix(got, "You are a specialist in") {
		t.Errorf("specialist on the lead prompt itself:\n%.300s", got)
	}
	got := read("exp", variantCopy, Positions{IdentityPrompt: leadPrompt, IdentityBody: "Own lines."})
	if strings.Contains(got, "LEAD PROMPT WORDS") || !strings.HasPrefix(got, "Own lines.\n\nYou are a specialist in") {
		t.Errorf("specialist on a Lead variant:\n%.300s", got)
	}
	lead := read("boss", "", Positions{})
	if !strings.Contains(lead, "LEAD PROMPT WORDS") || strings.Contains(lead, "END") || len(lead) > 70<<10 {
		t.Errorf("lead prompt not capped: %d bytes", len(lead))
	}
	if strings.Contains(lead, "- Lead:") || strings.Contains(lead, "- Fold:") || !strings.Contains(lead, "- Experimenter:") {
		t.Errorf("identities in:\n%s", lead[strings.Index(lead, "You can start"):])
	}
}

// The owner's edited line is found with the mark, without it, or with the
// other position's mark.
func TestTeamEditIgnoresThePositionMark(t *testing.T) {
	ms := []TeamMember{{Name: "exp", Message: "exp-msg", Position: PositionSpecialist}}
	for _, line := range []string{
		"- exp [specialist] (message it as exp-msg): mine",
		"- exp (message it as exp-msg): mine",
		"- exp [lead] (message it as exp-msg): mine",
	} {
		if got := ParseTeamEdit("# Team: a\n\n"+line+"\n", ms); got["exp"] != "mine" {
			t.Errorf("%q read back %q", line, got)
		}
	}
	if got := ParseTeamEdit("- exp [boss] (message it as exp-msg): mine\n", ms); len(got) != 0 {
		t.Errorf("a made-up mark matched: %q", got)
	}
}

// A first start of an approved specialist (the flag set, no mark on the project
// yet) composes what a later restart composes: position wins over identity, and
// the team file is made with the Team file setting off.
func TestFirstStartOfASpecialistComposesLikeALaterStart(t *testing.T) {
	w, p := briefProject(t)
	if err := w.SetProjectLead(p.ID, "boss"); err != nil {
		t.Fatal(err)
	}
	leadPrompt := filepath.Join(t.TempDir(), "lead-prompt.md")
	if err := os.WriteFile(leadPrompt, []byte("LEAD PROMPT WORDS\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	compose := func(agent string, pos Positions) string {
		t.Helper()
		pos.LeadPrompt = leadPrompt
		path, _, err := w.ComposeAgentPromptWith(p.ID, agent, leadPrompt, false, pos)
		if err != nil {
			t.Fatal(err)
		}
		data, _ := os.ReadFile(path)
		return string(data)
	}
	first := compose("exp", Positions{IdentityPrompt: leadPrompt, Specialist: true})
	if strings.Contains(first, "LEAD PROMPT WORDS") || !strings.HasPrefix(first, "You are a specialist in") {
		t.Errorf("first start on an identity that names the lead prompt:\n%.300s", first)
	}
	if _, err := os.Stat(w.TeamPath(p.ID)); err != nil {
		t.Errorf("a first start with the team lines off made no team file: %v", err)
	}
	if err := w.AddSpecialist(p.ID, "exp"); err != nil {
		t.Fatal(err)
	}
	if later := compose("exp", Positions{IdentityPrompt: leadPrompt}); later != first {
		t.Errorf("a later start differs from the first:\n%.300s\n----\n%.300s", later, first)
	}
}
