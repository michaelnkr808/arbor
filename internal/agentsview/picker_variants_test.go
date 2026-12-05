package agentsview

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

// The Identity pop-up puts each variant right under its parent, indented with a
// corner, and its faint note starts with "variant of <parent>".
func TestTheIdentityListHasVariantsUnderTheirParent(t *testing.T) {
	s, _, _, _ := newState(t)
	roles := []workspace.Role{
		{Name: "Alpha", Kind: workspace.RoleAgent, Backend: "claudecode"},
		{Name: "Lead", Kind: workspace.RoleAgent, Backend: "claudecode"},
		{Name: "Research lead", Kind: workspace.RoleAgent, Backend: "claudecode", VariantOf: "Lead"},
		{Name: "Lost", Kind: workspace.RoleAgent, Backend: "claudecode", VariantOf: "Gone"},
		{Name: "Reviewer", Kind: workspace.RoleReview, Backend: "claudecode"}, // not an agent role: not listed
	}
	var labels []string
	var details []string
	for _, c := range s.BuildIdentities(roles) {
		labels = append(labels, c.Label())
		details = append(details, c.Detail())
	}
	got := strings.Join(labels, "|")
	want := "Alpha|Lead|└ Research lead|Lost"
	if got != want {
		t.Errorf("labels = %s, want %s", got, want)
	}
	if details[2] != "variant of Lead" {
		t.Errorf("variant detail = %q", details[2])
	}
	// A variant whose parent is missing is a normal top-level row.
	if !strings.HasPrefix(details[3], "variant of Gone (missing)") {
		t.Errorf("missing-parent detail = %q", details[3])
	}
	if strings.Contains(details[1], "variant of") {
		t.Errorf("a plain role says it is a variant: %q", details[1])
	}
}

func menuNamesOf(p *agentPicker) []string {
	var out []string
	for _, it := range p.Menu.items {
		out = append(out, it.name)
	}
	return out
}

// Variants start folded under their base; space opens and closes the base
// under the cursor, h closes from a variant, and Enter still chooses the line
// under the cursor (a base chooses itself and does not open).
func TestIdentityPopupFoldsVariantsUnderTheirBase(t *testing.T) {
	s := newStartRig(t).s
	roles := []workspace.Role{
		{Name: "Lead", Kind: workspace.RoleAgent, Backend: "claudecode"},
		{Name: "Research lead", Kind: workspace.RoleAgent, Backend: "claudecode", VariantOf: "Lead"},
		{Name: "Worker", Kind: workspace.RoleHeadless, Backend: "claudecode"},
		{Name: "Fold", Kind: workspace.RoleHeadless, Backend: "claudecode"}, // Arbor's own: not listed
	}
	p := &agentPicker{Identities: s.BuildIdentities(roles)}
	s.openMenu(p, choiceIdentity)
	if got := strings.Join(menuNamesOf(p), "|"); got != "  none (plain Claude Code)|▸ Lead|  Worker|  New identity…" {
		t.Fatalf("folded list = %s", got)
	}
	p.Menu.cursor = 1
	s.menuKey(p, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(" ")})
	if got := strings.Join(menuNamesOf(p), "|"); got != "  none (plain Claude Code)|▾ Lead|  └ Research lead|  Worker|  New identity…" {
		t.Fatalf("opened list = %s", got)
	}
	if p.Menu.cursor != 1 {
		t.Errorf("the cursor left the base: %d", p.Menu.cursor)
	}
	// h on a variant closes its base and goes to it.
	p.Menu.cursor = 2
	s.menuKey(p, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("h")})
	if got := strings.Join(menuNamesOf(p), "|"); !strings.Contains(got, "▸ Lead") || strings.Contains(got, "Research") || p.Menu.cursor != 1 {
		t.Fatalf("h on a variant: %s cursor %d", got, p.Menu.cursor)
	}
	// l opens it again; Enter on a variant chooses the variant.
	s.menuKey(p, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("l")})
	p.Menu.cursor = 2
	s.menuKey(p, enterPress)
	if p.Identity == nil || p.Identity.Role.Name != "Research lead" {
		t.Fatalf("Enter on the variant chose %+v", p.Identity)
	}
	// Reopened with a variant chosen, its base is open and the cursor is on it.
	s.openMenu(p, choiceIdentity)
	if got := strings.Join(menuNamesOf(p), "|"); !strings.Contains(got, "▾ Lead|  └ Research lead") || p.Menu.cursor != 2 {
		t.Fatalf("reopened: %s cursor %d", got, p.Menu.cursor)
	}
	// Enter on a closed base chooses the base and nothing opens.
	p.Identity = nil
	s.openMenu(p, choiceIdentity)
	p.Menu.cursor = 1
	s.menuKey(p, enterPress)
	if p.Identity == nil || p.Identity.Role.Name != "Lead" {
		t.Fatalf("Enter on the base chose %+v", p.Identity)
	}
}
