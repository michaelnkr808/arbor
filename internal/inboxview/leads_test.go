package inboxview

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

var leadNow = time.Date(2026, 11, 26, 15, 0, 0, 0, time.Local)

func leadFact(briefAge, activeAgo time.Duration) LeadFact {
	f := LeadFact{LeadSeen: LeadSeen{Key: "k", Name: "boss", TmuxName: "boss", ProjectID: "p1", Project: "proj", SessionID: "sess-1"},
		BriefPath: "/h/projects/p1/brief.md", BriefMod: leadNow.Add(-briefAge)}
	if activeAgo >= 0 {
		f.Active = leadNow.Add(-activeAgo)
	}
	return f
}

// A brief is stale only when it is old enough AND the lead was active after
// its last change.
func TestBriefStaleNeedsAgeAndActivitySince(t *testing.T) {
	day := 24 * time.Hour
	for name, c := range map[string]struct {
		f    LeadFact
		days int
		want bool
	}{
		"old and active since":       {leadFact(3*day, time.Hour), 2, true},
		"old, quiet since":           {leadFact(3*day, 4*day), 2, false},
		"old, never active":          {leadFact(3*day, -1), 2, false},
		"young and active":           {leadFact(day, time.Minute), 2, false},
		"the nudge is off":           {leadFact(10*day, time.Hour), 0, false},
		"no brief file":              {LeadFact{Active: leadNow}, 2, false},
		"exactly the days, active":   {leadFact(2*day, time.Minute), 2, true},
		"active right at the change": {leadFact(3*day, 3*day), 2, false},
	} {
		if got := BriefStale(c.f, c.days, leadNow); got != c.want {
			t.Errorf("%s: stale %v, want %v", name, got, c.want)
		}
	}
}

// The stale-brief flag says the brief's age and when the nudge was typed,
// stays until the brief changes, and the context flag shows at 80% or more.
func TestLeadFlags(t *testing.T) {
	day := 24 * time.Hour
	f := leadFact(3*day, time.Hour)
	items := LeadFlags([]LeadFact{f}, 2, leadNow)
	if len(items) != 1 || items[0].Kind != KindFlag || items[0].Short != "boss's brief is 3 days old" || !strings.HasPrefix(items[0].Line, "not nudged yet") {
		t.Fatalf("before the nudge: %+v", items)
	}
	f.Nudge = workspace.LeadNudge{At: leadNow.Add(-time.Hour), BriefMod: f.BriefMod}
	items = LeadFlags([]LeadFact{f}, 2, leadNow)
	if len(items) != 1 || items[0].Line != "nudged at 14:00" || items[0].Session != "boss" || items[0].RowKey != "k" {
		t.Fatalf("after the nudge: %+v", items)
	}
	if mainLine(items[0], 200) != "boss's brief is 3 days old · nudged at 14:00" {
		t.Errorf("main line %q", mainLine(items[0], 200))
	}
	key := items[0].Key
	// Quiet since the nudge: the flag stays (until the brief changes).
	f.Active = f.BriefMod.Add(-time.Hour)
	if items := LeadFlags([]LeadFact{f}, 2, leadNow); len(items) != 1 || items[0].Key != key {
		t.Errorf("after the nudge, quiet: %+v", items)
	}
	// The brief changed: no flag, and its next one has another dismiss key.
	f.BriefMod = leadNow.Add(-time.Minute)
	if items := LeadFlags([]LeadFact{f}, 2, leadNow); len(items) != 0 {
		t.Errorf("after the brief changed: %+v", items)
	}
	f.Active = leadNow
	if items := LeadFlags([]LeadFact{f}, 2, leadNow.Add(3*day)); len(items) != 1 || items[0].Key == key {
		t.Errorf("stale again: %+v", items)
	}
	// Off: no brief flag.
	if items := LeadFlags([]LeadFact{leadFact(5*day, time.Hour)}, 0, leadNow); len(items) != 0 {
		t.Errorf("off: %+v", items)
	}

	// The context flag.
	c := leadFact(time.Hour, time.Minute)
	if items := LeadFlags([]LeadFact{c}, 2, leadNow); len(items) != 0 {
		t.Errorf("no figure: %+v", items)
	}
	c.HasContext, c.Context = true, 0.79
	if items := LeadFlags([]LeadFact{c}, 2, leadNow); len(items) != 0 {
		t.Errorf("79%%: %+v", items)
	}
	c.Context = 0.8
	items = LeadFlags([]LeadFact{c}, 0, leadNow)
	if len(items) != 1 || mainLine(items[0], 200) != "boss's context is nearly full · :close" || !strings.Contains(items[0].Key, "sess-1") {
		t.Errorf("80%%: %+v", items)
	}
}

// ReadLeads reads the brief's time, the activity file, the nudge record and
// the context figure of the lead's own conversation.
func TestReadLeads(t *testing.T) {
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
	if err := ws.SaveActivity(map[string]time.Time{workspace.ActivityKey("p1", "boss"): leadNow.Add(-time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if _, err := ws.SaveContextFigure("sess-1", 0.85, leadNow); err != nil {
		t.Fatal(err)
	}
	if _, err := ws.SaveContextFigure("sess-other", 0.99, leadNow); err != nil {
		t.Fatal(err)
	}
	got := ReadLeads(ws, []LeadSeen{{Key: "k", Name: "boss", ProjectID: "p1", SessionID: "sess-1"}}, nil, "")
	if len(got) != 1 || !got[0].BriefMod.Equal(old) || !got[0].Active.Equal(leadNow.Add(-time.Hour)) || !got[0].HasContext || got[0].Context != 0.85 {
		t.Fatalf("read %+v", got)
	}
	if !BriefStale(got[0], 2, leadNow) {
		t.Error("not stale")
	}
}

func dirOf(p string) string { return p[:strings.LastIndex(p, "/")] }
