package settingsview

import (
	"strings"
	"testing"
)

func TestGeneralLabelsAreDistinctAndPlain(t *testing.T) {
	seen := map[string]SettingRow{}
	for _, r := range allSettingRows() {
		l := r.label()
		if other, dup := seen[l]; dup {
			t.Errorf("rows %q and %q are both called %q", r.Title(), other.Title(), l)
		}
		seen[l] = r
	}
	for _, jargon := range []string{"Poll", "Ctx wrap up", "Ctx close", "Hard stop", "Codex log read", "Retire idle"} {
		if _, bad := seen[jargon]; bad {
			t.Errorf("the label %q is still there", jargon)
		}
	}
}

func TestCodexChecksDoesNotClaimEveryAgentIsClaude(t *testing.T) {
	if strings.Contains(RowCodexChecks.explanation(), "Every agent here is Claude") {
		t.Errorf("%s", RowCodexChecks.explanation())
	}
}

func TestGeneralExplanationsFitTheRightPane(t *testing.T) {
	for _, r := range allSettingRows() {
		if n := len(r.explanation()); n > 600 {
			t.Errorf("%s: the explanation is %d characters long", r.Title(), n)
		}
	}
}

func TestLeadPromptShortValueSaysWhenTheDefaultFileIsNotThere(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	h := &fakeHost{ws: &fakeWS{}}
	s := newState(t, h, nil)
	if got := s.settingShortValue(RowLeadPrompt); strings.Contains(got, "lead-prompt.md") {
		t.Errorf("the list shows a file the user does not have: %q", got)
	}
}
