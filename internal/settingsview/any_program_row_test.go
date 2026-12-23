package settingsview

import (
	"os"
	"slices"
	"strings"
	"testing"
)

func TestTheProgramLineOffersAnyProgramForAnAgentIdentityAndSavesBackendAny(t *testing.T) {
	s, h := identities(t)
	path := h.real.RolePath("lead.md")
	openPick(t, s, h, "Lead", "backend")
	at := slices.Index(s.page.roles.choices, "any program")
	if at < 0 {
		t.Fatalf("choices %v lack %q", s.page.roles.choices, "any program")
	}
	s.page.roles.pickAt = at
	keysPress(s, h, "enter")
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "backend: any\n") {
		t.Fatalf("not saved as backend: any:\n%s", data)
	}
	keysPress(s, h, "esc")
	selectRow(t, s, "Lead")
	var tag string
	for _, row := range s.RoleRows() {
		if row.Text == "Lead" {
			tag = row.Tag
		}
	}
	if tag != "any program" {
		t.Errorf("the list's tag is %q, want %q", tag, "any program")
	}
	if text := detail(s, h); !strings.Contains(text, "any program agent") {
		t.Errorf("the detail does not say any program:\n%s", text)
	}
	openPick(t, s, h, "Lead", "backend")
	if got := s.page.roles.choices[s.page.roles.pickAt]; got != "any program" {
		t.Errorf("the pop-up opens on %q, want %q", got, "any program")
	}
}

func TestTheProgramLineOffersNoAnyProgramForAHeadlessIdentity(t *testing.T) {
	s, h := identities(t)
	openPick(t, s, h, "Crew worker", "backend")
	if slices.Contains(s.page.roles.choices, "any program") {
		t.Errorf("a headless identity was offered %q: %v", "any program", s.page.roles.choices)
	}
}
