package gitwork

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestAPrunedTurnRecordIsErrTurnSnapshotMissing(t *testing.T) {
	e := newTurnEnv(t)
	base := e.baseline(t)
	write(t, filepath.Join(e.repo, "f.txt"), "dropped\n")
	dropped := e.capture(t, base)
	if err := e.ts.GC(ctx); err != nil {
		t.Fatal(err)
	}
	if ok, _ := e.ts.HasRecord(dropped.Record); ok {
		t.Fatal("the unreferenced record survived the store gc")
	}
	if _, err := e.ts.DiffTurn(ctx, dropped.Record, 0); !errors.Is(err, ErrTurnSnapshotMissing) {
		t.Errorf("DiffTurn of a pruned record: %v", err)
	}
	if _, _, err := e.ts.DiffTurnStat(ctx, dropped.Record); !errors.Is(err, ErrTurnSnapshotMissing) {
		t.Errorf("DiffTurnStat of a pruned record: %v", err)
	}
}
