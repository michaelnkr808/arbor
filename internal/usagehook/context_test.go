package usagehook

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

const withSession = `{"session_id":"sess-1","model":{"display_name":"Opus"},"context_window":{"used_percentage":83}}`

// The status line saves the context figure under its session id, at most
// every 30 seconds, and a save that can't be made never changes what it
// prints.
func TestStatusLineSavesTheContextFigureBySession(t *testing.T) {
	home := t.TempDir()
	now := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	line, code := run(t, home, withSession, now)
	if code != 0 || line != "Opus · ctx 83%" {
		t.Fatalf("code %d line %q", code, line)
	}
	got, err := workspace.Open(home).ContextFigures()
	if err != nil || got["sess-1"].Used != 0.83 || !got["sess-1"].SeenAt.Equal(now) {
		t.Fatalf("saved %+v %v", got, err)
	}
	run(t, home, `{"session_id":"sess-1","context_window":{"used_percentage":90}}`, now.Add(5*time.Second))
	if got, _ := workspace.Open(home).ContextFigures(); got["sess-1"].Used != 0.83 {
		t.Errorf("saved again within 30 seconds: %+v", got["sess-1"])
	}
	run(t, home, `{"session_id":"sess-1","context_window":{"used_percentage":90}}`, now.Add(40*time.Second))
	if got, _ := workspace.Open(home).ContextFigures(); got["sess-1"].Used != 0.9 {
		t.Errorf("not saved after 30 seconds: %+v", got["sess-1"])
	}
	// No session id, or no figure: nothing saved.
	run(t, home, `{"context_window":{"used_percentage":50}}`, now.Add(time.Hour))
	run(t, home, `{"session_id":"sess-2"}`, now.Add(time.Hour))
	if got, _ := workspace.Open(home).ContextFigures(); len(got) != 1 {
		t.Errorf("figures %+v", got)
	}

	// A home that can't be written (a plain file): the same line.
	bad := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(bad, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if line, code := run(t, bad, withSession, now); code != 0 || line != "Opus · ctx 83%" {
		t.Errorf("unwritable home: code %d line %q", code, line)
	}
}
