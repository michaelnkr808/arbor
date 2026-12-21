package workspace

import (
	"strings"
	"testing"
)

func TestTeamFileListsAnAgentThatCannotBeMessagedWithoutASendLine(t *testing.T) {
	file := RenderTeam("web", []TeamMember{{Name: "agy-one", NoMail: true, Line: "Runs the UI checks."}})
	if strings.Contains(file, "- agy-one (arbor send") || strings.Contains(file, "message it as agy-one") || !strings.Contains(file, "- agy-one (cannot receive messages): Runs the UI checks.") {
		t.Errorf("%s", file)
	}
	if got := TeamPanelBody(TeamBody(file)); !strings.Contains(got, "- agy-one (can't receive messages): Runs the UI checks.") {
		t.Errorf("panel: %s", got)
	}
	members := []TeamMember{{Name: "agy-one", NoMail: true}}
	if got := ParseTeamEdit(file, members); got["agy-one"] != "Runs the UI checks." {
		t.Errorf("edit: %v", got)
	}
}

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
