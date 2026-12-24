package app

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/inboxview"
)

func TestCommandHelpIsTrueForEveryProgram(t *testing.T) {
	help := map[string]string{}
	for _, c := range paletteCmds {
		help[c.name] = c.help
	}
	for name, wrong := range map[string]string{
		"restart": "Claude Code settings",
		"close":   "Arbor types /close",
		"team":    "every agent here is told about",
		"lead":    "and agents started from now on read it",
	} {
		if help[name] == "" || strings.Contains(help[name], wrong) {
			t.Errorf(":%s says %q: %s", name, wrong, help[name])
		}
	}
	if !strings.Contains(help["restart"], "new settings of its program") {
		t.Errorf(":restart: %s", help["restart"])
	}
}

func TestTheTeamHelpIsWholeAt80Columns(t *testing.T) {
	for _, c := range paletteCmds {
		if c.name != "team" {
			continue
		}
		room := 80 - 2 - len(c.name+" "+c.args) - 2
		if got := fitHelp(c.help, room); got == "" || strings.HasSuffix(got, "…") {
			t.Errorf(":team in %d columns: %q", room, got)
		}
	}
}

func TestTheInboxSendsAMuseCodeQuestionToItsPane(t *testing.T) {
	e := openCodeEnv(t)
	for key, want := range map[string]bool{"muse:mu": true, "grok:gk": true, "agy:ag": true, "codex:cx": false, "claude:x": false} {
		if got := e.m.inboxAnsweredInPane(inboxview.Item{RowKey: key}); got != want {
			t.Errorf("%s: answered in its pane %v, want %v", key, got, want)
		}
	}
}
