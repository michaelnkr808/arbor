package workspace

import (
	"os"
	"strings"
	"testing"
)

func TestAHugeLookedFileReadsAsDamaged(t *testing.T) {
	w := Open(t.TempDir())
	big := `{"projects": {"p1": "2026-12-16T10:00:00Z"}, "pad": "` + strings.Repeat("x", 2<<20) + `"}`
	if err := os.WriteFile(w.lookedPath(), []byte(big), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := w.ReadLooked()
	if err == nil || len(got) != 0 {
		t.Errorf("a 2 MB looked.json read as %v, %v", got, err)
	}
}
