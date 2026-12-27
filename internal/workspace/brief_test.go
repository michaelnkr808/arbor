package workspace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func briefProject(t *testing.T) (*Workspace, Project) {
	t.Helper()
	w := newWS(t)
	p, err := w.AddProject(mkdir(t, "proj"))
	if err != nil {
		t.Fatal(err)
	}
	return w, p
}

func TestLeadIsStoredAndReloaded(t *testing.T) {
	w, p := briefProject(t)
	if err := w.SetProjectLead(p.ID, "  plan "); err != nil {
		t.Fatal(err)
	}
	// a second Workspace over the same home sees it
	again := Open(w.Home())
	got, ok, err := again.ProjectByID(p.ID)
	if err != nil || !ok || got.Lead != "plan" {
		t.Fatalf("reloaded %+v ok=%v err=%v", got, ok, err)
	}
	list, _ := again.ListProjects()
	if list[1].Lead != "plan" {
		t.Errorf("ListProjects lead = %q", list[1].Lead)
	}
	// replaced, then cleared
	if err := w.SetProjectLead(p.ID, "other"); err != nil {
		t.Fatal(err)
	}
	if got, _, _ := w.ProjectByID(p.ID); got.Lead != "other" {
		t.Errorf("lead = %q", got.Lead)
	}
	if err := w.ClearProjectLead(p.ID); err != nil {
		t.Fatal(err)
	}
	if got, _, _ := w.ProjectByID(p.ID); got.Lead != "" {
		t.Errorf("lead = %q after clearing", got.Lead)
	}
	if _, err := os.Stat(w.BriefPath(p.ID)); err != nil {
		t.Errorf("clearing the lead removed the brief: %v", err)
	}
	for _, bad := range []struct{ id, name string }{{PersonalID, "x"}, {"nope", "x"}, {p.ID, "  "}} {
		if err := w.SetProjectLead(bad.id, bad.name); err == nil {
			t.Errorf("SetProjectLead(%q, %q) was accepted", bad.id, bad.name)
		}
	}
	// the stored JSON carries no lead key for a project without one
	data, _ := os.ReadFile(filepath.Join(w.Home(), "projects.json"))
	if strings.Contains(string(data), `"lead"`) {
		t.Errorf("projects.json still has a lead: %s", data)
	}
}

