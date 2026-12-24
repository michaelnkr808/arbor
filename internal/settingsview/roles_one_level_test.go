package settingsview

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestTheIdentitySummaryShowsOneLevelForAntigravity(t *testing.T) {
	text := func(lines []ui.PageLine) string {
		var out []string
		for _, l := range lines {
			out = append(out, l.Text)
		}
		return strings.Join(out, "\n")
	}
	const want = "gemini-4-hydrogen · medium effort"
	own := workspace.Role{Name: "Fx", Kind: workspace.RoleAgent, Backend: workspace.BackendAntigravity, Model: "gemini-4-hydrogen-low", Effort: "medium"}
	if got := text(roleSummaryLines(nil, own, "")); !strings.Contains(got, want) {
		t.Errorf("its own program: %q", got)
	}
	any := workspace.Role{Name: "Fx", Kind: workspace.RoleAgent,
		Models:  map[string]string{workspace.BackendAntigravity: "gemini-4-hydrogen-low", workspace.BackendGrok: "grok-low"},
		Efforts: map[string]string{workspace.BackendAntigravity: "medium", workspace.BackendGrok: "high"}}
	if got := text(programLines(any)); !strings.Contains(got, want) || !strings.Contains(got, "grok-low · high effort") {
		t.Errorf("a line for each program: %q", got)
	}
}
