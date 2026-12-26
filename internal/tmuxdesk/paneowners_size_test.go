package tmuxdesk

import (
	"strings"
	"testing"
)

func TestThePaneListSaysEachPanesSize(t *testing.T) {
	if !strings.Contains(paneOwnerFormat, "#{window_activity} #{pane_width}x#{pane_height}\t") {
		t.Fatalf("the pane list does not ask for the size: %q", paneOwnerFormat)
	}
	got := parsePaneOwners("o42 1764000000 140x50\twinA\t%5\t/x\tp1\n43 1764000001\twm\t%6\t/x\tp1\n44\told\t%7\t/x\tp1\n")
	if o := got[42]; o.Size != "140x50" || o.Active != 1764000000 || !o.Marked || o.PaneID != "%5" {
		t.Errorf("with a size: %+v", o)
	}
	if o := got[43]; o.Size != "" || o.Active != 1764000001 {
		t.Errorf("without a size: %+v", o)
	}
	if o := got[44]; o.Size != "" || o.Active != 0 || o.PaneID != "%7" {
		t.Errorf("the pid alone: %+v", o)
	}
}
