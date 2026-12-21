package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkAfterTheCutCloseSummaryGetsAnOrdinaryClose(t *testing.T) {
	r := newCloseEnv(t)
	r.ask(t, "spec")
	r.cutByQuit(t)
	r.typedInto(t, "spec", closeLine)
	r.says(t, "spec", closeSummaryText)
	r.typedInto(t, "spec", "normal work after the cut")
	r.says(t, "spec", "ok: normal work after the cut")
	if note := r.startLook(t, ""); !strings.Contains(note, "has worked since") {
		t.Fatalf("start notice %q", note)
	}
	colon(r.m, "close spec")
	if r.m.closing.phase != closeConfirm || !strings.Contains(r.m.closePrompt(), "has worked since") || !strings.Contains(r.m.closePrompt(), "runs /close again") {
		t.Fatalf("question %q notice %q", r.m.closePrompt(), r.m.notice)
	}
	closeStep(r.m, pressCmd(r.m, "y"))
	if r.stops != 0 || closeSends(r) != 2 || r.m.closing.phase != closeWaiting {
		t.Fatalf("stops %d sends %d phase %v notice %q", r.stops, closeSends(r), r.m.closing.phase, r.m.notice)
	}
}

func TestAMessageBetweenTheQuestionAndYStopsAPickUp(t *testing.T) {
	r := newCloseEnv(t)
	r.ask(t, "spec")
	r.cutByQuit(t)
	r.typedInto(t, "spec", closeLine)
	r.says(t, "spec", closeSummaryText)
	r.startLook(t, "")
	colon(r.m, "close spec")
	if r.m.closing.pick != pickStop {
		t.Fatalf("no pick-up: %v %q", r.m.closing.pick, r.m.notice)
	}
	r.typedInto(t, "spec", "moved meanwhile")
	r.says(t, "spec", "ok")
	closeStep(r.m, pressCmd(r.m, "y"))
	if r.stops != 0 || closeSends(r) != 1 || r.m.closing.phase != closeNone || !strings.Contains(r.m.notice, "Not closed: spec changed since the question") {
		t.Fatalf("stops %d sends %d phase %v notice %q", r.stops, closeSends(r), r.m.closing.phase, r.m.notice)
	}
}

func TestAnUnreadableLineAfterTheSummaryCountsAsWork(t *testing.T) {
	r := newCloseEnv(t)
	r.ask(t, "spec")
	r.cutByQuit(t)
	r.typedInto(t, "spec", closeLine)
	r.says(t, "spec", closeSummaryText)
	f, err := os.OpenFile(filepath.Join(filepath.Dir(r.transcript), "sess-spec.jsonl"), os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString("{not json\n")
	f.Close()
	r.startLook(t, "")
	colon(r.m, "close spec")
	if r.m.closing.pick == pickStop {
		t.Fatalf("a pick-up over a line it can't read: %q", r.m.closePrompt())
	}
}
