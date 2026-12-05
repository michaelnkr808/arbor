package scenario

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// An identity can carry default extra flags (an extra_flags line in its
// file): picking it in the c picker fills the Command line with them, and
// the agent starts with them as separate words; flags the start refuses are
// refused as typed ones are.
func TestIdentityExtraFlagsFillTheCommandLine(t *testing.T) {
	d, pane := open(t)
	roles := filepath.Join(d.ArborHome, "roles")
	if err := os.MkdirAll(roles, 0o700); err != nil {
		t.Fatal(err)
	}
	role := "---\nname: Flagged\nkind: agent\nbackend: claudecode\nextra_flags: " + scenarioFlags + "\n---\nYou help with tests.\n"
	if err := os.WriteFile(filepath.Join(roles, "flagged.md"), []byte(role), 0o600); err != nil {
		t.Fatal(err)
	}
	before := len(d.Agents())
	d.Press(pane, "c", "the start picker", func(s string) bool { return strings.Contains(s, "Start an agent") })
	d.Press(pane, "j", "the More line", func(s string) bool { return strings.Contains(s, "More") })
	d.Keys(pane, "Enter")
	d.WaitText(pane, "Identity: none")
	d.Keys(pane, "j")
	s := d.Press(pane, "Enter", "the Identity pop-up", func(s string) bool {
		return strings.Contains(s, "none (plain Claude Code)") && strings.Contains(s, "Flagged")
	})
	steps := -1
	for _, l := range strings.Split(s, "\n") {
		switch {
		case strings.Contains(l, "none (plain Claude Code)"):
			steps = 0
		case steps >= 0 && strings.Contains(l, "Flagged"):
			goto found
		case steps >= 0 && strings.TrimSpace(strings.Trim(l, "│ ")) != "":
			steps++
		}
	}
	t.Fatalf("Flagged is not in the Identity pop-up:\n%s", s)
found:
	for i := 0; i <= steps; i++ { // Flagged is steps+1 rows under none
		d.Keys(pane, "j")
	}
	d.Keys(pane, "Enter")
	d.WaitScreen(pane, "Flagged as the identity with its flags on the Command line", func(s string) bool {
		return strings.Contains(s, "Flagged ·") && strings.Contains(s, scenarioFlags)
	})
	s = d.Press(pane, "Enter", "the name question", func(s string) bool { return nameLine.MatchString(s) })
	name := nameLine.FindStringSubmatch(s)[1]
	d.Keys(pane, "Enter")
	d.Wait("agent "+name+" to run", Timeout, func() bool { return len(d.Agents()) > before && d.HasSession(name) })
	waitFlagCalls(d, "the start as Flagged", 1)
}
