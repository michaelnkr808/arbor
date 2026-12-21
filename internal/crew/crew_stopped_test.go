package crew

import (
	"os"
	"path/filepath"
	"testing"
)

const stoppedID = "a689a0f6479c7c9f1"

func stoppedLead(t *testing.T, after string) *lead {
	t.Helper()
	l := newLead(t)
	for _, ext := range []string{".meta.json", ".jsonl"} {
		data, err := os.ReadFile(filepath.Join("testdata", "stopped", "agent-"+stoppedID+ext))
		if err != nil {
			t.Fatal(err)
		}
		text := string(data)
		if ext == ".jsonl" {
			text += after
		}
		l.write("agent-"+stoppedID+ext, text)
	}
	return l
}

func TestAWorkerItsLeadStoppedHasEnded(t *testing.T) {
	got := stoppedLead(t, "").read()
	if got.Err != nil || len(got.Workers) != 1 {
		t.Fatalf("lead = %+v", got)
	}
	w := got.Workers[0]
	if !w.Stopped || !w.Finished || w.Report.Status != ReportNone {
		t.Errorf("a worker whose transcript ends on the harness interruption is stopped and finished with no report: %+v", w)
	}
}

func TestAStoppedWorkerTheLeadResumedIsRunningAgain(t *testing.T) {
	for name, after := range map[string]string{
		"the lead wrote to it":  userRecord(t),
		"it went on working":    assistantTool(t, "t9", "Bash", map[string]any{"command": "ls"}),
		"both, then it reports": userRecord(t) + assistantText(t, "looking"),
	} {
		w := stoppedLead(t, after).read().Workers[0]
		if w.Stopped || w.Finished {
			t.Errorf("%s: a resumed worker is running again: %+v", name, w)
		}
	}
}

func TestAnInterruptionTheHarnessDidNotMarkIsNotAStop(t *testing.T) {
	l := newLead(t)
	l.write("agent-ddd.meta.json", runningMeta)
	l.write("agent-ddd.jsonl", userRecord(t)+assistantText(t, "working")+jsonLine(t, map[string]any{
		"type": "user", "message": map[string]any{"content": []any{map[string]any{"type": "text", "text": "[Request interrupted by user]"}}},
	}))
	if w := l.read().Workers[0]; w.Stopped || w.Finished {
		t.Errorf("only the harness's own marked line counts as a stop: %+v", w)
	}
}
