package tmuxdesk

import (
	"strings"
	"testing"
)

func TestTheQuestionIsReadFromTheScreen(t *testing.T) {
	claude := realScreen(t, "claude-2.1.323-permission.txt")
	for name, c := range map[string]struct{ got, want Question }{
		"claude": {PromptQuestion(ProgramClaude, claude), Question{"Bash command\nCreate empty file zz.txt in scratchpad repo directory\ntouch /tmp/arbor-proj/0084e9c1-64cb-43be-b5ea-ae0d43166\n313/scratchpad/repo/zz.txt\nDo you want to proceed?",
			"1. Yes\n2. Yes, and always allow access to /tmp/arbor-proj/0084e 9c1-64cb-43be-b5ea-ae0d43166313/scratchpad/repo from this project\n3. Yes, and switch to auto mode · auto mode handles these prompts for you\n4. No"}},
		"codex command": {CodexQuestion("old words\n" + codexCommandPrompt), Question{"Would you like to run the following command?\n$ touch cxfile1.txt\nEnvironment: local\nReason: May I create cxfile1.txt in the current workspace?",
			"1. Yes, proceed\n2. Yes, and don't ask again for commands that start with `touch cxfile1.txt`\n3. No, and tell Codex what to do differently"}},
		"codex edit": {CodexQuestion(codexEditPrompt), Question{"Would you like to make the following edits?\nDescription: Apply proposed file edits\nDestination: /tmp/x/cx/patchme.txt",
			"1. Yes, proceed\n2. Yes, and don't ask again for these files\n3. No, and tell Codex what to do differently"}},
		"codex, the question is above the screen": {CodexQuestion(codexCommandPrompt[strings.Index(codexCommandPrompt, "  Environment"):]), Question{}},
		"codex at rest": {CodexQuestion("› Ask Codex to do anything\n  ? for shortcuts\n"), Question{}},
		"grok trust":    {GrokAsked(grokScreen(t, "trust-question")), Question{"Do you trust the contents of this directory?\n/private/tmp/work/grokproj2\nGrok Build may run or modify contents in this directory,\nposing security risks.", "Yes, proceed (y)\nNo, quit (n)"}},
		"grok at rest":  {GrokAsked(grokScreen(t, "idle-empty")), Question{}},
		"muse trust": {MuseAsked(museCapture(t, "trust-120")), Question{"Do you trust this workspace?\nWorkspace: /private/tmp/claude-501/s/904020542473/scratchpad/musehome/work2\nTrusting allows project-local skills, rules, hooks, and plugin config to load before the model runs.\nOnly trust this workspace when you trust its contents.",
			"1. Trust and continue\n2. Quit"}},
		"muse approval": {MuseAsked(museAbove(t, "", "  Run rm -rf build?", "⟩ 1. Allow once", "  2. Reject once")), Question{}},
		"muse, a conversation line above bare choices": {MuseAsked(museAbove(t, "", "  Should I drop the old table too?", "", "⟩ 1. Allow once", "  2. Reject once")), Question{}},
		"muse approval under no question":              {MuseAsked(museAbove(t, "", "  Old words.", "", "⟩ 1. Allow once", "  2. Reject once")), Question{}},
		"muse at rest":                                 {MuseAsked(museCapture(t, "answered-idle-120")), Question{}},
		"claude's reader on a codex screen":            {PromptQuestion(ProgramClaude, codexCommandPrompt), Question{}},
		"claude at rest":                               {PromptQuestion(ProgramClaude, "❯ \n"), Question{}},
	} {
		if c.got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", name, c.got, c.want)
		}
	}
}

const codexPlanBox = `
  Implement this plan?
› 1. Yes, implement this plan
  2. No, stay in Plan mode
  Press enter to confirm or esc to go back
`

func TestOnlyTheOpenCodexBoxIsRead(t *testing.T) {
	old := "• Would you like to keep the old API, or drop it?\n  Would you like to keep the old API, or drop it?\n"
	for name, c := range map[string]struct{ screen, about string }{
		"an unknown title under an old question":                {old + codexPlanBox, ""},
		"an unknown title with a command under an old question": {old + "  Allow this network call?\n  Reason: it needs the net\n  $ curl x.test\n› 1. Yes\n  2. No\n  Press enter to confirm or esc to cancel\n", ""},
		"an old question right above bare choices":              {old + "› 1. Yes\n  2. No\n  Press enter to confirm or esc to cancel\n", ""},
		"a known title under an old question": {old + codexCommandPrompt,
			"Would you like to run the following command?\n$ touch cxfile1.txt\nEnvironment: local\nReason: May I create cxfile1.txt in the current workspace?"},
		"a title on two rows and a command of two lines": {old + "  Would you like to run the\n  following command?\n  $ cd /tmp/x\n    git push --force\n› 1. Yes\n  2. No\n  Press enter to confirm or esc to cancel\n",
			"Would you like to run the following command?\n$ cd /tmp/x\ngit push --force"},
		"a line of the command that looks like a choice": {"  Would you like to run the following command?\n  $ cat <<E\n    1. rm all\n    E\n› 1. Yes\n  2. No\n  Press enter to confirm or esc to cancel\n", ""},
	} {
		if got := CodexQuestion(c.screen).About; got != c.about {
			t.Errorf("%s:\n got %q\nwant %q", name, got, c.about)
		}
	}
}

const claudeTop = "────────────────────────────────────────\n"

func claudeAsks(command string) string {
	return " Bash command\n Push it\n╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌\n" + command + "╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌\n Do you want to proceed?\n ❯ 1. Yes\n   2. No\n Esc to cancel · Tab to amend\n"
}

func TestAClaudeCodeQuestionIsWholeOrNotRead(t *testing.T) {
	two := claudeAsks(" │ cd /tmp/x\n │ git push --force\n")
	for name, c := range map[string]struct {
		screen string
		want   Question
	}{
		"a command of two lines":                    {"old words\n" + claudeTop + two, Question{"Bash command\nPush it\ncd /tmp/x\ngit push --force\nDo you want to proceed?", "1. Yes\n2. No"}},
		"a numbered line in a command with no bars": {claudeTop + claudeAsks(" cat > notes.md <<EOF\n 1. first\n EOF\n rm -rf ~/data\n"), Question{}},
		"a numbered line behind the bars":           {claudeTop + claudeAsks(" │ cat > notes.md <<EOF\n │ 1. first\n │ EOF\n │ rm -rf ~/data\n"), Question{"Bash command\nPush it\ncat > notes.md <<EOF\n1. first\nEOF\nrm -rf ~/data\nDo you want to proceed?", "1. Yes\n2. No"}},
		"its top is not on the screen":              {two, Question{}},
		"every choice of a multiple choice":         {realScreen(t, "claude-2.1.337-named-question.txt"), Question{"☐ Color\nWhich color do I like?", "1. Red\n2. Blue\n3. Type something.\n4. Chat about this"}},
	} {
		if got := PromptQuestion(ProgramClaude, c.screen); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", name, got, c.want)
		}
	}
	if got := PromptQuestion(ProgramClaude, realScreen(t, "claude-plugin-choice-named.txt")).About; !strings.Contains(got, "?\nIt was installed") {
		t.Errorf("rows are glued together: %q", got)
	}
}
