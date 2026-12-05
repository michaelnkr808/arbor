package settingsview

import (
	"os"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

// These tests cover variants nested under their parent in the Identities page,
// and r (rename).

func rowTexts(s *State) []string {
	var out []string
	for _, r := range s.RoleRows() {
		out = append(out, r.Text)
	}
	return out
}

// hasRow reports whether some row's text contains want.
func hasRow(s *State, want string) bool {
	for _, t := range rowTexts(s) {
		if strings.Contains(t, want) {
			return true
		}
	}
	return false
}

// makeVariant presses v on the row of base and types a name.
func makeVariant(t *testing.T, s *State, h *identityHost, base, name string) {
	t.Helper()
	selectRow(t, s, base)
	keysPress(s, h, "v")
	s.RoleInput().SetValue(name)
	s.HandleKey(h, press("enter"))
}

func TestAVariantNestsUnderItsParentFoldedByDefaultAndSpaceOpensAndCloses(t *testing.T) {
	s, h := identities(t)
	makeVariant(t, s, h, "Lead", "Research lead")
	// A variant just made is on screen: its parent opened for it.
	if !hasRow(s, "└ Research lead") || !hasRow(s, "▾ Lead") {
		t.Fatalf("after v: %v", rowTexts(s))
	}
	// A fresh tab (a reload of the state) starts folded.
	s2, h2 := identities(t)
	if err := h2.real.CreateRoleVariant("lead.md", "research-lead.md", "Research lead"); err != nil {
		t.Fatal(err)
	}
	s2.reloadRoles(h2, "")
	if hasRow(s2, "Research lead") || !hasRow(s2, "▸ Lead") {
		t.Fatalf("folded by default: %v", rowTexts(s2))
	}
	selectRow(t, s2, "Lead")
	keysPress(s2, h2, " ")
	if !hasRow(s2, "└ Research lead") || !hasRow(s2, "▾ Lead") {
		t.Fatalf("after space: %v", rowTexts(s2))
	}
	// The variant sits right under its parent.
	rows := rowTexts(s2)
	for i, r := range rows {
		if strings.Contains(r, "Lead") && !strings.Contains(rows[i+1], "└ Research lead") {
			t.Errorf("row after the parent = %q", rows[i+1])
		}
	}
	keysPress(s2, h2, " ")
	if hasRow(s2, "Research lead") || !hasRow(s2, "▸ Lead") {
		t.Fatalf("after second space: %v", rowTexts(s2))
	}
	// za, zo and zc work too.
	keysPress(s2, h2, "z", "o")
	if !hasRow(s2, "└ Research lead") {
		t.Errorf("zo: %v", rowTexts(s2))
	}
	keysPress(s2, h2, "z", "c")
	if hasRow(s2, "Research lead") {
		t.Errorf("zc: %v", rowTexts(s2))
	}
	keysPress(s2, h2, "z", "a")
	if !hasRow(s2, "└ Research lead") {
		t.Errorf("za: %v", rowTexts(s2))
	}
	// Closing from the variant's own row puts the cursor on the parent.
	selectRow(t, s2, "Research lead")
	keysPress(s2, h2, "z", "c")
	if sel := s2.SelectedRole(); sel.Role == nil || sel.Role.Name != "Lead" {
		t.Errorf("cursor after zc on a variant = %+v", sel)
	}
	// The open state is kept while the tab is left and re-entered.
	keysPress(s2, h2, " ")
	s2.HandleKey(h2, press("["))
	s2.HandleKey(h2, press("]"))
	if !hasRow(s2, "└ Research lead") {
		t.Errorf("opening not kept: %v", rowTexts(s2))
	}
}

func TestAVariantWithAMissingParentShowsAsATopLevelRole(t *testing.T) {
	s, h := identities(t)
	writeTo(t, h.real.RolePath("orphan.md"), "---\nname: Orphan\nvariant_of: Nobody\nkind: agent\nbackend: claudecode\n---\nhi\n")
	s.reloadRoles(h, "")
	if !hasRow(s, "Orphan") || hasRow(s, "└ Orphan") {
		t.Fatalf("rows: %v", rowTexts(s))
	}
	selectRow(t, s, "Orphan")
	if d := detail(s, h); !strings.Contains(d, "Variant of: Nobody (missing)") {
		t.Errorf("detail = %s", d)
	}
}

func TestTheDetailPaneSaysWhichRoleAVariantIsBasedOn(t *testing.T) {
	s, h := identities(t)
	makeVariant(t, s, h, "Lead", "Research lead")
	if d := detail(s, h); !strings.Contains(d, "Variant of: Lead") || strings.Contains(d, "(missing)") {
		t.Errorf("detail = %s", d)
	}
	selectRow(t, s, "Lead")
	if d := detail(s, h); strings.Contains(d, "Variant of") {
		t.Errorf("a plain role says it is a variant: %s", d)
	}
}

func TestAnOldVariantWithoutVariantOfIsNestedWithoutRewritingItsFile(t *testing.T) {
	s, h := identities(t)
	old := "---\nname: Old one\nkind: agent\nbackend: claudecode\nprompt_file: ~/.claude/lead-prompt.md\n---\nextra\n"
	writeTo(t, h.real.RolePath("old-one.md"), old)
	s.reloadRoles(h, "")
	if hasRow(s, "Old one") || !hasRow(s, "▸ Lead") {
		t.Fatalf("rows: %v", rowTexts(s))
	}
	if data, _ := os.ReadFile(h.real.RolePath("old-one.md")); string(data) != old {
		t.Errorf("the file was rewritten:\n%s", data)
	}
}

func startRename(t *testing.T, s *State, h *identityHost, row, name string) {
	t.Helper()
	selectRow(t, s, row)
	keysPress(s, h, "r")
	if s.RoleMode() != RoleName {
		t.Fatalf("mode = %v", s.RoleMode())
	}
	s.RoleInput().SetValue(name)
	s.HandleKey(h, press("enter"))
}

func TestRRenamesARoleAndMovesItsFileAndFollowsVariants(t *testing.T) {
	s, h := identities(t)
	makeVariant(t, s, h, "Lead", "Research lead")
	selectRow(t, s, "Lead")
	keysPress(s, h, "r")
	if got := s.RoleInput().Value(); got != "Lead" {
		t.Errorf("prefill = %q", got)
	}
	s.RoleInput().SetValue("Boss")
	s.HandleKey(h, press("enter"))
	if s.RoleMode() != RoleList {
		t.Fatalf("mode = %v, message %q", s.RoleMode(), s.page.roles.message)
	}
	if _, err := os.Stat(h.real.RolePath("lead.md")); !os.IsNotExist(err) {
		t.Error("lead.md is still there")
	}
	if data, _ := os.ReadFile(h.real.RolePath("boss.md")); !strings.Contains(string(data), "name: Boss\n") {
		t.Errorf("boss.md:\n%s", data)
	}
	if data, _ := os.ReadFile(h.real.RolePath("research-lead.md")); !strings.Contains(string(data), "variant_of: Boss\n") {
		t.Errorf("variant:\n%s", data)
	}
	if sel := s.SelectedRole(); sel.Role == nil || sel.Role.Name != "Boss" {
		t.Errorf("selected = %+v", sel)
	}
	if !hasRow(s, "Boss") {
		t.Errorf("rows: %v", rowTexts(s))
	}
}

func TestRRefusesATakenOrEmptyNameAndKeepsTheBoxOpen(t *testing.T) {
	s, h := identities(t)
	startRename(t, s, h, "Lead", "worker")
	if s.RoleMode() != RoleName || !strings.Contains(s.page.roles.message, "already called") {
		t.Errorf("taken: mode %v message %q", s.RoleMode(), s.page.roles.message)
	}
	s.RoleInput().SetValue("   ")
	s.HandleKey(h, press("enter"))
	if s.RoleMode() != RoleName || s.page.roles.message == "" {
		t.Errorf("empty: mode %v", s.RoleMode())
	}
	if _, err := os.Stat(h.real.RolePath("lead.md")); err != nil {
		t.Errorf("lead.md gone: %v", err)
	}
	s.HandleKey(h, press("esc"))
	if s.RoleMode() != RoleList {
		t.Errorf("esc: mode %v", s.RoleMode())
	}
}

// keep the workspace import used even if the tests above change
var _ = workspace.ErrRoleExists
