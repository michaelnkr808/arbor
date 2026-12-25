package programs

import (
	"strings"
	"testing"
)

func TestEveryProgramMayLead(t *testing.T) {
	for _, k := range All() {
		if ok, why := k.May(Lead); !ok || why != "" {
			t.Errorf("%s: %v %q", k.Name, ok, why)
		}
		if k.Lacks(LeadPrompt) != "" && !strings.HasPrefix(k.Lacks(LeadPrompt), "Arbor hasn't built ") {
			t.Errorf("%s: the lead prompt says %q", k.Name, k.Lacks(LeadPrompt))
		}
	}
	for _, k := range []Kind{ByID(""), ByID("zzz"), ByRuntime("zzz")} {
		if ok, why := k.May(Lead); ok || why == "" {
			t.Errorf("%q may lead: %q", k.Name, why)
		}
	}
}

func TestAProgramAutopilotDoesNotTakeSaysWhatIsNotBuilt(t *testing.T) {
	refused := 0
	for _, k := range All() {
		ok, why := k.May(Drive)
		if ok {
			continue
		}
		refused++
		if !strings.HasPrefix(why, "Arbor hasn't built autopilot's ") || !strings.Contains(why, k.Name) || strings.Contains(why, "never types") {
			t.Errorf("%s: %q", k.Name, why)
		}
	}
	if refused != 3 {
		t.Errorf("autopilot refuses %d programs, want 3", refused)
	}
}

func TestTheLeadRuleOfEveryProgramNamesRealCode(t *testing.T) {
	for _, k := range All() {
		ref := k.Rule(Lead).Ref
		if ref == "" {
			t.Errorf("%s names no code", k.Name)
			continue
		}
		for _, part := range strings.Split(ref, "; ") {
			path, funcs, _ := strings.Cut(part, " ")
			for _, fn := range strings.Split(funcs, ", ") {
				if funcBody(source(t, path), fn) == "" {
					t.Errorf("%s: %s has no func %s", k.Name, path, fn)
				}
			}
		}
	}
}
