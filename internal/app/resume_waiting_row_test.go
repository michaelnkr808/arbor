package app

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tree"
)

func TestAnAgentWhoseRecordChangedBeforeItsTurnIsNotCalledUnlisted(t *testing.T) {
	p := realRun(t)
	p.onHeading()
	cmd := pressCmd(p.m, "y")
	record := *p.node("solo")
	if err := p.m.tree.RemoveNode(record.ID); err != nil {
		t.Fatal(err)
	}
	filler, err := p.m.tree.AddAgentNode(record.ParentID, "filler", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	moved, err := p.m.tree.AddAgentNode(record.ParentID, record.Title, tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	number := moved.ID
	*moved = record
	moved.ID = number
	if err := p.m.tree.RemoveNode(filler.ID); err != nil {
		t.Fatal(err)
	}
	p.m.persist()
	p.m.agents.RefreshNameClaims()
	pauseFlow(p.m, cmd)
	endRun(t, p, func() {})
	log := closeLogText(p.m)
	if strings.Contains(log, "solo: it is not on the list any more") || !strings.Contains(log, "its record changed before its turn") {
		t.Errorf("notice %q\n%s", p.m.notice, log)
	}
}
