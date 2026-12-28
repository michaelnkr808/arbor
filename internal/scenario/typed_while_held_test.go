package scenario

import (
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestASpaceTypedWhileAnotherWindowHoldsTheProjectStaysInTheReply(t *testing.T) {
	d, pane := open(t)
	name := startAgent(d, pane)
	selectRow(d, pane, name)
	act(d, pane, name, "r", "the reply box", func(s string) bool { return strings.Contains(s, "Reply to "+name) })
	d.Type(pane, "first")
	d.WaitText(pane, "> first")

	ws := workspace.Open(d.ArborHome)
	projects, err := ws.ListProjects()
	if err != nil {
		t.Fatal(err)
	}
	var held []*workspace.Lock
	for _, p := range projects {
		lock, err := ws.LockProject(p.ID, Timeout)
		if err != nil {
			t.Fatal(err)
		}
		held = append(held, lock)
	}
	d.Type(pane, " ")
	time.Sleep(time.Second)
	for _, lock := range held {
		lock.Release()
	}
	d.Type(pane, "message")
	d.WaitText(pane, "> first message")
}
