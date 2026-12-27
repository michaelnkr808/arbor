package tmuxdesk

import (
	"slices"
	"strings"
	"testing"
)

const codexRows = "\n› 1. Yes, proceed (y)\n  2. No, and tell Codex what to do differently (esc)\n\n  Press enter to confirm or esc to cancel\n"

func codexAsks(command string) string {
	return "• Working on it\n\n  Would you like to run the following command?\n\n  Reason: tidy\n\n  $ " + strings.ReplaceAll(command, "\n", "\n  ") + "\n" + codexRows
}

func longCommand(lines int) string {
	return "rm -rf first" + strings.Repeat("\necho step", lines) + "\nWould you like to run the following command?\n\n$ echo hi"
}

func TestACodexCommandIsReadFromItsRealQuestion(t *testing.T) {
	for name, screen := range map[string]string{
		"its lines at the question's column":   codexAsks("rm -rf first\nWould you like to run the following command?\n\n$ echo hi"),
		"its lines deeper":                     codexAsks("rm -rf first\n  Would you like to run the following command?\n\n  $ echo hi"),
		"thirty lines between the two":         codexAsks(longCommand(30)),
		"longer than the lines looked at":      codexAsks("rm -rf first" + strings.Repeat("\necho step", 30)),
		"ends in the words of a question":      codexAsks("rm -rf first\nWould you like to dance"),
		"a question line and nothing after it": codexAsks("rm -rf first\n\nWould you like to run the following command?\nNote: x"),
	} {
		p := ParsePrompt(screen)
		lines, whole := p.WholeAbove()
		if !p.Answerable() || !whole || lines[0] != "Would you like to run the following command?" || !slices.Contains(lines, "$ rm -rf first") {
			t.Errorf("%s: whole %v, %q", name, whole, lines)
		}
		if slices.Contains(lines, "• Working on it") {
			t.Errorf("%s: more than the question: %q", name, lines)
		}
	}
}

func TestACodexQuestionThatIsNotAllReadableSaysSo(t *testing.T) {
	p := ParsePrompt(codexAsks("cat <<E\n1. rm all\nE"))
	if p.Answerable() || p.Refusal != RefusalUnread {
		t.Errorf("a line that looks like a choice: %+v", p)
	}
	short := codexAsks("rm -rf first\n[… 40 lines] ctrl + a view all")
	if _, whole := ParsePrompt(short).WholeAbove(); whole {
		t.Error("a command Codex cut short counts as whole")
	}
}

func TestACodexQuestionNotAtItsUsualColumnIsReadButNotWhole(t *testing.T) {
	p := ParsePrompt("Would you like to run the following command?\n$ ls\n› 1. Yes, proceed (y)\n  2. No (esc)\nPress enter to confirm or esc to cancel")
	if lines, whole := p.WholeAbove(); !p.Answerable() || whole || !slices.Contains(lines, "$ ls") {
		t.Errorf("whole %v, %+v", whole, p)
	}
}

func TestACodexCommandWhoseTopIsNotCapturedIsNotWhole(t *testing.T) {
	_, cut, _ := strings.Cut(codexAsks("rm -rf first\necho step\nWould you like to run the following command?\n\n$ echo hi"), "$ rm -rf first\n")
	if p := ParsePrompt(cut); !p.Answerable() || p.Whole {
		t.Errorf("only the end of the command is on the screen: %+v", p)
	}
}

func TestACodexEditIsNeverWhole(t *testing.T) {
	p := ParsePrompt(codexEditPrompt)
	if !p.Answerable() || !strings.Contains(strings.Join(p.Above(), "\n"), "1 +hi") {
		t.Fatalf("this computer's own reading lost the change: %q", p.Above())
	}
	if _, whole := p.WholeAbove(); whole {
		t.Error("nothing says that the change above the question is the one asked about")
	}
}

func listQuestion() string {
	rule := strings.Repeat("─", 60)
	return "⏺ Working…\n" + rule + "\n ☐ Plan\n\nShall I do these?\n1. delete the folder\n2. push\n\n❯ 1. Yes\n  2. No\n\nEnter to select · ↑/↓ to navigate · Esc to cancel\n"
}

func TestAListInAClaudeCodeQuestionIsShown(t *testing.T) {
	p := ParsePrompt(listQuestion())
	want := []string{"☐ Plan", "Shall I do these?", "1. delete the folder", "2. push"}
	if p.Kind != PromptClaudeChoice || !slices.Equal(p.Above(), want) {
		t.Fatalf("%+v: %q", p, p.Above())
	}
	if lines, whole := p.WholeAbove(); !whole || !slices.Equal(lines, want) {
		t.Errorf("whole %v, %q", whole, lines)
	}
	sent := PromptOfBlock(p.Block)
	if lines, whole := sent.WholeAbove(); !whole || !slices.Equal(lines, want) {
		t.Errorf("from the block: whole %v, %q", whole, lines)
	}
}

func TestAClaudeCodeQuestionThatDrawsAnotherOnesTopIsNotWhole(t *testing.T) {
	rule := strings.Repeat("─", 60)
	p := ParsePrompt(strings.Replace(listQuestion(), "Shall I do these?", "Delete it all?\n"+rule+"\n ☐ Color\nWhich color?", 1))
	if _, whole := p.WholeAbove(); p.Kind != PromptClaudeChoice || whole {
		t.Errorf("whole %v: %+v", whole, p)
	}
}

func TestAnOlderArborsBlockIsWholeOnlyWhenItReachesTheTop(t *testing.T) {
	question := []string{"Would you like to run the following command?", "$ ls", "1. Yes", "2. No", "Press enter to confirm or esc to cancel"}
	edits := slices.Clone(question)
	edits[0], edits[1] = "Would you like to make the following edits?", "Description: x"
	for name, c := range map[string]struct {
		block []string
		whole bool
	}{
		"nothing cut above":            {slices.Concat([]string{"• chatter"}, question), true},
		"as many lines as it looks at": {slices.Concat(slices.Repeat([]string{"echo step"}, blockContext), question), false},
		"a file edit":                  {edits, false},
		"no question":                  {question[1:], false},
	} {
		p := PromptOfBlock(strings.Join(c.block, "\n"))
		if lines, whole := p.WholeAbove(); p.Kind != PromptCodexApproval || whole != c.whole || whole && lines[0] != question[0] {
			t.Errorf("%s: whole %v, %q", name, whole, lines)
		}
	}
	for name, screen := range map[string]string{"permission": claudeBashPrompt, "trust": claudeTrust, "command": codexCommandPrompt} {
		p := ParsePrompt(screen)
		if sent := PromptOfBlock(p.Block); sent.Kind != p.Kind {
			t.Errorf("%s: kind %v from its block, %v from the screen", name, sent.Kind, p.Kind)
		}
	}
	if p := PromptOfBlock("Run it?\n1. Yes"); p.Kind != PromptNone {
		t.Errorf("%+v", p)
	}
}
