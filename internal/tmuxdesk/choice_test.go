package tmuxdesk

import (
	"context"
	"os"
	"reflect"
	"strings"
	"testing"
)

// Claude Code's generic numbered select dialog (choice.go).

// capture is a real pane from testdata (names made neutral).
func capture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// pluginChoice is the dialog Claude Code shows when a plugin was installed
// while the session was open (from a real pane; the plugin's name made
// neutral).
func pluginChoice(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("testdata/claude-plugin-choice.txt")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// withTranscript puts some of the agent's transcript and the dialog's top
// rule above a dialog, as a real pane shows it.
func withTranscript(dialog, spinner string) string {
	return "❯ install the plugin\n\n⏺ Done.\n\n" + spinner + "\n" + strings.Repeat("─", 60) + "\n" + dialog
}

func TestParsePluginChoice(t *testing.T) {
	p := ParsePrompt(pluginChoice(t))
	if p.Kind != PromptClaudeChoice || !p.Answerable() {
		t.Fatalf("kind %d, answerable %v", p.Kind, p.Answerable())
	}
	if got, want := labels(p), []string{"1=Not now", "2=Turn it on", "3=Chat about this"}; !reflect.DeepEqual(got, want) {
		t.Errorf("options %q, want %q", got, want)
	}
	above := strings.Join(p.Above(), "\n")
	if !strings.Contains(above, "Turn on the plugin notes@example-plugins?") || !strings.Contains(above, "Plugins") {
		t.Errorf("above: %q", above)
	}
	if s := p.ShortLabel(2); s != "2 Turn it on" {
		t.Errorf("short label %q", s)
	}
	if ok, _ := ReplyReady(pluginChoice(t), ProgramClaude); ok {
		t.Error("a reply would be typed into the dialog")
	}
}

// The block is the dialog alone: a moving cursor or a ticking line in the
// transcript above it never makes two looks differ; the question's words do.
func TestChoiceBlockIsTheDialog(t *testing.T) {
	d := pluginChoice(t)
	a := ParsePrompt(withTranscript(d, "✻ Baked for 3s"))
	b := ParsePrompt(withTranscript(d, "✻ Baked for 4s"))
	moved := ParsePrompt(withTranscript(strings.Replace(strings.Replace(d, "❯ 1. Not now", "  1. Not now", 1), "  2. Turn it on", "❯ 2. Turn it on", 1), "✻ Baked for 3s"))
	other := ParsePrompt(withTranscript(strings.Replace(d, "notes@example-plugins", "mail@example-plugins", 1), "✻ Baked for 3s"))
	if a.Kind != PromptClaudeChoice || a.Block != b.Block || a.Block != moved.Block {
		t.Errorf("blocks differ:\n%s\n---\n%s\n---\n%s", a.Block, b.Block, moved.Block)
	}
	if strings.Contains(a.Block, "Baked") {
		t.Errorf("the transcript is in the block:\n%s", a.Block)
	}
	if other.Kind != PromptClaudeChoice || other.Block == a.Block {
		t.Errorf("another plugin's question has the same block")
	}
}

// The model's own multiple-choice question is the same dialog. Its "Type
// something" option only opens a text field (a digit does not choose it), so
// it is never offered; with the cursor in that field it is no prompt at all.
// A multi-select dialog, where a digit only ticks a box, is none either.
func TestAskUserQuestionChoice(t *testing.T) {
	p := ParsePrompt(claudeQuestion1)
	if p.Kind != PromptClaudeChoice {
		t.Fatalf("kind %d", p.Kind)
	}
	if got, want := labels(p), []string{"1=Red", "2=Blue", "4=Chat about this"}; !reflect.DeepEqual(got, want) {
		t.Errorf("options %q, want %q", got, want)
	}
	if !strings.Contains(p.Block, "You like red.") { // the description is not in the label but is in the question
		t.Errorf("the descriptions are not in the block:\n%s", p.Block)
	}
	inField := strings.Replace(strings.Replace(claudeQuestion1, "❯ 2. Blue", "  2. Blue", 1), "  3. Type something.", "❯ 3. Type something.", 1)
	multi := capture(t, "claude-2.1.337-multiselect.txt") // a real pane: a digit there only ticks a box
	for name, s := range map[string]string{"cursor in the text field": inField, "multi-select": multi} {
		if p := ParsePrompt(s); p.Kind != PromptNone || p.Answerable() {
			t.Errorf("%s: got %+v", name, p)
		}
	}
}

// Look-alikes are never a prompt: a numbered list in a message, the footer's
// words with no options, options scrolled off the top, no cursor or two, out
// of order, a stray line between two options, two rules, and the footer not
// at the bottom.
func TestChoiceLookAlikesOfferNothing(t *testing.T) {
	d := pluginChoice(t)
	const footer = "Enter to select · ↑/↓ to navigate · Esc to cancel\n"
	cases := map[string]string{
		"numbered list in a message":                             "⏺ Here is the plan:\n  1. Not now\n  2. Turn it on\n  3. Chat about this\n" + claudeIdle,
		"list and footer words in a message, then the input box": "⏺ It said:\n❯ 1. Not now\n  2. Turn it on\n" + footer + claudeIdle,
		"footer with no options":                                 "⏺ Done.\n────────────────\n" + footer,
		"footer under plain text":                                "Some question?\n" + footer,
		"options scrolled off":                                   "  2. Turn it on\n────────────────\n❯ 3. Chat about this\n" + footer,
		"no cursor":                                              strings.Replace(d, "❯ 1. Not now", "  1. Not now", 1),
		"two cursors":                                            strings.Replace(d, "  2. Turn it on", "❯ 2. Turn it on", 1),
		"out of order":                                           strings.Replace(d, "  2. Turn it on", "  4. Turn it on", 1),
		"one option":                                             " Question?\n❯ 1. Yes\n" + footer,
		"stray line between":                                     strings.Replace(d, "  2. Turn it on\n", "Some output\n  2. Turn it on\n", 1),
		"two rules":                                              strings.Replace(d, "  2. Turn it on\n", "────────────────\n  2. Turn it on\n", 1),
		"footer not at the bottom":                               d + "⏺ More output\n",
		"other footer":                                           strings.Replace(d, "Enter to select · ↑/↓ to navigate · Esc to cancel", "Enter to select · Esc to cancel", 1),
	}
	for name, screen := range cases {
		if p := ParsePrompt(screen); p.Kind != PromptNone || p.Answerable() {
			t.Errorf("%s: got %+v", name, p)
		}
	}
}

// The digit alone goes in, as for every other prompt (Claude Code 2.1.337
// picks and submits on the digit; no Enter), and only while the very same
// dialog shows.
func TestAnswerChoiceDialogSendsOnlyTheDigit(t *testing.T) {
	d, log := answerDesk(t, pluginChoice(t))
	label, err := d.AnswerChoice(context.Background(), agTarget, promptOf(pluginChoice(t)), 2)
	if err != nil || label != "2 Turn it on" {
		t.Fatalf("label %q, err %v", label, err)
	}
	if got := typed(t, log); len(got) != 1 || !reflect.DeepEqual(got[0], []string{"send-keys", "-t", "%7", "-l", "--", "2"}) {
		t.Errorf("typed %q", got)
	}
	other := strings.Replace(pluginChoice(t), "notes@example-plugins", "mail@example-plugins", 1)
	d, log = answerDesk(t, other)
	if _, err := d.AnswerChoice(context.Background(), agTarget, promptOf(pluginChoice(t)), 2); err == nil || len(typed(t, log)) != 0 {
		t.Errorf("another question was answered: err %v, typed %q", err, typed(t, log))
	}
}

// The whole question is on screen only when the dialog's top rule and its
// tab line right under it are: a dialog cut off at the top of the capture
// shows only its last lines, which two different questions can share, so it
// is never Whole (answering several agents at once needs it).
func TestChoiceWholeOnlyWithItsTop(t *testing.T) {
	d := pluginChoice(t)
	if p := ParsePrompt(withTranscript(d, "✻ Baked for 3s")); p.Kind != PromptClaudeChoice || !p.Whole {
		t.Errorf("the whole dialog under its rule: %+v", p)
	}
	if p := ParsePrompt(d); p.Kind != PromptClaudeChoice || p.Whole {
		t.Errorf("no top rule in the capture: %+v", p) // still answerable one at a time
	}
	// Two long questions that differ only in a line above the cut.
	long := func(first string) string {
		var b strings.Builder
		b.WriteString(strings.Repeat("─", 60) + "\n ☐ Plugins\n│ " + first + "\n")
		for i := 0; i < 50; i++ {
			b.WriteString("│ the same line\n")
		}
		return b.String() + "❯ 1. Not now\n  2. Turn it on\n" + strings.Repeat("─", 60) + "\n  3. Chat about this\nEnter to select · ↑/↓ to navigate · Esc to cancel\n"
	}
	cut := func(s string) string { l := strings.Split(s, "\n"); return strings.Join(l[len(l)-30:], "\n") }
	a, b := ParsePrompt(cut(long("Turn on notes?"))), ParsePrompt(cut(long("Delete every note?")))
	if a.Kind != PromptClaudeChoice || b.Kind != PromptClaudeChoice || a.Whole || b.Whole {
		t.Errorf("a cut-off question counts as whole: %+v / %+v", a, b)
	}
	if a.Block != b.Block {
		t.Errorf("the test's two cut questions should look the same in their last lines")
	}
	if full := ParsePrompt(long("Turn on notes?")); full.Whole {
		t.Errorf("a dialog taller than the window counts as whole: %+v", full)
	}
}

// Real captures of other Claude Code 2.1.337 screens (testdata, from a
// throwaway session): the tabbed question of a two-question call is the
// plain dialog (a digit answers the first question and goes on to the
// second); its "Review your answers" tab and the plan approval, which do not
// carry the footer, are no prompt; the multi-select one is none either.
func TestRealClaudeDialogs(t *testing.T) {
	two := ParsePrompt(capture(t, "claude-2.1.337-two-questions.txt"))
	if two.Kind != PromptClaudeChoice || !two.Whole {
		t.Fatalf("two questions: %+v", two)
	}
	if got, want := labels(two), []string{"1=Red", "2=Blue", "4=Chat about this"}; !reflect.DeepEqual(got, want) {
		t.Errorf("two questions: options %q, want %q", got, want)
	}
	if !strings.Contains(two.Block, "Which color do you like?") || !strings.Contains(two.Block, "☐ Color  ☐ Fruit") {
		t.Errorf("two questions: block %q", two.Block)
	}
	for _, name := range []string{"claude-2.1.337-review-answers.txt", "claude-2.1.337-plan-approval.txt", "claude-2.1.337-multiselect.txt"} {
		if p := ParsePrompt(capture(t, name)); p.Kind != PromptNone || p.Answerable() {
			t.Errorf("%s: got %+v", name, p)
		}
	}
}

// In a session started with --name (every agent Arbor starts) Claude Code
// draws a rule with the session's name under the dialog. That one line is
// allowed after the footer, and nothing else: from the owner's plugin
// question (names made neutral) and a real named session's question.
func TestChoiceInANamedSession(t *testing.T) {
	plugin := ParsePrompt(capture(t, "claude-plugin-choice-named.txt"))
	if plugin.Kind != PromptClaudeChoice || !plugin.Whole {
		t.Fatalf("the plugin question in a named session: %+v", plugin)
	}
	if got, want := labels(plugin), []string{"1=Not now", "2=Turn it on", "3=Chat about this"}; !reflect.DeepEqual(got, want) {
		t.Errorf("options %q, want %q", got, want)
	}
	if strings.Contains(plugin.Block, "proj-agent") {
		t.Errorf("the session rule is in the block:\n%s", plugin.Block)
	}
	real := ParsePrompt(capture(t, "claude-2.1.337-named-question.txt"))
	if real.Kind != PromptClaudeChoice || !real.Whole {
		t.Fatalf("a real named session's question: %+v", real)
	}
	if got, want := labels(real), []string{"1=Red", "2=Blue", "4=Chat about this"}; !reflect.DeepEqual(got, want) {
		t.Errorf("options %q, want %q", got, want)
	}
	// Another session name is the same question.
	other := strings.Replace(capture(t, "claude-plugin-choice-named.txt"), "──── proj-agent ─", "──── another-one ─", 1)
	if p := ParsePrompt(other); p.Kind != PromptClaudeChoice || p.Block != plugin.Block {
		t.Errorf("another session's name changed the question: %+v", p)
	}
	named := capture(t, "claude-plugin-choice-named.txt")
	footer := "Enter to select · ↑/↓ to navigate · Esc to cancel\n"
	cases := map[string]string{
		"two session rules":             named + strings.Repeat("─", 70) + "\n",
		"words after the session rule":  named + "⏺ More output\n",
		"words between footer and rule": strings.Replace(named, footer, footer+"⏺ More output\n", 1),
		"a rule with words in it":       strings.Replace(named, "──── proj-agent ─", "──── some words that are not a name at all, far too long for one ─", 1),
		"a rule with ─ in the label":    strings.Replace(named, "──── proj-agent ─", "──── proj─agent ─", 1),
		"an indented rule":              indentLast(named),
	}
	for name, screen := range cases {
		if p := ParsePrompt(screen); p.Kind != PromptNone || p.Answerable() {
			t.Errorf("%s: got %+v", name, p)
		}
	}
}

// indentLast puts two spaces before a screen's last line.
func indentLast(screen string) string {
	l := strings.Split(strings.TrimRight(screen, "\n"), "\n")
	l[len(l)-1] = "  " + l[len(l)-1]
	return strings.Join(l, "\n") + "\n"
}

func TestSessionRule(t *testing.T) {
	for line, want := range map[string]bool{
		strings.Repeat("─", 40):                     true,
		strings.Repeat("─", 40) + " cse101 ─":       true,
		strings.Repeat("─", 40) + " my agent ─":     true,
		strings.Repeat("─", 4) + " cse101 ─":        false,
		" " + strings.Repeat("─", 40) + " cse101 ─": false,
		strings.Repeat("─", 40) + " cse101":         false,
		strings.Repeat("─", 40) + "  cse101 ─":      false,
		strings.Repeat("─", 40) + " a─b ─":          false,
		strings.Repeat("─", 40) + " ─":              false,
		"Enter to select · ↑/↓ to navigate":         false,
	} {
		if got := sessionRule(line); got != want {
			t.Errorf("sessionRule(%q) = %v, want %v", line, got, want)
		}
	}
}
