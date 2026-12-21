package scenario

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestReplyToAProjectReachesBothAgents(t *testing.T) {
	d, pane := open(t)
	a := startAgent(d, pane)
	b := startAgent(d, pane)
	project := filepath.Base(d.Project)
	selectHeading(d, pane, project, a, b)
	d.Keys(pane, "r")
	d.WaitText(pane, "Message to 2 agents of "+project)
	d.Type(pane, "Line one for all")
	d.Keys(pane, "C-j")
	d.Type(pane, "Line two for all")
	d.WaitScreen(pane, "the two lines in the box", func(s string) bool {
		return strings.Contains(s, "> Line one for all") && strings.Contains(s, "  Line two for all")
	})
	d.Keys(pane, "Enter")
	d.WaitText(pane, "Send to 2 of 2 agents of "+project)
	time.Sleep(time.Second)
	d.Keys(pane, "y")
	d.WaitText(pane, "Sent to 2 of 2 agents of "+project)
	text := "Line one for all\nLine two for all"
	d.Wait("both agents' transcripts to hold the message exactly", Timeout, func() bool {
		n := 0
		for _, m := range userMessages(d) {
			if m == text {
				n++
			}
		}
		return n == 2
	})
}
