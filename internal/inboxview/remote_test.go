package inboxview

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

func TestARemoteNeedsYouItemNamesItsMachine(t *testing.T) {
	var s State
	now := time.Unix(1_700_000_000, 0)
	items := []Item{
		{Kind: KindNeeds, ID: "agent:a", RowKey: "a", Title: "local-one", Line: "wants a yes"},
		{Kind: KindNeeds, ID: "agent:remote:studio:x", RowKey: "remote:studio:x", Title: "alpha", Machine: "studio", Line: "Shall I merge it?"},
	}
	var lines []string
	for _, r := range s.Rows(s.Items(items), now, 80) {
		lines = append(lines, ansi.Strip(r.Name))
	}
	screen := strings.Join(lines, "\n")
	if !strings.Contains(screen, "alpha on studio · Shall I merge it?") {
		t.Fatalf("the remote item does not name its machine:\n%s", screen)
	}
	if strings.Contains(screen, "local-one on") {
		t.Fatalf("a local item was marked with a machine:\n%s", screen)
	}
}
