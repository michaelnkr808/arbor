package workspace

import (
	"strings"
	"testing"
)

func TestTeamPanelBodyHidesTheLinesMeantForAgents(t *testing.T) {
	file := RenderTeam("web", []TeamMember{
		{Name: "bright-pine", Send: true},
		{Name: "sunny-oak", Message: "oak", Position: PositionLead, Line: "Plans the work."},
	})
	got := TeamPanelBody(TeamBody(file))
	for _, bad := range []string{"arbor send", "message it as", NoDescription} {
		if strings.Contains(got, bad) {
			t.Errorf("the panel text still has %q:\n%s", bad, got)
		}
	}
	for _, want := range []string{"- bright-pine: no summary yet", "- sunny-oak (lead): Plans the work."} {
		if !strings.Contains(got, want) {
			t.Errorf("the panel text lacks %q:\n%s", want, got)
		}
	}
}
