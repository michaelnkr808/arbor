package usagehook

import (
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

// A saved figure stamped in the future (the clock stepped back) does not hold
// a new one off: it is replaced.
func TestAFutureDatedFigureIsReplaced(t *testing.T) {
	home := t.TempDir()
	ws := workspace.Open(home)
	future := time.Now().Add(2 * time.Hour)
	if err := ws.SaveClaudeUsage(map[string]workspace.UsageFigure{"seven_day": {Used: 0.1, SeenAt: future}}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := save(home, map[string]workspace.UsageFigure{"seven_day": {Used: 0.7, SeenAt: now}}); err != nil {
		t.Fatal(err)
	}
	got, _ := ws.ClaudeUsage()
	if got["seven_day"].Used != 0.7 {
		t.Errorf("the future-dated figure was kept: %+v", got["seven_day"])
	}
	// A figure only a little newer (within a minute) still wins over an older one.
	if err := ws.SaveClaudeUsage(map[string]workspace.UsageFigure{"seven_day": {Used: 0.2, SeenAt: now.Add(30 * time.Second)}}); err != nil {
		t.Fatal(err)
	}
	if err := save(home, map[string]workspace.UsageFigure{"seven_day": {Used: 0.9, SeenAt: now}}); err != nil {
		t.Fatal(err)
	}
	if got, _ := ws.ClaudeUsage(); got["seven_day"].Used != 0.2 {
		t.Errorf("a newer figure was overwritten: %+v", got["seven_day"])
	}
}
