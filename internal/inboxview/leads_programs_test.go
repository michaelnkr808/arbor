package inboxview

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/crew"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestALeadOfAnotherProgramIsReadFromItsOwnFigure(t *testing.T) {
	ws := workspace.Open(t.TempDir())
	path := ws.BriefPath("p1")
	if err := os.MkdirAll(dirOf(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("# Brief\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	old := leadNow.Add(-72 * time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	if _, err := ws.SaveContextFigure("sess-1", 0.99, leadNow); err != nil {
		t.Fatal(err)
	}
	home, cwd := t.TempDir(), t.TempDir()
	dir := cwd
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	tr := claudecode.TranscriptPath(home, crew.Slug(dir), "sess-1")
	if err := os.MkdirAll(filepath.Dir(tr), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tr, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(tr, leadNow, leadNow); err != nil {
		t.Fatal(err)
	}
	seen := leadNow.Add(-2 * time.Hour)
	for _, id := range []string{programs.IDCodex, programs.IDOpenCode} {
		k := programs.ByID(id)
		got := ReadLeads(ws, []LeadSeen{{Key: "k", Name: "boss", ProjectID: "p1", Cwd: cwd, SessionID: "sess-1", Runtime: k.Runtime, Seen: seen, Used: 0.82, HasUsed: true}}, nil, home)
		if len(got) != 1 || !got[0].Active.Equal(seen) || !got[0].HasContext || got[0].Context != 0.82 || !got[0].ContextAt.Equal(seen) {
			t.Fatalf("%s: read %+v", k.Name, got)
		}
		if !BriefStale(got[0], 2, leadNow) {
			t.Errorf("%s: not stale", k.Name)
		}
		flags := LeadFlags(got, 2, leadNow)
		if len(flags) != 2 || flags[1].Short != "boss's context is nearly full" || flags[1].Detail != "82% used" {
			t.Errorf("%s: flags %+v", k.Name, flags)
		}
		quiet := ReadLeads(ws, []LeadSeen{{Key: "k", Name: "boss", ProjectID: "p1", Cwd: cwd, SessionID: "sess-1", Runtime: k.Runtime}}, nil, home)
		if len(quiet) != 1 || !quiet[0].Active.IsZero() || quiet[0].HasContext || BriefStale(quiet[0], 2, leadNow) {
			t.Errorf("%s: with no figure of its own: %+v", k.Name, quiet)
		}
	}
	claude := ReadLeads(ws, []LeadSeen{{Key: "k", Name: "boss", ProjectID: "p1", Cwd: cwd, SessionID: "sess-1", Seen: seen, Used: 0.5, HasUsed: true}}, nil, home)
	if len(claude) != 1 || !claude[0].Active.Equal(leadNow) || claude[0].Context != 0.99 {
		t.Errorf("Claude Code: %+v", claude)
	}
}
