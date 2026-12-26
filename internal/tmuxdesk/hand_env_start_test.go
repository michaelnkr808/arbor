package tmuxdesk

import "testing"

func TestAStartThroughEnvOfThePersonsOwnIsNotTakenForArbors(t *testing.T) {
	list := pane("mine", "%1", "opencode", "/w", "1", "env FOO=1 opencode") +
		pane("quoted", "%2", "grok", "/w", "1", "\"env FOO=1 grok\"") +
		pane("arbors", "%3", "opencode", "/w", "1", "/usr/bin/env -u A /o/opencode --standalone")
	got := handStarted(list)
	for id, want := range map[string]bool{"%1": true, "%2": true, "%3": false} {
		if got[id] != want {
			t.Errorf("%s started by hand: %v, want %v", id, got[id], want)
		}
	}
}
