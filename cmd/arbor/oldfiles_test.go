package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// Arbor no longer has recipes, tasks, notes or handoffs, but an Arbor home that
// was used before still holds their files, and settings.json may still carry
// keys Arbor no longer knows. Starting must work with all of them present, and
// must neither read them as something else nor touch them.
func TestStartIgnoresOldRecipeTaskNoteAndHandoffFilesAndSettingsKeys(t *testing.T) {
	home, root := t.TempDir(), folder(t)
	files := map[string]string{
		"recipes/review.md":                "---\nkind: claude\n---\nreview it\n",
		"recipes/.examples":                "review.md\n",
		"projects/p1/tasks.json":           `{"tasks":[{"id":"t1","title":"old"}]}`,
		"projects/p1/handoffs.json":        `{"handoffs":[{"agent":"w","kind":"review","name":"Reviewer"}]}`,
		"projects/p1/handoff-prompts/w.md": "continue",
		"agent_notes.json":                 `{"w":{"text":"a note"}}`,
		"notify.json":                      `{"enabled":true,"quiet_notices":true,"handoff_notices":false,"muted":[]}`,
		"settings.json":                    `{"tour_seen":true,"recipe_editor":"vi","handoff_default":"review","vim":false}`,
	}
	for name, text := range files {
		path := filepath.Join(home, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	model := start(t, startOptions{configDir: home, root: root})
	if view := model.View(); !strings.Contains(view, filepath.Base(root)) {
		t.Errorf("the model did not start on the project:\n%s", view)
	}

	// Nothing the old features wrote is read, changed or removed.
	for name, text := range files {
		got, err := os.ReadFile(filepath.Join(home, name))
		if err != nil {
			t.Errorf("%s is gone: %v", name, err)
		} else if string(got) != text {
			t.Errorf("%s was rewritten:\n%s", name, got)
		}
	}
}

// oldQueueWorkerRole is the roles/queue-worker.md the last Arbor with the queue
// wrote.
const oldQueueWorkerRole = "---\nname: Queue worker\nkind: agent\nbackend: claudecode\nmodel: sonnet\neffort: medium\npermission: auto\n---\n" +
	"You work on one task from Arbor's queue, alone and unattended. Keep to the task and to your worktree, run the project's checks, and commit your work. Never push, open pull requests or merge: Arbor does that.\n"

// Arbor no longer has the queue, but an Arbor home that was used before still
// holds its task lists, task texts, lock files and role file, and
// settings.json still carries its keys. Starting must work with all of them
// present, must not offer the old Queue worker file as a craft, and must
// neither read them as something else nor touch them.
func TestStartIgnoresAnOldQueuesFilesRoleAndSettingsKeys(t *testing.T) {
	home, root := t.TempDir(), folder(t)
	files := map[string]string{
		"projects/p1/queue.json": `{"next_id":3,"on":true,"tasks":[{"id":1,"title":"fix it","state":"failed","reason":"the check failed"},{"id":2,"title":"next","state":"waiting"}]}`,
		"projects/p1/queue/1.md": "fix the build",
		"projects/p1/queue/2.md": "write the docs",
		"projects/p1/queue.lock": "",
		"queue-runner.lock":      "",
		"queue-starts.lock":      "",
		"queue-refresh.json":     `{"last":"2026-01-02T03:04:05Z"}`,
		"queue-refresh.lock":     "",
		"roles/queue-worker.md":  oldQueueWorkerRole,
		"settings.json":          `{"vim":false,"queue_identity":"Night worker","queue_max_agents":3,"queue_week_ceiling":70,"queue_five_hour_ceiling":80,"queue_hard_ceiling":95,"queue_check_minutes":30,"queue_review_off":true}`,
	}
	for name, text := range files {
		path := filepath.Join(home, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	model := start(t, startOptions{configDir: home, root: root})
	if view := model.View(); !strings.Contains(view, filepath.Base(root)) {
		t.Errorf("the model did not start on the project:\n%s", view)
	}
	// The word is gone from the palette, and the key list and Settings open.
	model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{','}})
	if view := model.View(); !strings.Contains(view, "Weekly usage cap") || strings.Contains(strings.ToLower(view), "queue") {
		t.Errorf("Settings after an old queue:\n%s", view)
	}

	// The untouched Queue worker file is not an identity: not on the
	// Identities page, and the file is still there.
	model.Update(tea.KeyMsg{Type: tea.KeyEsc})
	for _, r := range ":identities" {
		model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		model.View()
	}
	model.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if view := model.View(); !strings.Contains(view, "Identities") || !strings.Contains(view, "Lead") || strings.Contains(view, "Queue worker") {
		t.Errorf("Identities after an old queue:\n%s", view)
	}

	// Nothing the queue wrote is read, changed or removed.
	for name, text := range files {
		got, err := os.ReadFile(filepath.Join(home, name))
		if err != nil {
			t.Errorf("%s is gone: %v", name, err)
		} else if string(got) != text {
			t.Errorf("%s was rewritten:\n%s", name, got)
		}
	}
}
