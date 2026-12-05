package tmuxdesk

import (
	"context"
	"strings"
	"testing"
)

// RestoreSize (ui turned off while an agent is shown) gives Arbor's pane the
// width it had before Size, and a panel's widening goes back first.
func TestSidebarRestoreSizeGivesBackTheWidthBeforeSizeAndWiden(t *testing.T) {
	sc := newScene(t)
	sc.start(sc.arbor)
	ctx := context.Background()
	if err := sc.sb.RestoreSize(ctx); err != nil || len(resizeCalls(sc)) != 0 {
		t.Fatalf("RestoreSize with nothing sized: err %v, calls %v", err, sc.srv.calls())
	}
	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, Shown)
	if err := sc.sb.Size(ctx, 35, 30); err != nil { // 66 -> 70
		t.Fatal(err)
	}
	if err := sc.sb.Widen(ctx); err != nil { // -> 120
		t.Fatal(err)
	}
	n := len(resizeCalls(sc))
	if err := sc.sb.RestoreSize(ctx); err != nil {
		t.Fatal(err)
	}
	calls := resizeCalls(sc)
	if len(calls) != n+2 || !strings.Contains(calls[n], "-t "+sc.arbor) || !strings.Contains(calls[n+1], "-t "+sc.arbor) || !strings.Contains(calls[n+1], "-x 66") {
		t.Errorf("want the widening undone, then Arbor's pane back at 66, got %v", calls[n:])
	}
	if sc.sb.Widened() {
		t.Error("still widened")
	}
	if err := sc.sb.RestoreSize(ctx); err != nil || len(resizeCalls(sc)) != n+2 {
		t.Error("a second RestoreSize resized again")
	}
}
