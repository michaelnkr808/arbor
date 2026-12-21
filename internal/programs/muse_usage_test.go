package programs

import (
	"strings"
	"testing"
)

func TestMuseCodeUsageIsRefusedWithTheReasonItNeedsAMetaAccountOrALocalModel(t *testing.T) {
	k := ByID(IDMuse)
	why := k.Rule(Usage).Reason
	if k.Allows(Usage) || !strings.Contains(why, "Meta account") {
		t.Errorf("usage %+v", k.Rule(Usage))
	}
	if k.FirstPrompt != PromptArg {
		t.Errorf("an identity's prompt goes in as %v, want its launch argument", k.FirstPrompt)
	}
}
