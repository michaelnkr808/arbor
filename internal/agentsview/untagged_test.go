package agentsview

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/tracking"
)

// Regression: :close on lab-experiment said "Arbor did not
// start lab-experiment". Another agent had started it again through a script
// (zsh, then "zsh launch-lab-experiment.sh", then claude) with Arbor's own
// command line, prompt file and all, in a tmux session with no @arbor-project
// mark. The prompt file Arbor composed in its own projects/<id>/prompts folder,
// for this very session name, proves the project: the agent is Arbor's own.
func TestAnUntaggedAgentWithArborsPromptFileIsArborsOwn(t *testing.T) {
	r := newPollRig(t)
	prompt := r.composedPrompt(t, r.api, "lab-experiment", "")
	argv := []string{"/Users/me/.local/bin/claude", "--permission-mode", "auto", "--model", "opus",
		"--append-system-prompt-file", prompt,
		"--settings", `{"statusLine":{"type":"command","command":"'/usr/local/bin/arbor' statusline"}}`,
		"--name", "lab-experiment", "--effort", "high", "--resume", "conv-v"}
	r.add(t, pollAgent{id: "term-v", sid: "conv-v", session: "lab-experiment", pane: "%41", pid: 4400, cwd: r.api.Path,
		args: argv, wrappers: []int{4398, 4399}}) // zsh, then zsh running the script
	r.poll(t)
	rec, ok := r.s.agents.Recognised["term-v"]
	if !ok {
		t.Fatalf("not recognised; outside = %+v", r.s.agents.Outside["term-v"])
	}
	if rec.ProjectID != r.api.ID || rec.Session != "lab-experiment" || rec.Launch.Model != "opus" || rec.Launch.Permission != "auto" || rec.effort() != "high" {
		t.Errorf("recognised = %+v", rec)
	}
	row := r.rowOf(t, "term-v")
	if row.Outside != nil || row.ProjectID != r.api.ID {
		t.Errorf("row = outside %+v project %q, want Arbor's own under api", row.Outside, row.ProjectID)
	}
	if rr := r.restartRow(t, "term-v"); rr.Outside {
		t.Errorf("restart row = %+v, want Arbor's own (so :close and :restart take it)", rr)
	}
}

// The prompt path alone gives the project: only a file directly in
// <home>/projects/<id>/prompts counts.
func TestProjectOfPrompt(t *testing.T) {
	home := "/h/.arbor"
	for file, want := range map[string]string{
		"/h/.arbor/projects/p1/prompts/x.md":     "p1",
		"/h/.arbor/projects/p1/prompts/sub/x.md": "",
		"/h/.arbor/projects/p1/other/x.md":       "",
		"/elsewhere/projects/p1/prompts/x.md":    "",
		"relative/projects/p1/prompts/x.md":      "",
		"/h/.arbor/projects/prompts/x.md":        "",
		"":                                       "",
	} {
		if got, _ := projectOfPrompt(home, file); got != want {
			t.Errorf("%q: %q, want %q", file, got, want)
		}
	}
}

// The script may name the prompt file through a link to Arbor's home (a
// symlinked home folder): it counts once the links are followed, and the
// checks after it see the file under the home's own spelling.
func TestProjectOfPromptFollowsLinks(t *testing.T) {
	base := t.TempDir()
	home := filepath.Join(base, "arbor")
	prompts := filepath.Join(home, "projects", "p1", "prompts")
	if err := os.MkdirAll(prompts, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(prompts, "x-abc.md"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "linked-home")
	if err := os.Symlink(home, link); err != nil {
		t.Fatal(err)
	}
	id, file := projectOfPrompt(home, filepath.Join(link, "projects", "p1", "prompts", "x-abc.md"))
	if id != "p1" || file != filepath.Join(home, "projects", "p1", "prompts", "x-abc.md") {
		t.Errorf("through a link: %q %q", id, file)
	}
	if id, _ := projectOfPrompt(home, filepath.Join(link, "projects", "p1", "prompts", "gone.md")); id != "" {
		t.Errorf("a file that isn't there: %q", id)
	}
}

// Regression: the start record this run kept under the name (a :close
// started it in another pane, gone since) must not stand for a process a
// script started again in a session of the same name: that record is of
// another pane, so the start journal does not name the relaunch (origin row
// 3), and its marks prove it Arbor's (row 4).
func TestAStartRecordOfAnotherPaneDoesNotHideARelaunch(t *testing.T) {
	r := newPollRig(t)
	prompt := r.composedPrompt(t, r.api, "wrap", "")
	r.s.agents.Started["wrap"] = StartedAgent{At: time.Now().Add(-time.Hour), ProjectID: r.api.ID, Pane: "%9", PID: 4100, Start: "S4100", Server: "srv"}
	r.add(t, pollAgent{id: "term-w", sid: "conv-w", session: "wrap", pane: "%41", pid: 4400, cwd: r.api.Path,
		args: []string{"/usr/local/bin/claude", "--model", "haiku", "--append-system-prompt-file", prompt, "--name", "wrap"}})
	r.poll(t)
	w := r.s.whoIs(sessionOf(t, r.s, "term-w"))
	if w.origin != tracking.ByMarks || w.journal != "" || w.project != r.api.ID {
		t.Fatalf("the relaunch: %+v, want Arbor's by its marks, in %s, with no start record of its own; outside %+v", w, r.api.ID, r.s.agents.Outside["term-w"])
	}
	if es := r.s.TreeEntriesByProject()[r.api.ID]; len(es) != 1 || !es[0].StartedHere || es[0].StartedPane != "%41" || es[0].StartedPID != 4400 {
		t.Errorf("its entry: %+v, want it started here in its own pane %%41 (pid 4400)", es)
	}
	// A record of this very pane still means Arbor started it this run.
	r2 := newPollRig(t)
	prompt2 := r2.composedPrompt(t, r2.api, "wrap", "")
	r2.add(t, pollAgent{id: "term-w", sid: "conv-w", session: "wrap", pane: "%41", pid: 4400, cwd: r2.api.Path,
		args: []string{"/usr/local/bin/claude", "--append-system-prompt-file", prompt2, "--name", "wrap"}})
	// The start read its process's start time right after tmux answered.
	r2.s.agents.Started["wrap"] = StartedAgent{At: time.Now().Add(-time.Hour), ProjectID: r2.api.ID, Pane: "%41", PID: 4400, Start: r2.procs.starts[4400]}
	r2.poll(t)
	if w := r2.s.whoIs(sessionOf(t, r2.s, "term-w")); w.outside() || w.journal != "wrap" {
		t.Errorf("an agent Arbor started in this pane this run: %+v", w)
	}
}

// sessionOf is the listed session with list id id.
func sessionOf(t *testing.T, s *State, id string) claudecode.Session {
	t.Helper()
	for _, x := range s.agents.Sessions {
		if x.ID == id {
			return x
		}
	}
	t.Fatalf("%s is not listed", id)
	return claudecode.Session{}
}
