package agentsview

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func readText(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// A fresh start in a project with a lead: the role's prompt plus the brief
// lines in one file in Arbor's home; the lead gets the owner's lines, anyone
// else the reader's; a plain agent gets the lines alone. Without a lead, a
// Codex agent or a fork, nothing changes.
func TestFreshStartGetsTheBriefLines(t *testing.T) {
	r := newBranchRig(t, tree.RuntimeClaude)
	ws := r.h.ws
	run := func(opts tmuxdesk.StartOptions) tmuxdesk.StartOptions {
		t.Helper()
		before := len(r.opts)
		r.run(t, r.s.startAgentWith(opts, r.alpha.ID, "", false, ""))
		if len(r.opts) != before+1 {
			t.Fatalf("%d starts", len(r.opts)-before)
		}
		return r.opts[len(r.opts)-1]
	}
	role := filepath.Join(t.TempDir(), "role.md")
	if err := os.WriteFile(role, []byte("Role words.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	withRole := func(name string) tmuxdesk.StartOptions {
		return tmuxdesk.StartOptions{Name: name, Dir: r.alpha.Path, PromptFile: role, ExtraEnv: map[string]string{LeadPromptVariable: role}}
	}

	// no lead: untouched
	if got := run(withRole("impl")); got.PromptFile != role || got.ExtraEnv[LeadPromptVariable] != role {
		t.Errorf("no lead: %+v", got)
	}
	if got := run(tmuxdesk.StartOptions{Name: "plain", Dir: r.alpha.Path}); got.PromptFile != "" {
		t.Errorf("no lead, plain: %q", got.PromptFile)
	}

	if err := ws.SetProjectLead(r.alpha.ID, "plan"); err != nil {
		t.Fatal(err)
	}
	brief := ws.BriefPath(r.alpha.ID)

	got := run(withRole("plan"))
	if got.PromptFile == role || !strings.HasPrefix(got.PromptFile, ws.Home()) {
		t.Fatalf("lead prompt file %q", got.PromptFile)
	}
	if text := readText(t, got.PromptFile); !strings.HasPrefix(text, "Role words.\n\nYou are this project's lead and you own its brief at "+brief+".") {
		t.Errorf("lead text %q", text)
	}
	if got.ExtraEnv[LeadPromptVariable] != got.PromptFile {
		t.Errorf("the marker still names %q, not the composed file %q", got.ExtraEnv[LeadPromptVariable], got.PromptFile)
	}

	got = run(withRole("impl"))
	if text := readText(t, got.PromptFile); !strings.Contains(text, "Role words.") || !strings.Contains(text, "kept by the project lead (plan)") {
		t.Errorf("reader text %q", text)
	}
	if readText(t, role) != "Role words.\n" {
		t.Error("the role's own file was changed")
	}

	got = run(tmuxdesk.StartOptions{Name: "plain", Dir: r.alpha.Path})
	if text := readText(t, got.PromptFile); strings.Contains(text, "Role words") || !strings.HasPrefix(text, "This project has a shared brief at "+brief) {
		t.Errorf("plain text %q", text)
	}

	// Codex agents and forks take no prompt file.
	if got := run(tmuxdesk.StartOptions{Name: "cx", Dir: r.alpha.Path, Program: tmuxdesk.ProgramCodex}); got.PromptFile != "" {
		t.Errorf("codex got %q", got.PromptFile)
	}
	if got := run(tmuxdesk.StartOptions{Name: "fk", Dir: r.alpha.Path, Fork: &tmuxdesk.ForkOptions{From: "x", Instruction: "go"}}); got.PromptFile != "" {
		t.Errorf("fork got %q", got.PromptFile)
	}

	// Another project's agents are not told about this project's brief.
	other := tmuxdesk.StartOptions{Name: "elsewhere", Dir: r.alpha.Path}
	r.run(t, r.s.startAgentWith(other, "personal", "", false, ""))
	if got := r.opts[len(r.opts)-1]; got.PromptFile != "" {
		t.Errorf("another project: %q", got.PromptFile)
	}
}

// A resume and a restore pass the same composed file as a fresh start.
func TestResumeAndRestorePassTheSameBriefFile(t *testing.T) {
	r := newBranchRig(t, tree.RuntimeClaude)
	ws := r.h.ws
	r.h.home = t.TempDir()
	for _, id := range []string{"sess-1", "conv"} {
		writeLines(t, filepath.Join(claudeSessionDir(r.h.home, r.alpha.Path), id+".jsonl"), `{}`)
	}
	r.s.SetOutsideOps(t.TempDir(), onlyArborRuns, nil)
	var restored []tmuxdesk.StartOptions
	r.s.SetRestoreStart(func(_ context.Context, o tmuxdesk.StartOptions, _ int) (tmuxdesk.Started, bool, error) {
		restored = append(restored, o)
		return tmuxdesk.Started{Name: o.Name, Pane: "%5", PID: 55}, true, nil
	})
	resume := func(name string) tmuxdesk.StartOptions {
		t.Helper()
		if _, err := r.s.ResumeAgent(context.Background(), tree.RuntimeClaude, "sess-1", r.alpha.Path, name, false); err != nil {
			t.Fatal(err)
		}
		return r.opts[len(r.opts)-1]
	}
	restore := func(name string) tmuxdesk.StartOptions {
		t.Helper()
		if _, err := r.s.RestoreAgent(context.Background(), RestoreSpec{ID: "conv", Dir: r.alpha.Path, Name: name}); err != nil {
			t.Fatal(err)
		}
		return restored[len(restored)-1]
	}

	// no lead: nothing added
	if resume("impl").PromptFile != "" || restore("impl").PromptFile != "" {
		t.Error("a project without a lead added a prompt file")
	}

	if err := ws.SetProjectLead(r.alpha.ID, "plan"); err != nil {
		t.Fatal(err)
	}
	for name, fn := range map[string]func(string) tmuxdesk.StartOptions{"resume": resume, "restore": restore} {
		lead, reader := fn("plan"), fn("impl")
		if lead.Resume == "" || reader.Resume == "" {
			t.Errorf("%s: not a resume: %+v", name, lead)
		}
		if lead.PromptFile != ws.BriefPromptPath(r.alpha.ID, "plan") || reader.PromptFile != ws.BriefPromptPath(r.alpha.ID, "impl") {
			t.Errorf("%s: files %q %q", name, lead.PromptFile, reader.PromptFile)
		}
		if !strings.Contains(readText(t, lead.PromptFile), "You are this project's lead") || !strings.Contains(readText(t, reader.PromptFile), "kept by the project lead (plan)") {
			t.Errorf("%s: wrong text", name)
		}
	}
	// the very same file a fresh start of that name uses
	r.run(t, r.s.startAgentWith(tmuxdesk.StartOptions{Name: "impl", Dir: r.alpha.Path}, r.alpha.ID, "", false, ""))
	if got := r.opts[len(r.opts)-1].PromptFile; got != restored[len(restored)-1].PromptFile {
		t.Errorf("fresh %q, restored %q", got, restored[len(restored)-1].PromptFile)
	}
}
