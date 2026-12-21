package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/machines"
)

func TestActCloseAsksTheDeskWithTheRowItNames(t *testing.T) {
	ops := alphaOps()
	ops.closeDone, ops.closeSaid = true, "closing alpha: it wraps up, then starts again as a new conversation"
	r := runActLine(t, ops, machines.ActRequest{Version: machines.ActVersion, Act: machines.ActClose, ID: "claude:a", Pane: "%7"})
	if !r.Done || r.Said != ops.closeSaid || len(ops.closes) != 1 || ops.closes[0] != "%7 claude:a alpha" {
		t.Fatalf("the answer %+v, asked %q", r, ops.closes)
	}
	if ops.locked != 0 || len(ops.replies) != 0 {
		t.Fatal("a close typed something itself or took the typing lock")
	}
	ops = alphaOps()
	r = runActLine(t, ops, machines.ActRequest{Version: machines.ActVersion, Act: machines.ActClose, ID: "opencode:o", Pane: "%8"})
	if r.Done || len(ops.closes) != 0 {
		t.Fatalf("a close of a row it refuses: %+v, asked %q", r, ops.closes)
	}
	ops = alphaOps()
	ops.closeSaid = "a close is already under way here; try again once it is done"
	r = runActLine(t, ops, machines.ActRequest{Version: machines.ActVersion, Act: machines.ActClose, ID: "claude:a", Pane: "%7"})
	if r.Done || r.Said != ops.closeSaid {
		t.Fatalf("the desk's refusal: %+v", r)
	}
}

func TestActCloseWithNoDeskRunningSaysToOpenIt(t *testing.T) {
	old := actCloseWait
	actCloseWait = 300 * time.Millisecond
	t.Cleanup(func() { actCloseWait = old })
	home := t.TempDir()
	done, said := closeThroughDesk(context.Background(), home, "%7", "claude:a", "alpha", time.Now)
	if done || !strings.Contains(said, "no Arbor is running there") || strings.Contains(said, "this computer") {
		t.Fatalf("done %v, said %q", done, said)
	}
	left, _ := filepath.Glob(filepath.Join(home, "*"))
	if len(left) != 0 {
		t.Fatalf("the request was left behind: %q", left)
	}
}
