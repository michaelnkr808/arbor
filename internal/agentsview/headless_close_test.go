package agentsview

import (
	"sync"
	"testing"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

// Close is called from the deferred cleanup and from the signal watcher at
// once; under -race this fails if the two touch shared state unguarded.
func TestHeadlessCloseTwiceFromTwoGoroutines(t *testing.T) {
	h := NewHeadless(workspace.Open(t.TempDir()), HeadlessConfig{})
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			h.Close()
			h.Poll()
		}()
	}
	wg.Wait()
	if h.Poll() {
		t.Fatal("Poll worked after Close")
	}
}
