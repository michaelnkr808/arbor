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

// roleRig is a branch rig that can resume and restore "conv" / "sess-1" in the
// project folder, with an identity whose prompt file says "Role words.".
type roleRig struct {
	*branchRig
	role     string
	restored []tmuxdesk.StartOptions
}

func newRoleRig(t *testing.T) *roleRig {
	t.Helper()
	b := newBranchRig(t, tree.RuntimeClaude)
	r := &roleRig{branchRig: b, role: filepath.Join(t.TempDir(), "role.md")}
	if err := os.WriteFile(r.role, []byte("Role words.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	b.h.home = t.TempDir()
	for _, id := range []string{"sess-1", "conv"} {
		writeLines(t, filepath.Join(claudeSessionDir(b.h.home, b.alpha.Path), id+".jsonl"), `{}`)
	}
	b.s.SetOutsideOps(t.TempDir(), onlyArborRuns, nil)
	b.s.SetRestoreStart(func(_ context.Context, o tmuxdesk.StartOptions, _ int) (tmuxdesk.Started, bool, error) {
		r.restored = append(r.restored, o)
		return tmuxdesk.Started{Name: o.Name, Pane: "%5", PID: 55}, true, nil
	})
	b.h.resolved = tmuxdesk.StartOptions{PromptFile: r.role, ExtraEnv: map[string]string{LeadPromptVariable: r.role}}
	return r
}

// recordNode puts an agent node with a recorded identity (or none) in the tree.
func (r *roleRig) recordNode(t *testing.T, session, role, effort, perm string) {
	t.Helper()
	n, err := r.h.tree.AddAgentNode(tree.RootID, session, tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.Process.TmuxSession, n.AgentRole, n.AgentEffort, n.AgentPermission = session, role, effort, perm
	r.s.syncRoles()
}

func (r *roleRig) resume(t *testing.T, name string) tmuxdesk.StartOptions {
	t.Helper()
	if _, err := r.s.ResumeAgent(context.Background(), tree.RuntimeClaude, "sess-1", r.alpha.Path, name, false); err != nil {
		t.Fatal(err)
	}
	return r.opts[len(r.opts)-1]
}

// resumeIn is resume in another conversation: another agent, never one
// whose identity the conversation sess-1 was started with.
func (r *roleRig) resumeIn(t *testing.T, name, id string) tmuxdesk.StartOptions {
	t.Helper()
	writeLines(t, filepath.Join(claudeSessionDir(r.h.home, r.alpha.Path), id+".jsonl"), `{}`)
	if _, err := r.s.ResumeAgent(context.Background(), tree.RuntimeClaude, id, r.alpha.Path, name, false); err != nil {
		t.Fatal(err)
	}
	return r.opts[len(r.opts)-1]
}

func (r *roleRig) restore(t *testing.T, spec RestoreSpec) tmuxdesk.StartOptions {
	t.Helper()
	spec.ID, spec.Dir = "conv", r.alpha.Path
	if _, err := r.s.RestoreAgent(context.Background(), spec); err != nil {
		t.Fatal(err)
	}
	return r.restored[len(r.restored)-1]
}

// Starting with an identity records it (name, effort, permission) where a
// restore will read it; a plain start records nothing.
func TestStartWithAnIdentityRecordsIt(t *testing.T) {
	r := newRoleRig(t)
	opts := tmuxdesk.StartOptions{Name: "plan", Dir: r.alpha.Path, Permission: "plan", Args: []string{"--effort", "high"}}
	r.run(t, r.s.startAgentWith(opts, r.alpha.ID, "", false, "Lead"))
	got := r.s.agents.Started["plan"]
	if got.Role != "Lead" || got.Effort != "high" || got.Permission != "plan" {
		t.Errorf("recorded %+v", got)
	}
	r.run(t, r.s.startAgentWith(tmuxdesk.StartOptions{Name: "plain", Dir: r.alpha.Path}, r.alpha.ID, "", false, ""))
	if got := r.s.agents.Started["plain"]; got.Role != "" || got.Effort != "" || got.Permission != "" {
		t.Errorf("a plain start recorded %+v", got)
	}
}

// Pause and resume: the identity's prompt comes back, with the brief lines
// when the project has a lead, and the recorded effort and permission mode.
func TestResumeGivesTheIdentityBack(t *testing.T) {
	r := newRoleRig(t)
	r.recordNode(t, "impl", "Lead", "high", "plan")

	got := r.resume(t, "impl")
	if got.PromptFile != r.role || got.Permission != "plan" || !slices.Equal(got.Args, []string{"--effort", "high"}) || got.ExtraEnv[LeadPromptVariable] != r.role {
		t.Errorf("without a lead: %+v", got)
	}

	if err := r.h.ws.SetProjectLead(r.alpha.ID, "plan"); err != nil {
		t.Fatal(err)
	}
	got = r.resume(t, "impl")
	text := readText(t, got.PromptFile)
	if got.PromptFile == r.role || !strings.HasPrefix(text, "Role words.\n\nThis project has a shared brief at ") {
		t.Errorf("reader: %q (%s)", text, got.PromptFile)
	}
	if got.ExtraEnv[LeadPromptVariable] != got.PromptFile {
		t.Errorf("marker %q", got.ExtraEnv[LeadPromptVariable])
	}
	r.recordNode(t, "plan", "Lead", "", "")
	got = r.resume(t, "plan")
	if text := readText(t, got.PromptFile); !strings.HasPrefix(text, "Role words.\n\nYou are this project's lead") {
		t.Errorf("lead: %q", text)
	}
	// the identity is read again each time: an edit shows up
	if err := os.WriteFile(r.role, []byte("Edited words.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if text := readText(t, r.resume(t, "plan").PromptFile); !strings.HasPrefix(text, "Edited words.") {
		t.Errorf("after an edit: %q", text)
	}
}

func TestRestoreGivesTheIdentityBack(t *testing.T) {
	r := newRoleRig(t)
	if err := r.h.ws.SetProjectLead(r.alpha.ID, "plan"); err != nil {
		t.Fatal(err)
	}
	got := r.restore(t, RestoreSpec{Name: "plan", Role: "Lead", Effort: "high", Permission: "plan"})
	if text := readText(t, got.PromptFile); !strings.HasPrefix(text, "Role words.\n\nYou are this project's lead") || got.Permission != "plan" || !slices.Contains(got.Args, "high") {
		t.Errorf("restore: %+v %q", got, text)
	}
	// the node and the Started record carry it through the restore
	r.s.NoteRestarted(RestoreSpec{Name: "plan", Role: "Lead", Effort: "high", Permission: "plan", ProjectID: r.alpha.ID}, Restored{Name: "plan", Pane: "%5", PID: 55})
	if st := r.s.agents.Started["plan"]; st.Role != "Lead" || st.Effort != "high" || st.Permission != "plan" {
		t.Errorf("Started after a restore: %+v", st)
	}
}

// An identity that was deleted since: the agent starts without it, still gets
// the brief lines, and the owner is told.
func TestResumeAndRestoreWithADeletedIdentityFallBackAndSay(t *testing.T) {
	r := newRoleRig(t)
	r.h.resolveBad = "The role Lead was not found (see the Identities page)"
	if err := r.h.ws.SetProjectLead(r.alpha.ID, "plan"); err != nil {
		t.Fatal(err)
	}
	r.recordNode(t, "impl", "Lead", "", "")
	got := r.resume(t, "impl")
	if text := readText(t, got.PromptFile); strings.Contains(text, "Role words") || !strings.HasPrefix(text, "This project has a shared brief") {
		t.Errorf("resume text %q", text)
	}
	r.s.showRoleNote()
	if !strings.Contains(r.h.notice, "impl started without its Lead identity") || !strings.Contains(r.h.notice, "not found") {
		t.Errorf("notice %q", r.h.notice)
	}
	r.h.notice = ""
	r.s.showRoleNote()
	if r.h.notice != "" {
		t.Errorf("the note was shown twice: %q", r.h.notice)
	}
	got = r.restore(t, RestoreSpec{Name: "impl", Role: "Lead"})
	if strings.Contains(readText(t, got.PromptFile), "Role words") {
		t.Error("restore used a deleted identity")
	}
	r.s.showRoleNote()
	if !strings.Contains(r.h.notice, "started without its Lead identity") {
		t.Errorf("restore notice %q", r.h.notice)
	}
}

// An old node (no recorded identity) and a plain start behave as before.
func TestResumeWithoutARecordedIdentityIsUnchanged(t *testing.T) {
	r := newRoleRig(t)
	r.recordNode(t, "old", "", "", "")
	got := r.resume(t, "old")
	if got.PromptFile != "" || got.Permission != "" || slices.Contains(got.Args, "--effort") || got.ExtraEnv != nil {
		t.Errorf("resume: %+v", got)
	}
	if got := r.restore(t, RestoreSpec{Name: "old"}); got.PromptFile != "" || got.Permission != "" {
		t.Errorf("restore: %+v", got)
	}
	r.s.showRoleNote()
	if r.h.notice != "" {
		t.Errorf("notice %q", r.h.notice)
	}
}

// A resume or restore passes the model: the recorded one wins (the owner may
// have picked it in the c picker); with none recorded, the identity's current
// model; a plain agent keeps its recorded model too.
func TestResumeAndRestorePassTheModel(t *testing.T) {
	r := newRoleRig(t)
	r.h.resolved.Model = "opus" // the identity's model today
	setModel := func(session, model string) {
		for _, n := range r.h.tree.State().Nodes {
			if n.Process.TmuxSession == session {
				n.AgentModel = model
			}
		}
		r.s.syncRoles()
	}

	r.recordNode(t, "picked", "Lead", "high", "plan")
	setModel("picked", "haiku")
	got := r.resume(t, "picked")
	if got.Model != "haiku" || got.PromptFile != r.role || got.Permission != "plan" || !slices.Contains(got.Args, "high") {
		t.Errorf("recorded model: %+v", got)
	}

	r.recordNode(t, "unrecorded", "Lead", "", "")
	if got := r.resume(t, "unrecorded"); got.Model != "opus" {
		t.Errorf("identity's model: %+v", got)
	}

	r.recordNode(t, "plain", "", "", "")
	setModel("plain", "sonnet")
	if got := r.resumeIn(t, "plain", "sess-plain"); got.Model != "sonnet" || got.PromptFile != "" {
		t.Errorf("plain agent: %+v", got)
	}

	if got := r.restore(t, RestoreSpec{Name: "x", Role: "Lead", Model: "haiku"}); got.Model != "haiku" {
		t.Errorf("restore recorded: %+v", got)
	}
	if got := r.restore(t, RestoreSpec{Name: "x", Role: "Lead"}); got.Model != "opus" {
		t.Errorf("restore identity's: %+v", got)
	}
	if got := r.restore(t, RestoreSpec{Name: "x"}); got.Model != "" {
		t.Errorf("restore plain: %+v", got)
	}
}

// :restart of an adopted agent (launched by hand with its own prompt file)
// keeps that file's text and adds the brief lines when the project has a lead.
func TestResumeKeepingAddsTheBriefLinesToAnAdoptedAgent(t *testing.T) {
	r := newRoleRig(t)
	keep := func(name string, l RestartLaunch) tmuxdesk.StartOptions {
		t.Helper()
		if _, err := r.s.ResumeKeeping(context.Background(), "sess-1", r.alpha.Path, name, l); err != nil {
			t.Fatal(err)
		}
		return r.opts[len(r.opts)-1]
	}
	launch := RestartLaunch{Model: "fable", PromptFile: r.role}

	// no lead: unchanged
	if got := keep("hand", launch); got.PromptFile != r.role || got.Model != "fable" {
		t.Errorf("no lead: %+v", got)
	}

	if err := r.h.ws.SetProjectLead(r.alpha.ID, "boss"); err != nil {
		t.Fatal(err)
	}
	reader := keep("hand", launch)
	text := readText(t, reader.PromptFile)
	if reader.PromptFile == r.role || strings.Count(text, "Role words.") != 1 || !strings.Contains(text, "kept by the project lead (boss)") || reader.Model != "fable" {
		t.Errorf("reader: %+v %q", reader, text)
	}
	lead := keep("boss", launch)
	if text := readText(t, lead.PromptFile); strings.Count(text, "Role words.") != 1 || !strings.Contains(text, "You are this project's lead") || strings.Contains(text, "kept by the project lead") {
		t.Errorf("lead: %q", text)
	}
	// no prompt file at all: just the lines
	if text := readText(t, keep("bare", RestartLaunch{}).PromptFile); !strings.HasPrefix(text, "This project has a shared brief") {
		t.Errorf("bare: %q", text)
	}

	// restarted again, now launched with the composed file: not doubled
	again := keep("hand", RestartLaunch{PromptFile: reader.PromptFile})
	text = readText(t, again.PromptFile)
	if strings.Count(text, "Role words.") != 1 || strings.Count(text, "shared brief") != 1 {
		t.Errorf("doubled: %q", text)
	}
	// the same when the composed file was the lead's and the lead has changed
	if err := r.h.ws.SetProjectLead(r.alpha.ID, "hand"); err != nil {
		t.Fatal(err)
	}
	text = readText(t, keep("hand", RestartLaunch{PromptFile: lead.PromptFile}).PromptFile)
	if strings.Count(text, "Role words.") != 1 || strings.Count(text, "brief at") != 1 || !strings.Contains(text, "You are this project's lead") {
		t.Errorf("recomposed lead: %q", text)
	}
}
