package app

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func TestCloseSaysAGrokBuildPromptWasCut(t *testing.T) {
	for _, long := range []bool{true, false} {
		standInOnPath(t, "grok")
		real := closeStartGrok
		c := newGKCloseEnv(t)
		closeStartGrok = real
		text := "- be kind\n"
		if long {
			text = strings.Repeat("- be kind and careful\n", tmuxdesk.MaxSendBytes/10)
		}
		c.writeRole(t, "gk-kind.md", "---\nname: gk-kind\nkind: agent\nbackend: grok\n---\n"+text)
		started := c.m.agents.Inner().Started[c.name]
		started.Role = "gk-kind"
		c.m.agents.Inner().Started[c.name] = started
		c.poll(t)
		c.ask(t)
		c.show(t, gkScreen(t, "turn-thinking"))
		c.show(t, gkScreen(t, "turn-wrapup-answer"))
		c.show(t, gkScreen(t, "turn-wrapup-answer"))
		if words := strings.Join(startWords(t, c.deskEnv), " "); !strings.Contains(words, "--rules=- be kind") {
			t.Fatalf("started without its identity: %q", words[max(0, len(words)-300):])
		}
		want := "Closed " + c.name + ": it starts again as a new session"
		if long {
			want += "; only the start of its identity's prompt went in"
		}
		if !strings.HasPrefix(c.m.notice, want) || !long && c.m.notice != want {
			t.Errorf("notice %q, want %q", c.m.notice, want)
		}
	}
}
