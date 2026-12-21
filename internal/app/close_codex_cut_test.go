package app

import (
	"strings"
	"testing"
)

func TestCloseACodexAgentSaysWhatItsFirstMessageLeftOut(t *testing.T) {
	c := newCodexCloseEnv(t)
	c.fresh.Prompted, c.fresh.LinesCut = true, "project lines"
	c.closesThrough(t)
	if want := "Closed " + c.name + ": it starts again as a new conversation, its identity prompt typed as its first message; in its first message the end of its project lines did not fit"; c.m.notice != want {
		t.Errorf("notice %q, want %q", c.m.notice, want)
	}
}

func TestCloseACodexLeadSaysItsFirstMessageWasCut(t *testing.T) {
	c := newCodexCloseEnv(t)
	m := c.m
	if err := m.ws.SetProjectLead(c.a.ID, c.name); err != nil {
		t.Fatal(err)
	}
	c.fresh.Greeted, c.fresh.PromptCut, c.fresh.LinesCut = true, true, "rules and project lines"
	c.poll(t)
	selectAgent(t, m, c.name)
	colon(m, "close")
	closeStep(m, pressCmd(m, "y"))
	sent := c.send.all()
	if len(sent) != 1 {
		t.Fatalf("typed %v notice %q", sent, m.notice)
	}
	c.says(t, "user", sent[0].text)
	c.show(t, workingScreen)
	c.says(t, "assistant", "Memory: brief updated\nGit: nothing to commit\nOpen loops: none")
	c.show(t, finishedScreen)
	c.show(t, finishedScreen)
	if len(c.starts) != 1 {
		t.Fatalf("starts %v notice %q", c.starts, m.notice)
	}
	want := "Closed " + c.name + ": it starts again from its brief; in its first message only the start of its identity's prompt went in, without its rules and project lines"
	if m.notice != want {
		t.Errorf("notice %q, want %q", m.notice, want)
	}
	if strings.Contains(m.notice, "could not") {
		t.Errorf("notice %q", m.notice)
	}
}
