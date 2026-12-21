package programs

import (
	"strings"
	"testing"
)

func TestAnOpenCodeAgentMayStartFromAnIdentityThroughItsSettingsFile(t *testing.T) {
	k := ByID(IDOpenCode)
	r := k.Rule(StartIdentity)
	if !r.Allowed || r.Reason != "" || !strings.Contains(r.Note, "instructions") || !strings.Contains(r.Note, "on every start") {
		t.Errorf("StartIdentity %+v", r)
	}
	if k.FirstPrompt != PromptConfig {
		t.Errorf("FirstPrompt %v", k.FirstPrompt)
	}
	l := k.Launch()
	if l.PromptConfigKey != "instructions" || l.ModelConfigEnv != "OPENCODE_CONFIG" || l.PromptFlag != "" {
		t.Errorf("launch %+v", l)
	}
	for _, other := range All() {
		if other.ID != IDOpenCode && (other.Launch().PromptConfigKey != "" || other.FirstPrompt == PromptConfig) {
			t.Errorf("%s names its prompt in a settings file", other.Name)
		}
	}
}

func TestAnOpenCodeAgentFromAnIdentityIsDrivenButNeverReviewsUnwatched(t *testing.T) {
	k := ByID(IDOpenCode)
	for _, a := range []Action{AutoReview, OutsideCheck} {
		if k.Allows(a) {
			t.Errorf("action %d is allowed", a)
		}
	}
	if r := k.Rule(Drive); !r.Allowed || r.Note == "" {
		t.Errorf("Drive %+v", r)
	}
}
