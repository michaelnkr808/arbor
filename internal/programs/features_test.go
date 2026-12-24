package programs

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestEveryProgramAnswersEveryFeature(t *testing.T) {
	if len(Features()) < 20 {
		t.Fatalf("only %d features", len(Features()))
	}
	for _, k := range All() {
		for f := Feature(1); int(f) <= len(Features()); f++ {
			if f.String() == "" {
				t.Errorf("feature %d has no name", f)
			}
			r, ok := k.features[f]
			switch {
			case !ok:
				t.Errorf("%s has no answer for %q", k.Name, f)
			case !r.Allowed && strings.TrimSpace(r.Reason) == "":
				t.Errorf("%s: %q is refused with no reason", k.Name, f)
			case r.Allowed && r.Reason != "":
				t.Errorf("%s: %q is allowed but has the reason %q", k.Name, f, r.Reason)
			case !r.Allowed && !strings.Contains(r.Reason, programWord):
				t.Errorf("%s: the reason for %q does not name the program: %q", k.Name, f, r.Reason)
			}
		}
		if len(k.features) != len(Features()) {
			t.Errorf("%s answers %d features, want %d", k.Name, len(k.features), len(Features()))
		}
	}
}

func TestAFeatureReasonSaysArborHasNotBuiltIt(t *testing.T) {
	for _, k := range All() {
		for _, f := range Features() {
			why := k.Lacks(f)
			if why == "" || f == NumberedAnswers || f == LeadPrompt && !k.Allows(Drive) {
				continue
			}
			if !strings.HasPrefix(why, "Arbor hasn't built ") || !strings.Contains(why, k.Name) || strings.Contains(why, programWord) {
				t.Errorf("%s, %q: %q", k.Name, f, why)
			}
		}
	}
}

func TestTheLeadPromptIsMissingOnlyWhereAnAgentCanLead(t *testing.T) {
	for _, k := range All() {
		why := k.Lacks(LeadPrompt)
		if k.Allows(Drive) == strings.Contains(why, "can't lead") {
			t.Errorf("%s can lead: %v, but the lead prompt says %q", k.Name, k.Allows(Drive), why)
		}
		if strings.Contains(why, "never types") {
			t.Errorf("%s takes the mail of arbor send, but the lead prompt says %q", k.Name, why)
		}
		if !k.Allows(Drive) && strings.Contains(why, "yet") {
			t.Errorf("%s can't lead, but the lead prompt is promised: %q", k.Name, why)
		}
	}
}

func TestAProgramWithoutAnAnswerIsRefusedWithAReason(t *testing.T) {
	for _, k := range []Kind{ByID("nobody"), {ID: "x", Name: "X", rules: map[Action]Rule{}}} {
		if k.Has(Recap) || k.Lacks(Recap) == "" {
			t.Errorf("%q: %v %q", k.Name, k.Has(Recap), k.Lacks(Recap))
		}
	}
}

func TestWithAndWithoutNameEveryProgramOnce(t *testing.T) {
	for _, f := range Features() {
		with, without := With(f), Without(f)
		for _, k := range All() {
			if strings.Contains(with, k.Name) == strings.Contains(without, k.Name) {
				t.Errorf("%q: %s is in both or neither of %q and %q", f, k.Name, with, without)
			}
		}
	}
	if got := Without(ArborTools); got != "Arbor hasn't built handing its own tools (team, messages, workers) to Grok Build or Antigravity yet." {
		t.Errorf("%q", got)
	}
}

func TestFeaturesAgreeWithTheLaunchFacts(t *testing.T) {
	for _, k := range All() {
		l := k.Launch()
		if k.Has(ExtraFlags) != l.ExtraFlags {
			t.Errorf("%s: extra flags %v, launch %v", k.Name, k.Has(ExtraFlags), l.ExtraFlags)
		}
		if k.Has(PermissionModes) != slices.Contains(l.Order, PartPermission) {
			t.Errorf("%s: permission modes %v, launch order %v", k.Name, k.Has(PermissionModes), l.Order)
		}
		if k.Has(Effort) != (l.EffortFlag != "") {
			t.Errorf("%s: effort %v, flag %q", k.Name, k.Has(Effort), l.EffortFlag)
		}
		if _, asks := k.ModelCatalog(); k.Has(ModelList) != asks {
			t.Errorf("%s: model list %v, catalog %v", k.Name, k.Has(ModelList), asks)
		}
	}
}

func TestTheSupportNoteSaysReplyPauseRestartAndCloseWork(t *testing.T) {
	for _, id := range []string{IDGrok, IDAntigravity, IDMuse} {
		if note := ByID(id).SupportNote(); !strings.Contains(note, "reply, pause, restart and close work on it") {
			t.Errorf("%s: %q", id, note)
		}
	}
}

func TestTheReferencePageHasEveryAnswer(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "docs", "reference", "programs.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range Features() {
		line := "| " + f.String() + " | " + With(f) + " | " + Without(f) + " |\n"
		if !strings.Contains(string(b), line) {
			t.Errorf("docs/reference/programs.md lacks the line\n%s", line)
		}
		for _, k := range All() {
			note := "- " + f.String() + ", on " + k.Name + ": " + k.Feature(f).Note + ".\n"
			if k.Feature(f).Note != "" && !strings.Contains(string(b), note) {
				t.Errorf("docs/reference/programs.md lacks the condition\n%s", note)
			}
		}
	}
}
