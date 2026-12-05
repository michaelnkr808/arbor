package scenario

import (
	"strings"
	"testing"
)

// ? opens the key list: at 200 columns no description is cut ("…"), and the
// inbox's pane (Tab) does not name c, which does nothing there.
func TestKeysPageNotCutAndInboxHintsOnlyWorkingKeys(t *testing.T) {
	d, pane := open(t)
	// Waits, not one read: a page is drawn line by line, and a read can catch
	// half of it. A welcome that never names c, or an inbox that keeps
	// naming it, fails on the timeout.
	d.WaitText(pane, "start a new agent")
	d.Keys(pane, "Tab")
	d.WaitScreen(pane, "the inbox, not naming c", func(s string) bool {
		return strings.Contains(s, "╭ arbor · inbox") && !strings.Contains(s, "1 project") && !strings.Contains(s, "start a new agent")
	})
	d.Keys(pane, "Tab")
	d.Keys(pane, "?")
	// The whole page, not a read of it half drawn: its title and
	// either the long description or how to scroll. A list that shows
	// neither fails on the timeout.
	s := d.WaitScreen(pane, "the whole key list", func(s string) bool {
		return strings.Contains(s, "Keys in") &&
			(strings.Contains(s, "pressing the letter of the agent already shown") || strings.Contains(s, "j/k scroll"))
	})
	if strings.Contains(s, "…") {
		t.Errorf("a description on the key list is cut at 200 columns:\n%s", s)
	}
}
