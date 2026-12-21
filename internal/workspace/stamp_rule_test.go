package workspace

import (
	"regexp"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/pipeline"
)

const stampRuleCommit = "0123456789abcdef0123456789abcdef01234567"

func TestStampRuleIsInLeadAndSpecialistLinesOnce(t *testing.T) {
	lead := LeadPositionLines("/t/team.md", nil, nil, true, "")
	spec := SpecialistLines("proj", "/b/brief.md", "/t/team.md")
	for name, got := range map[string]string{"lead": lead, "specialist": spec} {
		if n := strings.Count(got, StampRule); n != 1 {
			t.Errorf("%s lines hold the stamp rule %d times, want once", name, n)
		}
	}
}

func TestStampRuleExamplesAreReadByTheStampReader(t *testing.T) {
	forms := regexp.MustCompile(`"([^"]+)"`).FindAllStringSubmatch(StampRule, -1)
	if len(forms) != 7 {
		t.Fatalf("the rule shows %d forms, want 7", len(forms))
	}
	want := map[string]struct {
		kind pipeline.StampKind
		out  pipeline.Outcome
	}{
		"Review #N at COMMIT: clean":    {pipeline.StampReview, pipeline.OutcomeClean},
		"Review #N at COMMIT: findings": {pipeline.StampReview, pipeline.OutcomeFindings},
		"Test #N at COMMIT: clean":      {pipeline.StampTest, pipeline.OutcomeClean},
		"Test #N at COMMIT: findings":   {pipeline.StampTest, pipeline.OutcomeFindings},
		"Checks #N at COMMIT: passed":   {pipeline.StampChecks, pipeline.OutcomePassed},
		"Checks #N at COMMIT: failed":   {pipeline.StampChecks, pipeline.OutcomeFailed},
		"Ready #N at COMMIT":            {pipeline.StampReady, pipeline.OutcomeNotSaid},
	}
	for _, f := range forms {
		w, ok := want[f[1]]
		if !ok {
			t.Errorf("unexpected form %q", f[1])
			continue
		}
		line := strings.NewReplacer("N", "482", "COMMIT", stampRuleCommit).Replace(f[1])
		s, ok := pipeline.ParseStamp(line + "\nthe rest is free")
		if !ok || s.Kind != w.kind || s.Outcome != w.out || s.Number != 482 || s.Commit != stampRuleCommit {
			t.Errorf("%q parsed as %+v ok=%v", line, s, ok)
		}
	}
}

func TestStampReaderRefusesAWrappedFirstLine(t *testing.T) {
	plain := "Review #482 at " + stampRuleCommit + ": clean"
	if _, ok := pipeline.ParseStamp(plain); !ok {
		t.Fatalf("the plain form %q is not read", plain)
	}
	for _, wrapped := range []string{"`" + plain + "`", "**" + plain + "**", "\"" + plain + "\"", "> " + plain} {
		if s, ok := pipeline.ParseStamp(wrapped); ok {
			t.Errorf("%q was read as %+v", wrapped, s)
		}
	}
}
