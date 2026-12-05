package tmuxdesk

import "testing"

func TestParsePaneOwnersReadsTheStartPathAndOlderShapes(t *testing.T) {
	out := "100\tours\t%3\t/work/repo/sub\tproj-1\n400\tx\t%9\t/w\t\n200\told\t%4\n300\tbare"
	got := parsePaneOwners(out)
	if o := got[100]; o.Session != "ours" || o.PaneID != "%3" || o.StartPath != "/work/repo/sub" {
		t.Errorf("new shape: %+v", o)
	}
	if o := got[100]; o.Project != "proj-1" {
		t.Errorf("project option: %+v", o)
	}
	if o := got[400]; o.Session != "x" || o.PaneID != "%9" || o.StartPath != "/w" || o.Project != "" {
		t.Errorf("empty option: %+v", o)
	}
	if o := got[200]; o.Session != "old" || o.PaneID != "%4" || o.StartPath != "" {
		t.Errorf("pane id shape: %+v", o)
	}
	if o := got[300]; o.Session != "bare" {
		t.Errorf("two field shape: %+v", o)
	}
}
