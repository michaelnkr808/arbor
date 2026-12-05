package settingsview

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// openPick selects a role, opens its form on the row for key and opens that
// row's pop-up.
func openPick(t *testing.T, s *State, h Host, role, key string) {
	t.Helper()
	if s.RoleMode() == RoleList {
		selectRow(t, s, role)
		keysPress(s, h, "enter")
	}
	s.page.roles.formRow = slices.Index(workspace.RoleFieldKeys(), key)
	keysPress(s, h, "enter")
	if s.RoleMode() != RolePick {
		t.Fatalf("%s: mode = %v, want the pop-up", key, s.RoleMode())
	}
}

func TestIdentityModelPopupListsTheSameModelsAsTheCPickerWithCursorOnNow(t *testing.T) {
	s, h := identities(t)
	openPick(t, s, h, "Crew worker", "model")
	want := append([]string{noneChoice}, keys.ClaudeModels...)
	want = append(want, typeChoice)
	if got := s.page.roles.choices; !slices.Equal(got, want) {
		t.Fatalf("choices = %v, want %v", got, want)
	}
	if !slices.Contains(s.page.roles.choices, "fable") {
		t.Error("fable is missing")
	}
	if got := s.page.roles.choices[s.page.roles.pickAt]; got != "sonnet" {
		t.Errorf("cursor on %q, want the current model sonnet", got)
	}
	text := detail(s, h)
	for _, w := range []string{"Model", "(none)", "fable", "other…", "Esc back"} {
		if !strings.Contains(text, w) {
			t.Errorf("pop-up lacks %q:\n%s", w, text)
		}
	}
}

func TestIdentityModelPopupPickWritesNoneClearsAndCustomNameWorks(t *testing.T) {
	s, h := identities(t)
	path := h.real.RolePath("worker.md")
	read := func() string { b, _ := os.ReadFile(path); return string(b) }

	openPick(t, s, h, "Crew worker", "model")
	keysPress(s, h, "j", "enter") // sonnet -> opus
	if !strings.Contains(read(), "model: opus\n") {
		t.Errorf("pick did not write the field:\n%s", read())
	}
	openPick(t, s, h, "Crew worker", "model")
	keysPress(s, h, "k", "k", "enter") // opus -> sonnet -> (none)
	if strings.Contains(read(), "model:") {
		t.Errorf("(none) did not clear the field:\n%s", read())
	}
	openPick(t, s, h, "Crew worker", "model")
	keysPress(s, h, "esc")
	if s.RoleMode() != RoleForm {
		t.Errorf("Esc: mode = %v, want the form", s.RoleMode())
	}
	openPick(t, s, h, "Crew worker", "model")
	s.page.roles.pickAt = len(s.page.roles.choices) - 1
	keysPress(s, h, "enter")
	if s.RoleMode() != RoleText {
		t.Fatalf("other…: mode = %v, want a text box", s.RoleMode())
	}
	s.page.roles.input.SetValue("my-model-1")
	keysPress(s, h, "enter")
	if !strings.Contains(read(), "model: my-model-1\n") {
		t.Errorf("custom name not written:\n%s", read())
	}
	openPick(t, s, h, "Crew worker", "model")
	if got := s.page.roles.choices[s.page.roles.pickAt]; got != "my-model-1" {
		t.Errorf("cursor on %q, want the custom name", got)
	}
}

func TestIdentityEffortPopupMatchesTheCPickerLevelsPlusNone(t *testing.T) {
	s, h := identities(t)
	path := h.real.RolePath("worker.md")
	openPick(t, s, h, "Crew worker", "effort")
	want := append([]string{noneChoice}, keys.AgentEffortLevels...)
	if got := s.page.roles.choices; !slices.Equal(got, want) {
		t.Fatalf("choices = %v, want %v", got, want)
	}
	if got := s.page.roles.choices[s.page.roles.pickAt]; got != noneChoice {
		t.Errorf("cursor on %q, want (none) for an unset effort", got)
	}
	if !strings.Contains(detail(s, h), "Effort") {
		t.Errorf("no Effort title:\n%s", detail(s, h))
	}
	keysPress(s, h, "j", "j", "enter") // low, medium
	if b, _ := os.ReadFile(path); !strings.Contains(string(b), "effort: medium\n") {
		t.Errorf("effort not written:\n%s", b)
	}
	openPick(t, s, h, "Crew worker", "effort")
	if got := s.page.roles.choices[s.page.roles.pickAt]; got != "medium" {
		t.Errorf("cursor on %q, want medium", got)
	}
	keysPress(s, h, "k", "k", "k", "enter")
	if b, _ := os.ReadFile(path); strings.Contains(string(b), "effort:") {
		t.Errorf("(none) did not clear effort:\n%s", b)
	}
}

func TestCodexRoleKeepsItsOwnModelList(t *testing.T) {
	s, h := identities(t)
	writeTo(t, h.real.RolePath("rev.md"), "---\nname: Rev\nkind: review\nbackend: codex\n---\nReview.\n")
	s.reloadRoles(h, "rev.md")
	openPick(t, s, h, "Rev", "model")
	got := s.page.roles.choices
	if slices.Contains(got, "sonnet") || slices.Contains(got, "fable") {
		t.Errorf("a Codex role lists Claude models: %v", got)
	}
	if got[0] != noneChoice || got[len(got)-1] != typeChoice {
		t.Errorf("choices = %v", got)
	}
}

func TestPickPopupLeavesNoOldHintBehindIt(t *testing.T) {
	for _, key := range []string{"model", "effort", "permission", "skip_permissions"} {
		s, h := identities(t)
		openPick(t, s, h, "Crew worker", key)
		text := detail(s, h)
		for _, old := range []string{"↵ picks", "Esc cancels"} {
			if strings.Contains(text, old) {
				t.Errorf("%s: old hint %q peeks out:\n%s", key, old, text)
			}
		}
		if !strings.Contains(text, "Esc back") {
			t.Errorf("%s: pop-up's own hint missing:\n%s", key, text)
		}
	}
}