func TestBriefTemplateCreatedOnceAndNeverOverwritten(t *testing.T) {
	w, p := briefProject(t)
	path := w.BriefPath(p.ID)
	if path != filepath.Join(w.Home(), "projects", p.ID, "brief.md") {
		t.Errorf("path %s", path)
	}
	if _, err := os.Stat(path); err == nil {
		t.Fatal("the brief exists before a lead is set")
	}
	if err := w.SetProjectLead(p.ID, "plan"); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(path)
	if string(got) != BriefTemplate {
		t.Fatalf("template = %q", got)
	}
	for _, h := range []string{"## Goal", "## Decided", "## In flight (who is doing what)", "## Open questions"} {
		if !strings.Contains(string(got), h) {
			t.Errorf("template has no %q", h)
		}
	}
	b, _ := w.ReadBrief(p.ID)
	if b.Written || b.Mod.IsZero() {
		t.Errorf("template read as %+v", b)
	}
	// the lead writes it; changing or setting the lead again leaves it alone
	if err := os.WriteFile(path, []byte("# Brief\n\n## Goal\nShip.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := w.SetProjectLead(p.ID, "plan2"); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); !strings.Contains(string(got), "Ship.") {
		t.Errorf("the brief was overwritten: %q", got)
	}
	if b, _ := w.ReadBrief(p.ID); !b.Written {
		t.Errorf("written brief read as %+v", b)
	}
	if b, err := w.ReadBrief("none"); err != nil || b.Written || b.Text != "" {
		t.Errorf("a missing brief read as %+v err=%v", b, err)
	}
}

func TestComposeBriefPromptLeadReaderPlainAndRole(t *testing.T) {
	w, p := briefProject(t)
	role := filepath.Join(t.TempDir(), "role.md")
	if err := os.WriteFile(role, []byte("You are the planner.\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// No lead: nothing changes, nothing is written.
	got, changed, err := w.ComposeBriefPrompt(p.ID, "plan", role)
	if err != nil || changed || got != role {
		t.Fatalf("without a lead: %q %v %v", got, changed, err)
	}
	if _, err := os.Stat(filepath.Join(w.Home(), "projects", p.ID)); err == nil {
		t.Error("something was created for a project without a lead")
	}
	if got, changed, _ := w.ComposeBriefPrompt(PersonalID, "plan", ""); changed || got != "" {
		t.Errorf("Personal: %q %v", got, changed)
	}

	if err := w.SetProjectLead(p.ID, "plan"); err != nil {
		t.Fatal(err)
	}
	brief := w.BriefPath(p.ID)
	read := func(path string) string {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	inHome := func(path string) {
		if !strings.HasPrefix(path, w.Home()+string(filepath.Separator)) {
			t.Errorf("%s is outside Arbor's home", path)
		}
	}

	// The lead, with a role prompt: the role first, then the lead's lines.
	path, changed, err := w.ComposeBriefPrompt(p.ID, "plan", role)
	if err != nil || !changed {
		t.Fatalf("lead: %v %v", changed, err)
	}
	inHome(path)
	wantLead := "You are the planner.\n\nYou are this project's lead and you own its brief at " + brief + ". Keep it current and short (aim for under 40 lines): the goal, what's decided, what's in flight and who is doing what, open questions. Update it whenever plans change or a handoff lands. The other agents in this project read it when they start.\n\n" +
		LeadPositionLines(w.TeamPath(p.ID), nil, nil, true, arborExecutable()) + "\n"
	if got := read(path); got != wantLead {
		t.Errorf("lead file:\n%q\nwant\n%q", got, wantLead)
	}

	// A reader with a role prompt.
	rpath, _, err := w.ComposeBriefPrompt(p.ID, "impl", role)
	if err != nil {
		t.Fatal(err)
	}
	inHome(rpath)
	wantReader := "You are the planner.\n\nThis project has a shared brief at " + brief + ", kept by the project lead (plan). Read it before you start and when you pick up new work. Send anything the lead should add to the lead; don't edit the brief yourself. Your lead is plan: report your results to it in a short fixed shape: DONE or BLOCKED, what changed, the check output, where the files are; at most about ten lines.\n"
	if got := read(rpath); got != wantReader {
		t.Errorf("reader file:\n%q\nwant\n%q", got, wantReader)
	}
	if rpath == path {
		t.Error("the lead and a reader share one file")
	}

	// A plain agent (no role): just the lines. The role file itself is untouched.
	ppath, changed, err := w.ComposeBriefPrompt(p.ID, "plain", "")
	if err != nil || !changed {
		t.Fatalf("plain: %v %v", changed, err)
	}
	if got := read(ppath); got != wantReader[len("You are the planner.\n\n"):] {
		t.Errorf("plain file: %q", got)
	}
	if got := read(role); got != "You are the planner.\n" {
		t.Errorf("the role's own prompt changed: %q", got)
	}

	// A tmux-style spelling of the lead's name is still the lead.
	if !SameAgentName("my.lead", "my-lead") {
		t.Error("my.lead and my-lead are one name")
	}

	// A change of lead shows up the next time the file is composed.
	if err := w.SetProjectLead(p.ID, "impl"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := w.ComposeBriefPrompt(p.ID, "impl", role); err != nil {
		t.Fatal(err)
	}
	if got := read(rpath); !strings.Contains(got, "You are this project's lead") {
		t.Errorf("impl is the lead now: %q", got)
	}

	// A role file that vanished is an error, not a silently thinner prompt.
	if err := os.Remove(role); err != nil {
		t.Fatal(err)
	}
	if _, _, err := w.ComposeBriefPrompt(p.ID, "impl", role); err == nil {
		t.Error("a missing role prompt was ignored")
	}

	// Clearing the lead: nothing is added any more.
	if err := w.ClearProjectLead(p.ID); err != nil {
		t.Fatal(err)
	}
	if got, changed, _ := w.ComposeBriefPrompt(p.ID, "impl", "x"); changed || got != "x" {
		t.Errorf("after clearing: %q %v", got, changed)
	}
}

func TestComposedPromptStaysInsideHome(t *testing.T) {
	w, p := briefProject(t)
	if err := w.SetProjectLead(p.ID, "plan"); err != nil {
		t.Fatal(err)
	}
	outside := mkdir(t, "elsewhere")
	if err := os.Symlink(outside, filepath.Join(w.Home(), "projects", p.ID, "prompts")); err != nil {
		t.Skip("no symlinks here")
	}
	if _, _, err := w.ComposeBriefPrompt(p.ID, "impl", ""); err == nil {
		t.Error("a prompts folder that links outside the home was written to")
	}
	if entries, _ := os.ReadDir(outside); len(entries) != 0 {
		t.Errorf("wrote outside the home: %v", entries)
	}
}
