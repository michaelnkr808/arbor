package settingsview

import (
	"os"
	"slices"
	"strings"
	"testing"
)

func TestAnyProgramSaysWhichLinesToClearFirst(t *testing.T) {
	for _, c := range []struct{ lines, want, not string }{
		{"model: opus\n", "set the Model line to (none) first", "Effort line"},
		{"effort: high\n", "set the Effort line to (none) first", "Model line"},
		{"model: opus\neffort: high\n", "set the Model and Effort lines to (none) first", ""},
	} {
		s, h := identities(t)
		path := h.real.RolePath("lead.md")
		text := "---\nname: Lead\nkind: agent\nbackend: claudecode\n" + c.lines + "---\nLead.\n"
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		s.reloadRoles(h, "lead.md")
		pickAny := func() {
			openPick(t, s, h, "Lead", "backend")
			s.page.roles.pickAt = slices.Index(s.page.roles.choices, "any program")
			keysPress(s, h, "enter")
		}
		pickAny()
		if got := s.page.roles.message; !strings.Contains(got, c.want) || c.not != "" && strings.Contains(got, c.not) {
			t.Errorf("%q: message %q", c.lines, got)
		}
		if data, _ := os.ReadFile(path); string(data) != text {
			t.Errorf("the file changed:\n%s", data)
		}
		for _, key := range []string{"model", "effort"} {
			openPick(t, s, h, "Lead", key)
			s.page.roles.pickAt = slices.Index(s.page.roles.choices, "(none)")
			keysPress(s, h, "enter")
		}
		pickAny()
		if data, _ := os.ReadFile(path); !strings.Contains(string(data), "backend: any\n") {
			t.Errorf("following the message did not work (%q):\n%s", s.page.roles.message, data)
		}
	}
}
