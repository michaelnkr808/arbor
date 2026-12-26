package tmuxdesk

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestServerStartNotesDoesNotKeepTheWholeAnswer(t *testing.T) {
	const sessions = 8
	dir := t.TempDir()
	var answer strings.Builder
	for i := range sessions {
		fmt.Fprintf(&answer, "1794690686:80141\t$%d\t%s\n", i, "on")
		answer.WriteString(strings.Repeat("1794690686:80141\t$999\t\n", 4000))
	}
	answerFile := filepath.Join(dir, "answer")
	if err := os.WriteFile(answerFile, []byte(answer.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	stand := filepath.Join(dir, "tmux")
	if err := os.WriteFile(stand, []byte("#!/bin/sh\nexec cat '"+answerFile+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	d := New()
	d.TmuxBin, d.Socket = stand, "arbor-notes-memory"
	d.Getenv = func(string) string { return "" }
	heap := func() int64 {
		runtime.GC()
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		return int64(m.HeapAlloc)
	}
	const answers = 8
	type notes struct {
		start string
		noted []string
	}
	var kept []notes
	before := heap()
	for range answers {
		start, running, noted, err := d.ServerStartNotes(context.Background())
		if err != nil || !running || start != "1794690686:80141" || len(noted) != sessions || noted[sessions-1] != "$7" {
			t.Fatalf("ServerStartNotes = %q %v %q %v", start, running, noted, err)
		}
		kept = append(kept, notes{start, noted})
	}
	grew := heap() - before
	runtime.KeepAlive(kept)
	if limit := int64(answer.Len()); grew > limit {
		t.Errorf("%d kept results hold %d bytes, more than one answer of %d", answers, grew, limit)
	}
}
