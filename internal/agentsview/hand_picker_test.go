package agentsview

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func TestSavedFlagsThatCannotBeUsedAreRefusedWithoutQuotingThem(t *testing.T) {
	r, _ := resumeRig(t)
	for _, text := range []string{"hunter2", "--chrome MINE_TOKEN=hunter2", "--chrome -phunter2", "'{\"k\":\"hunter2=\"}'"} {
		if words, why := r.s.extraFlagWords(text); len(words) != 0 || why == "" || strings.Contains(why, "hunter2") {
			t.Errorf("%s: %q, reason %q", text, words, why)
		}
		opts := tmuxdesk.StartOptions{Name: "kit"}
		r.s.giveRoleBack(&opts, roleRecord{Flags: text})
		if note := r.s.roles.note; len(opts.ExtraFlags) != 0 || !strings.Contains(note, "started without its extra flags") || strings.Contains(note, "hunter2") {
			t.Errorf("%s: started with %q, said %q", text, opts.ExtraFlags, note)
		}
	}
}

func TestThePickersCommandLineNamesAFlagAndNotItsSecret(t *testing.T) {
	r, _ := resumeRig(t)
	flags := "MINE_TOKEN=hunter2 --chrome --mcp-config '{\"token\":\"hunter2\"}'"
	r.s.agents.Picker = &agentPicker{Flags: flags, Choices: []AgentChoice{{Kind: choiceFlags, Flags: flags}}}
	c := r.s.pickerView().Choices[0]
	if c.Pre != "MINE_TOKEN (not shown)" || c.Tail != "--chrome --mcp-config (not shown)" {
		t.Errorf("before claude %q, after it %q", c.Pre, c.Tail)
	}
}
