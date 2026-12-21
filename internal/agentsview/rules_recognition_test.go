package agentsview

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tracking"
)

func TestAPlainStartWithRulesIsRecognisedByItsPromptFile(t *testing.T) {
	r := newPollRig(t)
	writeRules(t, filepath.Join(r.h.ws.Home(), "rules.md"), []byte("Never write code comments.\n"))
	opts := optsOf(r.s.briefed(tmuxdesk.StartOptions{Program: tmuxdesk.ProgramClaude, Name: "api-worker", Dir: r.api.Path}, r.api.ID))
	if want := r.h.ws.BriefPromptPath(r.api.ID, "api-worker"); opts.PromptFile != want {
		t.Fatalf("prompt file %q, want %q", opts.PromptFile, want)
	}
	r.add(t, pollAgent{id: "term-w", sid: "conv-w", session: "api-worker", pane: "%42", pid: 4500, cwd: r.api.Path, mark: r.api.ID,
		args: launched(opts.PromptFile)})
	r.poll(t)
	got, ok := r.s.agents.Recognised["term-w"]
	if !ok {
		t.Fatalf("not recognised; outside = %+v", r.s.agents.Outside["term-w"])
	}
	if got.ProjectID != r.api.ID || got.Session != "api-worker" {
		t.Errorf("recognised = %+v", got)
	}
	if row := r.rowOf(t, "term-w"); row.Outside != nil || row.ProjectID != r.api.ID {
		t.Errorf("row = outside %+v project %q", row.Outside, row.ProjectID)
	}
	again := optsOf(r.s.briefedKeeping(tmuxdesk.StartOptions{Program: tmuxdesk.ProgramClaude, Name: "api-worker", PromptFile: opts.PromptFile, Resume: "conv-w", Dir: r.api.Path}))
	if again.PromptFile != opts.PromptFile {
		t.Errorf("a restart composed %q, want the same file %q", again.PromptFile, opts.PromptFile)
	}
}

func TestAnAgentStartedBeforeRulesStaysArborsOwn(t *testing.T) {
	r := newPollRig(t)
	r.add(t, pollAgent{id: "term-o", sid: "conv-o", session: "api-old", pane: "%43", pid: 4600, cwd: r.api.Path, mark: r.api.ID,
		args: []string{"/usr/local/bin/claude", "--model", "opus", "--name", "api-old"}})
	r.s.agents.Started["api-old"] = StartedAgent{At: time.Now(), ProjectID: r.api.ID, Pane: "%43", PID: 4600, Start: r.procs.starts[4600]}
	r.poll(t)
	if w := r.s.whoIs(sessionOf(t, r.s, "term-o")); !w.startedByArbor() {
		t.Fatalf("before rules.md: %+v", w)
	}
	writeRules(t, filepath.Join(r.h.ws.Home(), "rules.md"), []byte("Never write code comments.\n"))
	r.poll(t)
	if w := r.s.whoIs(sessionOf(t, r.s, "term-o")); !w.startedByArbor() || r.rowOf(t, "term-o").Outside != nil {
		t.Fatalf("after rules.md appeared: %+v", w)
	}
	restarted := optsOf(r.s.briefedKeeping(tmuxdesk.StartOptions{Program: tmuxdesk.ProgramClaude, Name: "api-old", Resume: "conv-o", Dir: r.api.Path}))
	if want := r.h.ws.BriefPromptPath(r.api.ID, "api-old"); restarted.PromptFile != want {
		t.Fatalf("restart prompt file %q, want %q", restarted.PromptFile, want)
	}
	r.agents = nil
	r.procs.kill(4600)
	if err := os.Remove(filepath.Join(r.cards, "4600.json")); err != nil {
		t.Fatal(err)
	}
	r.s.agents.Started = map[string]StartedAgent{}
	r.add(t, pollAgent{id: "term-o2", sid: "conv-o", session: "api-old", pane: "%44", pid: 4601, cwd: r.api.Path, mark: r.api.ID,
		args: append(launched(restarted.PromptFile), "--resume", "conv-o")})
	r.poll(t)
	w := r.s.whoIs(sessionOf(t, r.s, "term-o2"))
	if !w.startedByArbor() || w.origin != tracking.ByMarks {
		t.Errorf("the restarted agent, with Arbor's memory of it gone: %+v (outside %+v)", w, r.s.agents.Outside["term-o2"])
	}
}

func TestARecordFollowsAPlainAgentStartedWithRules(t *testing.T) {
	p := newPollRig(t)
	writeRules(t, filepath.Join(p.h.ws.Home(), "rules.md"), []byte("Never write code comments.\n"))
	opts := optsOf(p.s.briefed(tmuxdesk.StartOptions{Program: tmuxdesk.ProgramClaude, Name: "head", Dir: p.api.Path}, p.api.ID))
	if opts.PromptFile == "" {
		t.Fatal("no prompt file with rules present")
	}
	r := newStaleRig(t)
	r.node.ProjectID, r.node.Prompts = p.api.ID, filepath.Dir(opts.PromptFile)
	r.tm.Projects["term-900"] = p.api.ID
	r.argv[900] = []string{"claude", "--append-system-prompt-file", opts.PromptFile, "--name", "head", "--resume", "conv"}
	if got, ok := r.find(); !ok || got.PID != 900 {
		t.Errorf("the record did not follow its process: %+v %v", got, ok)
	}
}
