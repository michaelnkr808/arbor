package settingsview

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

var chainValues = map[string][2]string{
	workspace.BackendClaudeCode: {"opus", "high"}, workspace.BackendCodex: {"gpt-5.5", "xhigh"}, workspace.BackendOpenCode: {"opencode/big-pickle", ""},
	workspace.BackendGrok: {"grok-4", "low"}, workspace.BackendAntigravity: {"gemini-4-hydrogen-high", "low"}, workspace.BackendMuse: {"muse-large", "ultra"},
}

func pickValue(t *testing.T, s *State, h *identityHost, key, value string) {
	t.Helper()
	openPick(t, s, h, "Fx", key)
	at := slices.Index(s.page.roles.choices, value)
	if at < 0 {
		t.Fatalf("%s offers no %q: %v", key, value, s.page.roles.choices)
	}
	s.page.roles.pickAt = at
	keysPress(s, h, "enter")
	if msg := s.page.roles.message; msg != "" {
		t.Fatalf("%s=%s: %s", key, value, msg)
	}
}

func checkShownIsUsed(t *testing.T, s *State, h *identityHost, backend, model, effort string) {
	t.Helper()
	r := *s.SelectedRole().Role
	if m, e := roleFieldValue(r, "model"), roleFieldValue(r, "effort"); m != model || e != effort {
		t.Errorf("%s: the form shows %q %q, want %q %q", backend, m, e, model, effort)
	}
	roles, _, err := h.real.LoadRoles()
	role, ok := workspace.FindRole(roles, "Fx")
	if err != nil || !ok {
		t.Fatalf("no identity: %v", err)
	}
	if on := role.On(backend); role.Backend != backend || on.Model != model || on.Effort != effort {
		t.Errorf("%s: a start uses %q %q, want %q %q", backend, on.Model, on.Effort, model, effort)
	}
}

func TestAfterAnyProgramTheFormTheFileAndTheStartAgree(t *testing.T) {
	for _, id := range workspace.RoleBackends() {
		t.Run(programs.ByID(id).Name, func(t *testing.T) {
			s, h := identities(t)
			model, effort := chainValues[id][0], chainValues[id][1]
			text := "---\nname: Fx\nkind: agent\nbackend: " + id + "\nmodel: " + model + "\n"
			if effort != "" {
				text += "effort: " + effort + "\n"
			}
			path := h.real.RolePath("fx.md")
			writeTo(t, path, text+"---\nHi.\n")
			s.reloadRoles(h, "fx.md")
			other := workspace.BackendGrok
			if id == other {
				other = workspace.BackendMuse
			}
			for _, to := range []string{other, anyProgramChoice, id} {
				pickValue(t, s, h, "backend", to)
			}
			checkShownIsUsed(t, s, h, id, model, effort)
			data, _ := os.ReadFile(path)
			if got := string(data); !strings.Contains(got, "\nmodel: "+model+"\n") || strings.Contains(got, "model."+id) || strings.Contains(got, "effort."+id) {
				t.Errorf("file:\n%s", got)
			}
			pickValue(t, s, h, "model", noneChoice)
			checkShownIsUsed(t, s, h, id, "", effort)
		})
	}
}

func TestAHandWrittenFileWithBothLinesShowsAndEditsTheOneThatIsUsed(t *testing.T) {
	for _, id := range workspace.RoleBackends() {
		t.Run(programs.ByID(id).Name, func(t *testing.T) {
			s, h := identities(t)
			model, effort := chainValues[id][0], chainValues[id][1]
			text := "---\nname: Fx\nkind: agent\nbackend: " + id + "\nmodel: old-model\nmodel." + id + ": " + model + "\n"
			if effort != "" {
				text += "effort." + id + ": " + effort + "\n"
			}
			path := h.real.RolePath("fx.md")
			writeTo(t, path, text+"---\nHi.\n")
			s.reloadRoles(h, "fx.md")
			checkShownIsUsed(t, s, h, id, model, effort)
			selectRow(t, s, "Fx")
			if text := detail(s, h); strings.Contains(text, "On "+programs.ByID(id).Name+":") {
				t.Errorf("the value is shown twice:\n%s", text)
			}
			keysPress(s, h, "enter")
			if !s.saveRoleField(h, "model", model+"-2") {
				t.Fatal(s.page.roles.message)
			}
			checkShownIsUsed(t, s, h, id, model+"-2", effort)
			pickValue(t, s, h, "model", noneChoice)
			checkShownIsUsed(t, s, h, id, "", effort)
		})
	}
}
