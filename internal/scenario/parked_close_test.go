package scenario

import (
	"strings"
	"testing"
)

func TestCloseOfAnAgentOnTheListOfAgentsSaysToOpenItFirst(t *testing.T) {
	d, pane := open(t)
	name, _ := ready(d, pane)
	job, p := park(d, name)
	staysListed(d, pane, name, "idle", 4e9)
	selectRow(d, pane, name)
	command(d, pane, "close")
	s := d.WaitText(pane, "Not closed: "+name)
	if flat := strings.Join(strings.Fields(s), " "); !strings.Contains(flat, "list of agents") || strings.Contains(flat, "Close "+name+"?") {
		t.Errorf(":close says:\n%s", s)
	}
	if !job.runs() {
		t.Errorf("its conversation was ended\n%s", d.Dump())
	}
	openInPane(d, p)
	commandUntil(d, pane, "close", "Close "+name+"?")
	d.Keys(pane, "n")
}
