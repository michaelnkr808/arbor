package app

import "testing"

func TestTheFirstMessageAfterACloseWaitsUntilTheNewConversationIsRead(t *testing.T) {
	r := newCloseEnv(t)
	r.closes(t, "boss")
	m := r.m
	r.list(nil, "boss")
	r.poll(t)
	key := ""
	for _, x := range m.agents.RestartRows() {
		if x.Pane == closeNewPane {
			key = x.Key
		}
	}
	if key == "" || m.closing.phase != closeGreeting {
		t.Fatalf("key %q phase %v notice %q", key, m.closing.phase, m.notice)
	}
	m.agents.Inner().TokensWait = map[string]bool{key: true}
	r.afterPoll()
	if got := r.send.all(); len(got) != 1 || m.closing.phase != closeGreeting {
		t.Fatalf("typed %v before its words were read, phase %v", got, m.closing.phase)
	}
	r.poll(t)
	r.afterPoll()
	if got := r.send.all(); len(got) != 2 || got[1].pane != closeNewPane || m.closing.phase != closeNone {
		t.Errorf("typed %v once its words were read, phase %v, notice %q", got, m.closing.phase, m.notice)
	}
}
