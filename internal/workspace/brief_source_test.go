package workspace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A composed prompt never exists without its .source note: when the note
// can't be written, the compose fails and no composed file is left whose old
// position lines a later start would take as the identity and add to.
func TestAComposedPromptIsNeverLeftWithoutItsNote(t *testing.T) {
	w, p := briefProject(t)
	role := filepath.Join(t.TempDir(), "role.md")
	if err := os.WriteFile(role, []byte("Role words.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := w.SetProjectLead(p.ID, "plan"); err != nil {
		t.Fatal(err)
	}
	path := w.BriefPromptPath(p.ID, "impl")
	// The note can't be written: a folder stands where it goes.
	if err := os.MkdirAll(path+sourceSuffix, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, _, err := w.ComposeBriefPrompt(p.ID, "impl", role); err == nil {
		t.Fatal("the compose succeeded without its note")
	}
	if _, err := os.Stat(path); err == nil && w.OriginalPrompt(path) == path {
		t.Errorf("%s was left without its note: a later start would take it as the identity", path)
	}
}

// Handing a composed file back to ComposeBriefPrompt starts again from the
// role text it was made from, so the brief lines are never doubled.
func TestComposingAComposedFileDoesNotDoubleIt(t *testing.T) {
	w, p := briefProject(t)
	role := filepath.Join(t.TempDir(), "role.md")
	if err := os.WriteFile(role, []byte("Role words.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := w.SetProjectLead(p.ID, "plan"); err != nil {
		t.Fatal(err)
	}
	first, _, err := w.ComposeBriefPrompt(p.ID, "impl", role)
	if err != nil {
		t.Fatal(err)
	}
	second, _, err := w.ComposeBriefPrompt(p.ID, "impl", first)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(second)
	if strings.Count(string(data), "Role words.") != 1 || strings.Count(string(data), "shared brief") != 1 {
		t.Errorf("doubled: %q", data)
	}
	// another agent handed the first agent's file gets its own lines on the original
	other, _, _ := w.ComposeBriefPrompt(p.ID, "plan", first)
	if data, _ := os.ReadFile(other); !strings.Contains(string(data), "You are this project's lead") || strings.Count(string(data), "Role words.") != 1 {
		t.Errorf("other: %q", data)
	}
}
