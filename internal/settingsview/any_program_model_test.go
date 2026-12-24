package settingsview

import (
	"os"
	"slices"
	"strings"
	"testing"
)

func TestAnyProgramKeepsThePlainLinesForTheProgramItHad(t *testing.T) {
	for _, c := range []struct{ lines, want string }{
		{"model: opus\n", "model.claudecode: opus\n"},
		{"effort: high\n", "effort.claudecode: high\n"},
		{"model: opus\neffort: high\n", "model.claudecode: opus\neffort.claudecode: high\n"},
	} {
		s, h := identities(t)
		path := h.real.RolePath("lead.md")
		text := "---\nname: Lead\nkind: agent\nbackend: claudecode\n" + c.lines + "---\nLead.\n"
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		s.reloadRoles(h, "lead.md")
		pick := func(choice string) string {
			openPick(t, s, h, "Lead", "backend")
			s.page.roles.pickAt = slices.Index(s.page.roles.choices, choice)
			keysPress(s, h, "enter")
			if msg := s.page.roles.message; msg != "" {
				t.Errorf("%q to %s: %q", c.lines, choice, msg)
			}
			data, _ := os.ReadFile(path)
			return string(data)
		}
		if got := pick("any program"); !strings.Contains(got, "backend: any\n"+c.want+"---\n") {
			t.Errorf("any program:\n%s", got)
		}
		if got := pick("claudecode"); got != text {
			t.Errorf("back again:\n%s", got)
		}
	}
}
