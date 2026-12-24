package settingsview

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestSettingsLinesTakeTheirGapsFromTheProgramsTable(t *testing.T) {
	for r, features := range map[SettingRow][]programs.Feature{
		RowSummaries:   {programs.Recap, programs.LastMessage},
		RowTeam:        {programs.PlainStart, programs.AgainOnResume},
		RowArborTools:  {programs.ArborTools},
		RowRules:       {programs.PlainStart},
		RowLeadPrompt:  {programs.LeadPrompt},
		RowLeadWorkers: {programs.WorkersWithoutAsking},
	} {
		for _, f := range features {
			if why := r.explanation(); !strings.Contains(why, programs.Without(f)) {
				t.Errorf("%s does not say %q:\n%s", r.Title(), programs.Without(f), why)
			}
		}
	}
	for _, r := range []SettingRow{RowArborTools, RowTeam} {
		if s := r.Title() + r.explanation(); strings.Contains(s, "every agent") {
			t.Errorf("promises every agent: %s", s)
		}
	}
}
