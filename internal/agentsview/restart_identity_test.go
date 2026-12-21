package agentsview

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// identityRig is a project with a lead ("plan") and two specialist
// identities as the owner has them: "exp", a variant of the Lead identity
// (prompt_file is the lead prompt, own lines below), and "pres", a variant of
// the Worker identity (no prompt_file). Their copies in roles/.prompts hold
// what a start is given. Nothing records which identity an agent has: the
// window adopted them, and :restart made them agents Arbor started.
type identityRig struct {
	*branchRig
	expCopy, presCopy string
}

const (
	expOwn  = "Ask me before submitting any cluster Job."
	presOwn = "You are a presentations agent."
)

func newIdentityRig(t *testing.T, specialists ...string) *identityRig {
	t.Helper()
	b := newBranchRig(t, tree.RuntimeClaude)
	ws := b.h.ws
	b.h.home = t.TempDir()
	for _, id := range []string{"sess-1", "conv"} {
		writeLines(t, filepath.Join(claudeSessionDir(b.h.home, b.alpha.Path), id+".jsonl"), `{}`)
	}
	b.s.SetOutsideOps(t.TempDir(), onlyArborRuns, nil)
	b.s.SetRestoreStart(func(_ context.Context, o tmuxdesk.StartOptions, _ int) (tmuxdesk.Started, bool, error) {
		b.opts = append(b.opts, o)
		return tmuxdesk.Started{Name: o.Name, Pane: "%5", PID: 55}, true, nil
	})
	leadPrompt := filepath.Join(b.h.home, ".claude", "lead-prompt.md")
	write := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(leadPrompt, "LEAD PROMPT WORDS\n")
	write(ws.RolePath("lead.md"), "---\nname: Lead\nkind: agent\nbackend: claudecode\nprompt_file: ~/.claude/lead-prompt.md\n---\n")
	write(ws.RolePath("worker.md"), "---\nname: Worker\nkind: headless\nbackend: claudecode\n---\nWORKER WORDS\n")
	write(ws.RolePath("exp.md"), "---\nname: exp\nvariant_of: Lead\nkind: agent\nbackend: claudecode\nprompt_file: ~/.claude/lead-prompt.md\n---\n"+expOwn+"\n")
	write(ws.RolePath("pres.md"), "---\nname: pres\nvariant_of: Worker\nkind: headless\nbackend: claudecode\n---\nWORKER WORDS\n\n"+presOwn+"\n")
	r := &identityRig{branchRig: b, expCopy: ws.RolePromptCopy("exp.md"), presCopy: ws.RolePromptCopy("pres.md")}
	write(r.expCopy, "LEAD PROMPT WORDS\n\n"+expOwn+"\n")
	write(r.presCopy, "WORKER WORDS\n\n"+presOwn+"\n")
	if err := ws.SetProjectLead(b.alpha.ID, "plan"); err != nil {
		t.Fatal(err)
	}
	for _, s := range specialists {
		if err := ws.AddSpecialist(b.alpha.ID, s); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

// conv is the conversation of an agent in these tests: one per agent name,
// so a record of one never stands for another.
func conv(name string) string {
	return "sess-" + strings.TrimSuffix(strings.TrimSuffix(name, "-2"), "-3")
}

// renameTo makes the next starts come up under another name than asked, as
// tmux does when the old name is not free (name-2); "" starts as asked.
func (r *identityRig) renameTo(name string) {
	r.s.SetBranchOps(r.g, func(_ context.Context, o tmuxdesk.StartOptions) (tmuxdesk.Started, error) {
		r.opts = append(r.opts, o)
		got := o.Name
		if name != "" {
			got = name
		}
		return tmuxdesk.Started{Name: got, Pane: "%7", PID: 4242}, nil
	})
}

func (r *identityRig) transcript(t *testing.T, id string) {
	t.Helper()
	writeLines(t, filepath.Join(claudeSessionDir(r.h.home, r.alpha.Path), id+".jsonl"), `{}`)
}

// keep is :restart of an adopted agent: the flags it was launched with,
// its identity's copy as its prompt file.
func (r *identityRig) keep(t *testing.T, name, promptFile string) tmuxdesk.StartOptions {
	t.Helper()
	r.transcript(t, conv(name))
	if _, err := r.s.ResumeKeeping(context.Background(), conv(name), r.alpha.Path, name, RestartLaunch{PromptFile: promptFile}); err != nil {
		t.Fatal(err)
	}
	return r.opts[len(r.opts)-1]
}

// own is :restart (or w) of an agent Arbor started, with no identity on record.
func (r *identityRig) own(t *testing.T, name string) tmuxdesk.StartOptions {
	t.Helper()
	return r.ownIn(t, name, conv(name))
}

func (r *identityRig) ownIn(t *testing.T, name, id string) tmuxdesk.StartOptions {
	t.Helper()
	r.transcript(t, id)
	if _, err := r.s.ResumeAgent(context.Background(), tree.RuntimeClaude, id, r.alpha.Path, name, false); err != nil {
		t.Fatal(err)
	}
	return r.opts[len(r.opts)-1]
}

func (r *identityRig) restore(t *testing.T, name string) tmuxdesk.StartOptions {
	t.Helper()
	r.transcript(t, conv(name))
	if _, err := r.s.RestoreAgent(context.Background(), RestoreSpec{ID: conv(name), Dir: r.alpha.Path, Name: name}); err != nil {
		t.Fatal(err)
	}
	return r.opts[len(r.opts)-1]
}

// wantIdentity checks a composed prompt holds the identity's own lines and the
// specialist's position lines, never the lead prompt, and that its note says
// where the identity text came from.
func wantIdentity(t *testing.T, label string, o tmuxdesk.StartOptions, own string) {
	t.Helper()
	if o.PromptFile == "" {
		t.Fatalf("%s: started with no prompt file at all", label)
	}
	text := readText(t, o.PromptFile)
	if !strings.Contains(text, own) || strings.Count(text, "You are a specialist in") != 1 {
		t.Errorf("%s: the identity's own lines or the specialist lines are wrong:\n%s", label, text)
	}
	if strings.Contains(text, "LEAD PROMPT WORDS") {
		t.Errorf("%s: a specialist got the lead prompt:\n%s", label, text)
	}
	if src, err := os.ReadFile(o.PromptFile + ".source"); err != nil || strings.TrimSpace(string(src)) == "" {
		t.Errorf("%s: the source note is empty (%v)", label, err)
	}
}

func setLeadPrompt(t *testing.T, r *identityRig, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(r.h.home, ".claude", "lead-prompt.md"), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// The owner's repro: two :restart runs in a row. The first restarts the
// adopted specialists with the flags they were launched with; the second
// finds them as agents Arbor started, with no identity on record, and used to
// start them with no prompt file at all, so the composed prompt kept only the
// position and team lines. They keep their identity: a Lead variant its own
// lines (position wins over the lead prompt), a Worker variant its whole copy.
func TestRestartTwiceKeepsASpecialistsIdentity(t *testing.T) {
	r := newIdentityRig(t, "exp", "pres")
	for _, c := range []struct{ name, copy, own string }{{"exp", r.expCopy, expOwn}, {"pres", r.presCopy, presOwn}} {
		wantIdentity(t, c.name+" first restart", r.keep(t, c.name, c.copy), c.own)
		wantIdentity(t, c.name+" second restart", r.own(t, c.name), c.own)
		wantIdentity(t, c.name+" third restart", r.own(t, c.name), c.own)
		wantIdentity(t, c.name+" restore", r.restore(t, c.name), c.own)
	}
	if !strings.Contains(r.s.roles.note, "kept the identity") {
		t.Errorf("no notice that the identity was kept: %q", r.s.roles.note)
	}
}

// A restart that gives an agent its plain name back (exp-2 comes back as exp)
// carries its specialist mark to the new name: the prompt has the specialist
// lines and the identity, and projects.json lists it under the name it runs
// as now.
func TestRestartRenameCarriesTheSpecialistMark(t *testing.T) {
	r := newIdentityRig(t, "exp-2", "pres-2")
	for _, c := range []struct{ name, copy, own string }{{"exp", r.expCopy, expOwn}, {"pres", r.presCopy, presOwn}} {
		wantIdentity(t, c.name+"-2 adopted", r.keep(t, c.name+"-2", c.copy), c.own)
		askedRecord(t, r.branchRig, c.name+"-2", c.name) // it got -2 because its name was taken
		got := r.own(t, c.name+"-2")
		if got.Name != c.name {
			t.Fatalf("%s-2 came back as %q, not its plain name", c.name, got.Name)
		}
		wantIdentity(t, c.name+" renamed", got, c.own)
		p, _, err := r.h.ws.ProjectByID(r.alpha.ID)
		if err != nil {
			t.Fatal(err)
		}
		if !p.IsSpecialist(c.name) || slices.Contains(p.Specialists, c.name+"-2") {
			t.Errorf("%s: the mark did not follow the rename: %q", c.name, p.Specialists)
		}
		wantIdentity(t, c.name+" again", r.own(t, c.name), c.own)
	}
}

// The live sequence: tmux starts the adopted agent as exp-2 (its old shell
// was not provably empty), the next :restart brings it back as exp. The
// identity is tied to the conversation, not the name it was composed under,
// so neither rename loses it, and the mark follows both.
func TestRestartUnderAnotherNameKeepsTheIdentity(t *testing.T) {
	r := newIdentityRig(t, "exp")
	r.renameTo("exp-2")
	wantIdentity(t, "adopted, started as exp-2", r.keep(t, "exp", r.expCopy), expOwn)
	if p, _, _ := r.h.ws.ProjectByID(r.alpha.ID); !p.IsSpecialist("exp-2") || p.IsSpecialist("exp") {
		t.Errorf("the mark did not follow exp to exp-2: %q", p.Specialists)
	}
	r.renameTo("")
	rec := askedRecord(t, r.branchRig, "exp-2", "exp") // its record: asked as exp, given exp-2 by the clash
	got := r.own(t, "exp-2")
	if got.Name != "exp" {
		t.Fatalf("came back as %q", got.Name)
	}
	wantIdentity(t, "back as exp", got, expOwn)
	rec.Process.TmuxSession = "exp" // its record follows it (the asked name never changes)
	r.renameTo("exp-3")
	wantIdentity(t, "restored as exp-3", r.restore(t, "exp"), expOwn)
	rec.Process.TmuxSession = "exp-3"
	r.s.syncRoles()
	r.renameTo("")
	wantIdentity(t, "exp-3 restarted", r.own(t, "exp-3"), expOwn)
	if p, _, _ := r.h.ws.ProjectByID(r.alpha.ID); !p.IsSpecialist("exp") || len(p.Specialists) != 1 {
		t.Errorf("marks: %q", p.Specialists)
	}
}

// The lead renamed by a restart stays the lead.
func TestRestartRenameCarriesTheLead(t *testing.T) {
	r := newIdentityRig(t)
	if err := r.h.ws.SetProjectLead(r.alpha.ID, "plan-2"); err != nil {
		t.Fatal(err)
	}
	askedRecord(t, r.branchRig, "plan-2", "plan") // asked as plan, given plan-2 by a clash
	if got := r.own(t, "plan-2"); got.Name != "plan" || !strings.Contains(readText(t, got.PromptFile), "You are this project's lead") {
		t.Fatalf("renamed lead: %+v", got)
	}
	if p, _, _ := r.h.ws.ProjectByID(r.alpha.ID); p.Lead != "plan" {
		t.Errorf("lead %q", p.Lead)
	}
}

// An earlier agent called exp ran with an identity; a new, plain agent that
// has the same name now (another conversation) never inherits it, though the
// old composed prompt for that name is still there.
func TestANewAgentNeverInheritsAnotherAgentsIdentity(t *testing.T) {
	r := newIdentityRig(t, "exp")
	wantIdentity(t, "the old exp", r.keep(t, "exp", r.expCopy), expOwn)
	r.s.roles.note = ""
	for i := 0; i < 2; i++ {
		got := r.ownIn(t, "exp", "sess-new")
		if text := readText(t, got.PromptFile); strings.Contains(text, expOwn) || !strings.HasPrefix(text, "You are a specialist in") {
			t.Errorf("new agent, start %d:\n%s", i, text)
		}
	}
	if r.s.roles.note != "" {
		t.Errorf("note %q", r.s.roles.note)
	}
}

// The identity file behind an agent's prompt was deleted since: the agent
// keeps the text it ran with and still gets fresh position lines (once, not
// piled on the old ones), and the owner is told. With the project's lead gone
// (and the team off) it gets no position lines at all, never the old ones.
func TestRestartKeepsTheIdentityTextWhenItsFileIsGone(t *testing.T) {
	r := newIdentityRig(t, "pres")
	wantIdentity(t, "adopted", r.keep(t, "pres", r.presCopy), presOwn)
	if err := os.Remove(r.presCopy); err != nil {
		t.Fatal(err)
	}
	if err := r.h.ws.SwapProjectLead(r.alpha.ID, "boss", "plan"); err != nil { // the position lines change
		t.Fatal(err)
	}
	for _, label := range []string{"own", "own again", "restore"} {
		got := r.own(t, "pres")
		if label == "restore" {
			got = r.restore(t, "pres")
		}
		wantIdentity(t, label, got, presOwn)
		if text := readText(t, got.PromptFile); !strings.HasPrefix(text, "WORKER WORDS\n\n"+presOwn+"\n\nYou are a specialist in") {
			t.Errorf("%s:\n%s", label, text)
		}
		if !strings.Contains(r.s.roles.note, "is gone") {
			t.Errorf("%s: note %q", label, r.s.roles.note)
		}
	}
	if err := r.h.ws.ClearProjectLead(r.alpha.ID); err != nil {
		t.Fatal(err)
	}
	got := r.own(t, "pres")
	text := readText(t, got.PromptFile)
	if !strings.Contains(text, presOwn) || strings.Contains(text, "specialist") || strings.Contains(text, "brief") {
		t.Errorf("no lead any more:\n%s", text)
	}
}

// The kept text never freezes a position's part: a Lead variant whose file is
// gone gets the lead prompt as it is now when it leads, and none when it is a
// specialist, whatever it was when the text was kept.
func TestKeptIdentityGetsTheLeadPromptByPosition(t *testing.T) {
	r := newIdentityRig(t, "exp")
	wantIdentity(t, "adopted specialist", r.keep(t, "exp", r.expCopy), expOwn)
	if err := os.Remove(r.expCopy); err != nil {
		t.Fatal(err)
	}
	setLeadPrompt(t, r, "NEW LEAD WORDS\n")
	if err := r.h.ws.SwapProjectLead(r.alpha.ID, "exp", "plan"); err != nil { // exp leads now
		t.Fatal(err)
	}
	lead := readText(t, r.own(t, "exp").PromptFile)
	if !strings.HasPrefix(lead, "NEW LEAD WORDS\n\n"+expOwn) || strings.Count(lead, "NEW LEAD WORDS") != 1 || strings.Contains(lead, "LEAD PROMPT WORDS") ||
		!strings.Contains(lead, "You are this project's lead") {
		t.Errorf("promoted to lead:\n%s", lead)
	}
	if err := r.h.ws.SwapProjectLead(r.alpha.ID, "plan", "exp"); err != nil { // and back to specialist
		t.Fatal(err)
	}
	spec := readText(t, r.own(t, "exp").PromptFile)
	if !strings.HasPrefix(spec, expOwn+"\n\nYou are a specialist in") || strings.Contains(spec, "LEAD WORDS") {
		t.Errorf("a specialist again:\n%s", spec)
	}
}

// A recorded identity that can't be used any more, and the kept one used in
// its place: the owner is told both, the one never hides the other.
func TestKeptIdentityNoteKeepsWhyTheRecordFailed(t *testing.T) {
	r := newIdentityRig(t, "exp")
	wantIdentity(t, "adopted", r.keep(t, "exp", r.expCopy), expOwn)
	r.h.resolveBad = "The role exp was not found (see the Identities page)"
	n, err := r.h.tree.AddAgentNode(tree.RootID, "exp", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.Process.TmuxSession, n.AgentRole = "exp", "exp"
	r.s.syncRoles()
	wantIdentity(t, "record broken", r.own(t, "exp"), expOwn)
	r.s.showRoleNote()
	if !strings.Contains(r.h.notice, "started without its exp identity") || !strings.Contains(r.h.notice, "not found") || !strings.Contains(r.h.notice, "kept the identity") {
		t.Errorf("notice %q", r.h.notice)
	}
}

// An agent that ran with no identity file stays plain: nothing is invented
// for it, and the owner is told nothing.
func TestResumeOfAPlainAgentStaysPlain(t *testing.T) {
	r := newIdentityRig(t, "spec")
	for i := 0; i < 2; i++ {
		got := r.own(t, "spec")
		if text := readText(t, got.PromptFile); strings.Contains(text, expOwn) || strings.Contains(text, presOwn) || strings.Contains(text, "WORKER WORDS") || !strings.HasPrefix(text, "You are a specialist in") {
			t.Errorf("resume %d:\n%s", i, text)
		}
	}
	if r.s.roles.note != "" {
		t.Errorf("note %q", r.s.roles.note)
	}
}
