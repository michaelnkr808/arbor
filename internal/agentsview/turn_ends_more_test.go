package agentsview

import (
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestAnEndWrittenTwiceIsSaidOnce(t *testing.T) {
	for name, seen := range map[string]bool{"seen at work": true, "never seen": false} {
		r := newEndsRig(t, nil)
		r.look(0, CodexIdle, nil)
		r.says(time.Second, "started ses_own")
		if seen {
			r.look(5*time.Second, CodexIdle, nil)
		}
		end := r.line(6*time.Second, "failed ses_own")
		r.file += end + end
		if got := r.look(10*time.Second, CodexIdle, nil); got != "failed" {
			t.Errorf("%s: said %q", name, got)
		}
		if got := r.look(15*time.Second, CodexIdle, nil); got != "" {
			t.Errorf("%s: said %q again", name, got)
		}
	}
}

func TestATurnSeenAtWorkSaysItsOwnEndNotALaterOnes(t *testing.T) {
	for want, says := range map[string][]string{
		"failed":          {"failed ses_own", "started ses_own", "stopped ses_own"},
		"finished":        {"finished ses_own", "started ses_own", "stopped ses_own"},
		"finished+failed": {"finished ses_own", "started ses_own", "failed ses_own"},
	} {
		r := newEndsRig(t, nil)
		r.look(0, CodexIdle, nil)
		r.says(time.Second, "started ses_own")
		r.look(5*time.Second, CodexIdle, nil)
		r.says(6*time.Second, says...)
		if got := r.look(10*time.Second, CodexIdle, nil); got != want {
			t.Errorf("said %q, want %q", got, want)
		}
		if records := recordsOf(t, r.m); len(records) != 1 {
			t.Errorf("%s: %d records", want, len(records))
		}
		if got := r.look(15*time.Second, CodexIdle, nil); got != "" {
			t.Errorf("%s: said %q again", want, got)
		}
	}
}

func TestAnUnseenTurnWithAHelperReachesRecentAndTheTimeline(t *testing.T) {
	r := newEndsRig(t, nil)
	r.look(0, CodexIdle, nil)
	records, turns := 0, 0
	for i := range 6 {
		at := time.Duration(i+1) * 5 * time.Second
		if i%3 == 0 {
			r.says(at-4*time.Second, "started ses_own", "made ses_helper ses_own", "started ses_helper", "finished ses_own", "finished ses_helper")
		}
		want := ""
		if i%3 == 1 {
			want = "finished"
		}
		if got := r.look(at, CodexIdle, nil); got != want {
			t.Errorf("look %d says %q, want %q", i+2, got, want)
		}
		if r.m.turnUnseen("opencode:oc") {
			turns++
		}
		for _, done := range recordsOf(t, r.m) {
			if done.Err != nil || done.Rec.HowItEnded != workspace.EndedFinished {
				t.Errorf("record %+v", done)
			}
			records++
		}
		r.m.history.Pending = nil
	}
	if records != 2 || turns != 2 {
		t.Errorf("%d records and %d turns of the timeline, want 2 of each", records, turns)
	}
}

func TestAFailureHeldForTheLimitBoxIsSaidAfterALongPause(t *testing.T) {
	r := newEndsRig(t, nil)
	r.look(0, CodexIdle, nil)
	r.says(4*time.Second, "started ses_own", "failed ses_own")
	if got := r.look(5*time.Second, CodexIdle, nil); got != "" {
		t.Fatalf("said %q at once", got)
	}
	if got := r.look(4*time.Minute, CodexIdle, nil); got != "failed" {
		t.Errorf("said %q after a pause", got)
	}
}
