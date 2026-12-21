package scenario

import (
	"strings"
	"testing"
)

// The owner's case: several agents stop on the very same question
// (the stand-in draws Claude Code's plugin question when told "choose").
// After A and a digit answers one, Arbor offers the same answer to the
// others that show that question, lists them, and y answers them all through
// the checked path. An agent that shows no question is never typed into.
// Permission prompts are never offered: the same permission question in two
// agents is answered one at a time.
func TestAnswerAllSameQuestion(t *testing.T) {
	d, pane := open(t)
	var asking []string
	for i := 0; i < 3; i++ {
		name := startAgent(d, pane)
		tellAgent(d, name, "please choose")
		waitRow(d, pane, name, "asks")
		asking = append(asking, name)
	}
	idle := startAgent(d, pane)

	selectRow(d, pane, asking[0])
	answer(d, pane, "1-3", "1")
	d.WaitText(pane, "2 more agents show this same question", "y answers them all")
	s := d.Screen(pane)
	for _, name := range asking[1:] {
		if !strings.Contains(s, name+" (") {
			t.Errorf("the offer does not list %s:\n%s", name, s)
		}
	}
	answerAlone(d, pane, "y", "the answer to reach both agents", func(s string) bool { return strings.Contains(s, "Answered 2 of 2") })
	for _, name := range asking {
		d.Wait(name+" to take the answer", Timeout, func() bool {
			_, p, ok := agentIn(d, name)
			return ok && strings.Contains(d.Screen(p.ID), "Chose: Not now.")
		})
	}
	if _, p, ok := agentIn(d, idle); !ok || strings.Contains(d.Screen(p.ID), "Chose") {
		t.Errorf("the agent with no question was typed into:\n%s", d.Screen(p.ID))
	}
	for _, name := range asking {
		waitRow(d, pane, name, "idle")
	}

	// The same permission question in two agents: answered one at a time.
	for _, name := range asking[:2] {
		tellAgent(d, name, "please ask permission to write hello.txt")
		waitRow(d, pane, name, "asks")
	}
	selectRow(d, pane, asking[0])
	answer(d, pane, "1-3", "1")
	d.Wait(asking[0]+" to take the permission answer", Timeout, func() bool {
		_, p, ok := agentIn(d, asking[0])
		return ok && strings.Contains(d.Screen(p.ID), "Allowed. Done")
	})
	if s := d.Screen(pane); strings.Contains(s, "same question") || strings.Contains(s, "y answers them all") {
		t.Errorf("answer-all was offered for a permission prompt:\n%s", s)
	}
	waitRow(d, pane, asking[1], "asks")
	if _, p, ok := agentIn(d, asking[1]); !ok || strings.Contains(d.Screen(p.ID), "Allowed") {
		t.Errorf("the other agent's permission prompt was answered:\n%s", d.Screen(p.ID))
	}
}
