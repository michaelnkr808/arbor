package tmuxdesk

import (
	"slices"
	"strings"
	"testing"
)

func TestTheCommandIsReadPastAListAboveTheQuestion(t *testing.T) {
	p := ParsePrompt("• My plan:\n  1. look\n  2. delete\n" + codexCommandPrompt)
	if !p.Answerable() || !strings.Contains(strings.Join(p.Above(), "\n"), "touch cxfile1.txt") {
		t.Errorf("above: %q", p.Above())
	}
}

func TestWhichQuestionsAreWhole(t *testing.T) {
	permission := realScreen(t, "claude-2.1.323-permission.txt")
	_, noTop, _ := strings.Cut(permission, " Create empty file zz.txt")
	choice := withTranscript(realScreen(t, "claude-plugin-choice.txt"), "chatter")
	_, noTab, _ := strings.Cut(choice, "☐ Plugins")
	_, noFolder, _ := strings.Cut(claudeTrust, "/tmp/x/perm")
	for name, c := range map[string]struct {
		screen string
		whole  bool
		holds  string
	}{
		"claude permission":          {permission, true, "touch /tmp/arbor-proj"},
		"claude permission, no top":  {noTop, false, ""},
		"claude choice":              {choice, true, "notes@example-plugins"},
		"claude choice, no top":      {noTab, false, ""},
		"claude choice with a note":  {strings.Replace(choice, "  2. Turn it on", "     keeps everything as it is\n  2. Turn it on", 1), true, "keeps everything as it is"},
		"claude trust":               {claudeTrust, true, "/tmp/x/perm"},
		"claude trust, no folder":    {noFolder, false, ""},
		"codex command":              {"• chatter\n" + codexCommandPrompt, true, "touch cxfile1.txt"},
		"codex command after a list": {"  1. chatter\n" + codexCommandPrompt, true, "touch cxfile1.txt"},
	} {
		p := ParsePrompt(c.screen)
		if !p.Answerable() {
			t.Fatalf("%s: not a question: %+v", name, p)
		}
		lines, whole := WholeQuestion(p.Block, p.Above())
		if whole != c.whole || c.whole && !strings.Contains(strings.Join(lines, "\n"), c.holds) {
			t.Errorf("%s: whole %v, lines %q", name, whole, lines)
		}
		if slices.ContainsFunc(lines, func(l string) bool { return strings.Contains(l, "chatter") }) {
			t.Errorf("%s: more than the question: %q", name, lines)
		}
	}
	if _, whole := WholeQuestion(ParsePrompt(codexCommandPrompt).Block, []string{"1. chatter"}); whole {
		t.Error("a Codex question without its command counts as whole")
	}
}
