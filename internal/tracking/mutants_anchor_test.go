package tracking

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestMutantAnchorsExist fails when a mutant's anchor text is not found
// exactly once in its file (code moved or reworded), so a mutant cannot go
// stale without anyone noticing. It runs always and builds nothing.
func TestMutantAnchorsExist(t *testing.T) {
	for i, m := range mutants {
		src, err := os.ReadFile(filepath.Clean(m.file))
		if err != nil {
			t.Errorf("mutant %d: %v", i, err)
			continue
		}
		if n := strings.Count(string(src), m.old); n != 1 {
			t.Errorf("mutant %d: %s has %q %d times, want exactly once", i, m.file, m.old, n)
		}
	}
}
