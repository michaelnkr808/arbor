package workspace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The starter identities (roles.go): a new Arbor home gets a Lead and a Worker
// that a stranger can start as they are: their prompts are their bodies, with
// no file outside Arbor's home and nothing personal in them. Files already
// there are never touched.

// The way a new user hit it: a fresh home, no ~/.claude/lead-prompt.md. The
// Lead used to name that file, so starting it was refused ("the Lead role's
// prompt file ... was not found").
func TestFreshHomeGetsTheTwoStarterCrafts(t *testing.T) {
	w := newWS(t)
	userHome := t.TempDir() // no lead prompt file in it
	wrote, err := w.WriteRoleExamples(StarterLeadPromptFile(DefaultLeadPromptFile, userHome))
	if err != nil || !wrote {
		t.Fatalf("first write: %v %v", wrote, err)
	}
	roles, problems, _ := w.LoadRoles()
	if len(problems) != 0 {
		t.Fatalf("problems: %+v", problems)
	}
	for _, name := range []string{"Lead", "Worker"} {
		r, ok := FindRole(roles, name)
		if !ok {
			t.Fatalf("no %s role in a fresh home", name)
		}
		if r.PromptFile != "" || strings.TrimSpace(r.Prompt) == "" || r.PlaceholderLeft() {
			t.Errorf("%s = prompt_file %q, prompt %q: want its own prompt in its body", name, r.PromptFile, r.Prompt)
		}
		data, _ := os.ReadFile(w.RolePath(r.File))
		for _, personal := range []string{"~/", "/Users/", "/home/", ".claude", "@"} {
			if strings.Contains(string(data), personal) {
				t.Errorf("%s's file names %q:\n%s", name, personal, data)
			}
		}
	}
	if lead, _ := FindRole(roles, "Lead"); lead.Kind != RoleAgent {
		t.Errorf("Lead kind = %s, want agent", lead.Kind)
	}
	var crafts []string
	for _, c := range w.Crafts() {
		crafts = append(crafts, c.Name)
	}
	// The starter identities are Lead and Worker; a lead starts workers as
	// Worker. Fold is Arbor's own job, never an identity.
	if strings.Join(crafts, ",") != "Worker" {
		t.Errorf("identities = %v, want only Worker (Lead is the lead itself)", crafts)
	}
}

// A user who has a lead prompt file keeps it: the Lead names it.
func TestStarterLeadNamesAnExistingLeadPromptFile(t *testing.T) {
	userHome := t.TempDir()
	if got := StarterLeadPromptFile(DefaultLeadPromptFile, userHome); got != "" {
		t.Errorf("no file: got %q, want \"\"", got)
	}
	path := filepath.Join(userHome, ".claude", "lead-prompt.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("be a lead"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := StarterLeadPromptFile(DefaultLeadPromptFile, userHome); got != DefaultLeadPromptFile {
		t.Errorf("with the file: got %q", got)
	}
	w := newWS(t)
	if _, err := w.WriteRoleExamples(StarterLeadPromptFile(DefaultLeadPromptFile, userHome)); err != nil {
		t.Fatal(err)
	}
	roles, _, _ := w.LoadRoles()
	if lead, _ := FindRole(roles, "Lead"); lead.PromptFile != DefaultLeadPromptFile || lead.Prompt != "" {
		t.Errorf("Lead = prompt_file %q, prompt %q", lead.PromptFile, lead.Prompt)
	}
}

// A home that already has lead.md and worker.md of its own: both stay as
// they were, byte for byte.
func TestStarterCraftsLeaveExistingFilesAlone(t *testing.T) {
	w := newWS(t)
	mine := map[string]string{
		"lead.md":   "---\nname: Boss\nkind: agent\nbackend: claudecode\n---\nmy lead\n",
		"worker.md": "---\nname: Helper\nkind: agent\nbackend: codex\n---\nmy worker\n",
	}
	for file, text := range mine {
		writeRole(t, w, file, text)
	}
	if _, err := w.WriteRoleExamples(""); err != nil {
		t.Fatal(err)
	}
	for file, text := range mine {
		if data, _ := os.ReadFile(w.RolePath(file)); string(data) != text {
			t.Errorf("%s changed:\n%s", file, data)
		}
	}
}

// lastQueueReleaseRoleFile is (a separate copy of) exactly what the last Arbor that had the queue wrote
// to roles/queue-worker.md.
const lastQueueReleaseRoleFile = "---\nname: Queue worker\nkind: agent\nbackend: claudecode\nmodel: sonnet\neffort: medium\npermission: auto\n---\n" +
	"You work on one task from Arbor's queue, alone and unattended. Keep to the task and to your worktree, run the project's checks, and commit your work. Never push, open pull requests or merge: Arbor does that.\n"

// The untouched Queue worker file an older Arbor wrote is not an identity any
// more: it is in no list (Identities, the c picker, a lead's identities), is no
// problem either, and the file stays where it is. One the owner edited is
// theirs and is listed.
func TestTheUntouchedOldQueueWorkerFileIsHiddenAnEditedOneIsListed(t *testing.T) {
	has := func(w *Workspace) bool {
		roles, problems, err := w.LoadRoles()
		if err != nil || len(problems) != 0 {
			t.Fatalf("LoadRoles: %v %v", problems, err)
		}
		_, found := FindRole(roles, "Queue worker")
		return found
	}
	w := newWS(t)
	writeRole(t, w, "queue-worker.md", lastQueueReleaseRoleFile)
	if has(w) {
		t.Error("the untouched old Queue worker file is listed as an identity")
	}
	// A different line ending or a missing final newline is still untouched.
	crlf := newWS(t)
	writeRole(t, crlf, "queue-worker.md", strings.ReplaceAll(lastQueueReleaseRoleFile, "\n", "\r\n"))
	if has(crlf) {
		t.Error("the old file with Windows line endings is listed")
	}
	if got, err := os.ReadFile(w.RolePath("queue-worker.md")); err != nil || string(got) != lastQueueReleaseRoleFile {
		t.Errorf("the old file was changed: %q, %v", got, err)
	}
	edited := newWS(t)
	writeRole(t, edited, "queue-worker.md", strings.Replace(lastQueueReleaseRoleFile, "model: sonnet", "model: opus", 1))
	if !has(edited) {
		t.Error("an edited Queue worker file is hidden")
	}
}

// A Queue worker file an older Arbor left in roles/ stays where it is, and is
// not offered to a lead as an identity; Arbor no longer writes one.
func TestAnOldQueueWorkerFileIsLeftAloneAndNotACraft(t *testing.T) {
	w := newWS(t)
	old := "---\nname: Queue worker\nkind: agent\nbackend: claudecode\nmodel: sonnet\n---\nwork on one task\n"
	writeRole(t, w, "queue-worker.md", old)
	if _, err := w.WriteRoleExamples(""); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(w.RolePath("queue-worker.md"))
	if err != nil || string(got) != old {
		t.Errorf("the old file was changed: %q, %v", got, err)
	}
	for _, c := range w.Crafts() {
		if strings.EqualFold(c.Name, "Queue worker") {
			t.Errorf("the old Queue worker file is offered as an identity: %+v", c)
		}
	}
	fresh := newWS(t)
	if _, err := fresh.WriteRoleExamples(""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(fresh.RolePath("queue-worker.md")); err == nil {
		t.Error("a new home got a queue-worker.md")
	}
}
