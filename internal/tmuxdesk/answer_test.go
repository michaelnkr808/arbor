package tmuxdesk

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// The screens below are the shapes captured from real
// Claude Code and Codex screens (paths shortened).

const claudeBashPrompt = ` Bash command
 Tip: auto mode handles these prompts for you
 Print working directory and list entries again
╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌
 pwd; ls -la .
╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌

 Do you want to proceed?
 ❯ 1. Yes
   2. Yes, and always allow access to /tmp/x/perm from
      this project
   3. Yes, and switch to auto mode · auto mode handles these prompts for you
   4. No
 Esc to cancel · Tab to amend
`

const claudeFilePrompt = ` Create file
 hello.txt
╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌
  1 hi
╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌
 Do you want to create hello.txt?
 ❯ 1. Yes
   2. Yes, and switch to accept edits (auto-approve file edits) for this session (shift+tab)
   3. No
 Esc to cancel · Tab to amend
`

const claudeQuestion1 = `  ☐ Color
Which color do you like: red or blue?
  1. Red
     You like red.
❯ 2. Blue
     You like blue.
  3. Type something.
────────────────────────────────
  4. Chat about this
Enter to select · ↑/↓ to navigate · Esc to cancel
`

const claudeTrust = `Accessing workspace:
 /tmp/x/perm
 Quick safety check: Is this a project you created or one you trust? ...
 Security guide
 ❯ No, exit
   Yes, I trust this folder
 Enter to confirm · Esc to cancel
`

const claudeIdle = `
────────────────────────────────
❯
────────────────────────────────
  ? for shortcuts
`

const codexCommandPrompt = `
  Would you like to run the following command?
  Environment: local
  Reason: May I create cxfile1.txt in the current workspace?
  $ touch cxfile1.txt
› 1. Yes, proceed (y)
  2. Yes, and don't ask again for commands that start with ` + "`touch cxfile1.txt`" + ` (p)
  3. No, and tell Codex what to do differently (esc)
  Press enter to confirm or esc to cancel
`

const codexEditPrompt = `
  • Added patchme.txt (+1 -0)
      1 +hi
  Would you like to make the following edits?
  Description: Apply proposed file edits
  Destination: /tmp/x/cx/patchme.txt
  1. Yes, proceed (y)
› 2. Yes, and don't ask again for these files (a)
  3. No, and tell Codex what to do differently (esc)
  Press enter to confirm or esc to cancel
`

const codexUpdate = `  Update available · 0.166.0 → 0.167.0

› 1. Update now (runs ` + "`npm install -g @openai/codex`" + `)
  2. Skip
  3. Skip until next version

  enter continue · esc skip
`

func labels(p Prompt) []string {
	var out []string
	for _, o := range p.Options {
		out = append(out, strconv_(o.Number)+"="+o.Label)
	}
	return out
}

func strconv_(n int) string { return string(rune('0' + n)) }

func TestParsePromptClaudeBash(t *testing.T) {
	p := ParsePrompt(claudeBashPrompt)
	if p.Kind != PromptClaudePermission {
		t.Fatalf("kind = %v", p.Kind)
	}
	want := []string{
		"1=Yes",
		"2=Yes, and always allow access to /tmp/x/perm from this project",
		"3=Yes, and switch to auto mode · auto mode handles these prompts for you",
		"4=No",
	}
	if got := labels(p); !reflect.DeepEqual(got, want) {
		t.Errorf("options %q, want %q", got, want)
	}
	if !p.Answerable() || p.Label(4) != "No" || p.Label(5) != "" {
		t.Errorf("Answerable/Label wrong: %+v", p)
	}
	if !strings.Contains(p.Block, "pwd; ls -la .") {
		t.Errorf("the block lacks the command it is about:\n%s", p.Block)
	}
}

func TestParsePromptClaudeFile(t *testing.T) {
	p := ParsePrompt(claudeFilePrompt)
	if p.Kind != PromptClaudePermission || len(p.Options) != 3 || p.Label(3) != "No" {
		t.Fatalf("got %+v", p)
	}
	if !strings.HasSuffix(p.Label(2), "(shift+tab)") {
		t.Errorf("label 2 = %q", p.Label(2))
	}
}

func TestParsePromptCodex(t *testing.T) {
	p := ParsePrompt(codexCommandPrompt)
	if p.Kind != PromptCodexApproval || len(p.Options) != 3 {
		t.Fatalf("got %+v", p)
	}
	if p.Label(1) != "Yes, proceed" || p.Label(3) != "No, and tell Codex what to do differently" {
		t.Errorf("labels %q", labels(p))
	}
	if !strings.Contains(p.Block, "$ touch cxfile1.txt") {
		t.Errorf("the block lacks the command:\n%s", p.Block)
	}
	e := ParsePrompt(codexEditPrompt)
	if e.Kind != PromptCodexApproval || len(e.Options) != 3 || e.Label(2) != "Yes, and don't ask again for these files" {
		t.Fatalf("edit prompt: %+v", e)
	}
}

// Moving the cursor must not make the block differ.
func TestBlockIgnoresTheCursor(t *testing.T) {
	moved := strings.Replace(strings.Replace(claudeBashPrompt, "❯ 1.", "  1.", 1), "   4. No", " ❯ 4. No", 1)
	if a, b := ParsePrompt(claudeBashPrompt).Block, ParsePrompt(moved).Block; a != b {
		t.Errorf("blocks differ:\n%s\n---\n%s", a, b)
	}
}

func TestUnrecognisedScreensOfferNothing(t *testing.T) {
	cases := map[string]string{
		"empty":                           "",
		"idle claude":                     claudeIdle,
		"prompt words in text":            "I wrote: Do you want to proceed?\n 1. Yes\n 2. No\nEsc to cancel\nand then more output\n",
		"answered prompt above":           claudeBashPrompt + "\n⎿ done\n❯ \n",
		"one option":                      " Do you want to proceed?\n ❯ 1. Yes\n Esc to cancel · Tab to amend\n",
		"no tab to amend":                 strings.Replace(claudeBashPrompt, " · Tab to amend", "", 1),
		"first is not yes":                strings.Replace(claudeBashPrompt, "1. Yes", "1. Maybe", 1),
		"last is not no":                  strings.Replace(claudeBashPrompt, "4. No", "4. Cancel", 1),
		"gap after question":              strings.Replace(claudeBashPrompt, " Do you want to proceed?\n", " Do you want to proceed?\n some text\n", 1),
		"model text above another dialog": "I will ask: Do you want to proceed?\n" + strings.Replace(claudeBashPrompt, " Do you want to proceed?", " Which model?", 1),
		"codex unknown header":            strings.Replace(codexCommandPrompt, "Environment: local", "Note: look here", 1),
		"codex no header":                 "  Would you like to run the following command?\n› 1. Yes, proceed (y)\n  2. No (esc)\n  Press enter to confirm or esc to cancel\n",
		"codex model text above a menu":   "  Would you like to run the following command?\n  say something clever\n› 1. Yes, proceed (y)\n  2. No (esc)\n  Press enter to confirm or esc to cancel\n",
		"out of order":                    " Do you want to proceed?\n 2. Yes\n 3. No\n Esc to cancel · Tab to amend\n",
	}
	for name, screen := range cases {
		if p := ParsePrompt(screen); p.Kind != PromptNone || len(p.Options) != 0 || p.Answerable() {
			t.Errorf("%s: got %+v", name, p)
		}
	}
}

func TestFirstRunScreensAreRefused(t *testing.T) {
	// Claude's trust question is answered with A and a digit now
	// (trust_test.go); Codex's trust screen is still the owner's to answer.
	codexTrust := "  You are running Codex in /tmp/x\n  Do you trust the contents of this directory?\n› 1. Yes, continue\n  2. No, quit\n  Press enter to continue\n"
	trust := ParsePrompt(codexTrust)
	if trust.Kind != PromptRefused || trust.Refusal != RefusalTrust || trust.Answerable() || len(trust.Options) != 0 {
		t.Errorf("codex trust screen: %+v", trust)
	}
	update := ParsePrompt(codexUpdate)
	if update.Kind != PromptRefused || update.Refusal != RefusalUpdate || update.Answerable() {
		t.Errorf("update screen: %+v", update)
	}
	if !strings.Contains(update.Refusal, "update screen; answer it yourself") {
		t.Errorf("notice = %q", update.Refusal)
	}
	// A skipped update banner above the real input line is not the update screen.
	banner := "│ ✨ Update available! 0.166.0 -> 0.167.0 │\n\n› Ask Codex to do anything\n\n  ? for shortcuts\n"
	if p := ParsePrompt(banner); p.Kind != PromptNone {
		t.Errorf("banner: %+v", p)
	}
}

func TestReplyReady(t *testing.T) {
	cases := []struct {
		name, screen, program string
		want                  bool
	}{
		{"claude idle", claudeIdle, ProgramClaude, true},
		{"claude placeholder after a no-break space", "\n────────────────────────────────\n❯ Try \"fix lint errors\"\n────────────────────────────────\n  ? for shortcuts\n", ProgramClaude, true},
		{"claude permission", claudeBashPrompt, ProgramClaude, false},
		{"claude trust", claudeTrust, ProgramClaude, false},
		{"claude question menu", claudeQuestion1, ProgramClaude, false},
		{"claude blank", "\n\n", ProgramClaude, false},
		{"codex idle", idleScreen, ProgramCodex, true},
		{"codex approval", codexCommandPrompt, ProgramCodex, false},
		{"codex update", codexUpdate, ProgramCodex, false},
	}
	for _, c := range cases {
		got, why := ReplyReady(c.screen, c.program)
		if got != c.want || (!got && why == "") {
			t.Errorf("%s: ReplyReady = %v (%q), want %v", c.name, got, why, c.want)
		}
	}
}

// ---- typing, with the fake tmux ----

const paneInfo = "ag\tclaude\t100\tclaude --model haiku"

// typedIdle is claudeIdle with text on the input line.
func typedIdle(text string) string {
	return "\n────────────────────────────────\n❯ " + text + "\n────────────────────────────────\n  ? for shortcuts\n"
}

// answerDesk is a fake desk whose pane %7 in session "ag" runs claude (pid
// 4242, a child of the pane's process 100). screens are what successive
// captures of %7 show; the last one repeats.
func answerDesk(t *testing.T, screens ...string) (*Desk, string) {
	t.Helper()
	d, log := fakeDesk(t, false)
	d.EnterDelay = 0
	dir := t.TempDir()
	for i, s := range screens {
		if err := os.WriteFile(filepath.Join(dir, "_7."+strconv.Itoa(i+1)), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("FAKE_TMUX_CAPDIR", dir)
	t.Setenv("FAKE_TMUX_PANEINFO", paneInfo)
	d.ReadProcessTable = func(context.Context) (map[int]int, error) {
		return map[int]int{4242: 100, 100: 1}, nil
	}
	return d, log
}

var agTarget = Target{PaneID: "%7", Session: "ag", PID: 4242}

// promptOf is ParsePrompt of a screen read from pane %7.
func promptOf(screen string) Prompt {
	p := ParsePrompt(screen)
	p.PaneID = "%7"
	return p
}

func typed(t *testing.T, log string) [][]string {
	t.Helper()
	var out [][]string
	for _, c := range calls(t, log) {
		switch c[0] {
		case "send-keys", "set-buffer", "paste-buffer", "delete-buffer":
			out = append(out, c)
		}
	}
	return out
}

func TestAnswerChoiceSendsOnlyTheDigit(t *testing.T) {
	d, log := answerDesk(t, claudeBashPrompt)
	label, err := d.AnswerChoice(context.Background(), agTarget, promptOf(claudeBashPrompt), 4)
	if err != nil || label != "4 No" {
		t.Fatalf("label %q, err %v", label, err)
	}
	got := typed(t, log)
	if len(got) != 1 || !reflect.DeepEqual(got[0], []string{"send-keys", "-t", "%7", "-l", "--", "4"}) {
		t.Errorf("typed %q", got)
	}
}

func TestShortLabelKeepsNoCommandOrPath(t *testing.T) {
	p := promptOf(claudeBashPrompt)
	want := map[int]string{1: "1 Yes", 2: "2 Yes, and always allow", 3: "3 Yes, and switch to auto mode", 4: "4 No"}
	for n, w := range want {
		if got := p.ShortLabel(n); got != w {
			t.Errorf("ShortLabel(%d) = %q, want %q", n, got, w)
		}
	}
	c := promptOf(codexCommandPrompt)
	if got := c.ShortLabel(2); got != "2 Yes, and don't ask again" {
		t.Errorf("codex ShortLabel(2) = %q", got)
	}
}

func TestAnswerChoiceRefusesAChangedScreen(t *testing.T) {
	want := promptOf(claudeBashPrompt)
	changed := map[string]string{
		"a different command": strings.Replace(claudeBashPrompt, "pwd; ls -la .", "rm -rf /", 1),
		"prompt gone":         "⎿ ran it\n\n❯ \n",
		"another kind":        codexCommandPrompt,
		"different options":   strings.Replace(claudeBashPrompt, "4. No", "4. Nope", 1),
	}
	for name, screen := range changed {
		d, log := answerDesk(t, screen)
		_, err := d.AnswerChoice(context.Background(), agTarget, want, 1)
		if !errors.Is(err, ErrScreenChanged) {
			t.Errorf("%s: err = %v", name, err)
		}
		if len(typed(t, log)) != 0 {
			t.Errorf("%s: something was typed: %q", name, typed(t, log))
		}
	}
	if ErrScreenChanged.Error() != "the screen changed; look again" {
		t.Errorf("message = %q", ErrScreenChanged)
	}
}

// The pane is gone and tmux answers about some other pane (a real tmux does
// that for display-message): nothing is typed, for an option or a reply, for
// Claude or Codex.
func TestAGonePaneIsNeverTypedInto(t *testing.T) {
	d, log := answerDesk(t, claudeBashPrompt, claudeBashPrompt, claudeBashPrompt)
	t.Setenv("FAKE_TMUX_GONE", "1")
	if _, err := d.AnswerChoice(context.Background(), agTarget, promptOf(claudeBashPrompt), 1); !errors.Is(err, ErrNotAgent) {
		t.Errorf("AnswerChoice err = %v, want ErrNotAgent", err)
	}
	if _, err := d.Reply(context.Background(), agTarget, ProgramClaude, "hello"); !errors.Is(err, ErrNotAgent) {
		t.Errorf("Reply (Claude) err = %v, want ErrNotAgent", err)
	}
	codex := Target{PaneID: "%7", Session: "ag"}
	if _, err := d.Reply(context.Background(), codex, ProgramCodex, "hello"); !errors.Is(err, ErrNotAgent) {
		t.Errorf("Reply (Codex) err = %v, want ErrNotAgent", err)
	}
	if got := typed(t, log); len(got) != 0 {
		t.Errorf("something was typed into a gone pane: %q", got)
	}
	// The same call with the pane there still works.
	t.Setenv("FAKE_TMUX_GONE", "")
	if _, err := d.AnswerChoice(context.Background(), agTarget, promptOf(claudeBashPrompt), 1); err != nil {
		t.Errorf("with the pane present: %v", err)
	}
}

// The prompt was read from another pane than the one the key would go to.
func TestAnswerChoiceRefusesAPromptFromAnotherPane(t *testing.T) {
	d, log := answerDesk(t, claudeBashPrompt)
	p := ParsePrompt(claudeBashPrompt)
	p.PaneID = "%9"
	if _, err := d.AnswerChoice(context.Background(), agTarget, p, 1); !errors.Is(err, ErrScreenChanged) {
		t.Errorf("err = %v", err)
	}
	p.PaneID = "" // a prompt that was not read from any pane
	if _, err := d.AnswerChoice(context.Background(), agTarget, p, 1); err == nil {
		t.Error("a prompt with no pane was answered")
	}
	if len(typed(t, log)) != 0 {
		t.Errorf("typed %q", typed(t, log))
	}
}

func TestAnswerChoiceRefusesWhatIsNotAnOption(t *testing.T) {
	d, log := answerDesk(t, claudeBashPrompt)
	for _, n := range []int{0, 5, 9, 10} {
		if _, err := d.AnswerChoice(context.Background(), agTarget, promptOf(claudeBashPrompt), n); err == nil {
			t.Errorf("option %d accepted", n)
		}
	}
	if _, err := d.AnswerChoice(context.Background(), agTarget, promptOf(claudeTrust), 1); err == nil {
		t.Error("the trust dialog was answered")
	}
	if _, err := d.AnswerChoice(context.Background(), agTarget, Prompt{PaneID: "%7"}, 1); err == nil {
		t.Error("an empty prompt was answered")
	}
	if len(typed(t, log)) != 0 {
		t.Errorf("typed %q", typed(t, log))
	}
}

func TestNeverTypesIntoTheWrongPane(t *testing.T) {
	want := promptOf(claudeBashPrompt)
	// Arbor's own pane (TMUX_PANE) and own session.
	d, log := answerDesk(t, claudeBashPrompt, claudeIdle)
	d.Getenv = func(name string) string {
		switch name {
		case "TMUX":
			return "/tmp/tmux-1/default,1,0"
		case "TMUX_PANE":
			return "%7"
		}
		return ""
	}
	if _, err := d.AnswerChoice(context.Background(), agTarget, want, 1); err == nil {
		t.Error("answered Arbor's own pane")
	}
	if _, err := d.Reply(context.Background(), agTarget, ProgramClaude, "hi"); err == nil {
		t.Error("replied into Arbor's own pane")
	}
	t.Setenv("FAKE_TMUX_OWN", "ag")
	d.Getenv = func(name string) string { // another pane, but Arbor's session
		if name == "TMUX" {
			return "/tmp/tmux-1/default,1,0"
		}
		return ""
	}
	if _, err := d.AnswerChoice(context.Background(), agTarget, want, 1); err == nil {
		t.Error("answered a pane in Arbor's own session")
	}
	// Not a pane id, not a session name, a pane that is in another session.
	d.Getenv = func(string) string { return "" }
	for _, bad := range []Target{{PaneID: "7", Session: "ag", PID: 4242}, {PaneID: "%7;x", Session: "ag", PID: 4242}, {PaneID: "%7", Session: "", PID: 4242}, {PaneID: "%7", Session: "other", PID: 4242}} {
		if _, err := d.AnswerChoice(context.Background(), bad, want, 1); err == nil {
			t.Errorf("answered target %+v", bad)
		}
		if _, err := d.Reply(context.Background(), bad, ProgramClaude, "hi"); err == nil {
			t.Errorf("replied to target %+v", bad)
		}
	}
	if len(typed(t, log)) != 0 {
		t.Errorf("typed %q", typed(t, log))
	}
}

// The agent ended and the pane is a shell (or runs anything else), or the pid
// is gone or is not in that pane: nothing is typed.
func TestNeverTypesIntoAShellOrAReusedPane(t *testing.T) {
	cases := map[string]struct {
		info   string
		target Target
		table  map[int]int
	}{
		"zsh in the pane":         {"ag\tzsh\t100\tzsh", agTarget, map[int]int{4242: 100, 100: 1}},
		"login shell":             {"ag\t-bash\t100\tbash", agTarget, map[int]int{4242: 100, 100: 1}},
		"the pid is gone":         {paneInfo, agTarget, map[int]int{100: 1}},
		"the pid moved elsewhere": {paneInfo, agTarget, map[int]int{4242: 555, 555: 1, 100: 1}},
		"no pid known":            {paneInfo, Target{PaneID: "%7", Session: "ag"}, map[int]int{4242: 100, 100: 1}},
		"another session now":     {"other\tclaude\t100\tclaude", agTarget, map[int]int{4242: 100, 100: 1}},
	}
	for name, c := range cases {
		d, log := answerDesk(t, claudeBashPrompt, claudeIdle)
		t.Setenv("FAKE_TMUX_PANEINFO", c.info)
		table := c.table
		d.ReadProcessTable = func(context.Context) (map[int]int, error) { return table, nil }
		if _, err := d.AnswerChoice(context.Background(), c.target, promptOf(claudeBashPrompt), 1); err == nil {
			t.Errorf("%s: answered", name)
		}
		if _, err := d.Reply(context.Background(), c.target, ProgramClaude, "hi"); err == nil {
			t.Errorf("%s: replied", name)
		}
		if len(typed(t, log)) != 0 {
			t.Errorf("%s: typed %q", name, typed(t, log))
		}
	}
	// A Codex pane must run codex.
	d, log := answerDesk(t, idleScreen)
	t.Setenv("FAKE_TMUX_PANEINFO", "ag\tzsh\t100\tzsh")
	if _, err := d.Reply(context.Background(), Target{PaneID: "%7", Session: "ag"}, ProgramCodex, "hi"); err == nil {
		t.Error("typed into a shell in a Codex session")
	}
	if len(typed(t, log)) != 0 {
		t.Errorf("typed %q", typed(t, log))
	}
}

func TestReplyPastesThenEnter(t *testing.T) {
	text := "run it; \x1b[31mnow\x07;"
	d, log := answerDesk(t, claudeIdle, typedIdle("run it; [31mnow;"))
	cut, err := d.Reply(context.Background(), agTarget, ProgramClaude, text)
	if err != nil || cut {
		t.Fatalf("cut %v err %v", cut, err)
	}
	got := typed(t, log)
	if len(got) != 2 {
		t.Fatalf("typed %q", got)
	}
	paste := got[0]
	name := paste[2]
	want := append([]string{"set-buffer", "-b", name, "--", `run it; [31mnow\;`, ";"}, pasteGuardOf(name, false)...)
	if !strings.HasPrefix(name, "arbor-reply-") || !reflect.DeepEqual(paste, want) {
		t.Errorf("paste call %q\nwant %q", paste, want)
	}
	if !reflect.DeepEqual(got[1], []string{"send-keys", "-t", "%7", "Enter"}) {
		t.Errorf("enter call %q", got[1])
	}
}

func TestEveryReplyUsesItsOwnBuffer(t *testing.T) {
	names := map[string]bool{}
	for i := 0; i < 3; i++ {
		d, log := answerDesk(t, claudeIdle, typedIdle("hello"))
		if _, err := d.Reply(context.Background(), agTarget, ProgramClaude, "hello"); err != nil {
			t.Fatal(err)
		}
		names[typed(t, log)[0][2]] = true
	}
	if len(names) != 3 {
		t.Errorf("buffer names repeat: %v", names)
	}
}

// The screen changes between the paste and Enter: Enter is not pressed.
func TestReplyDoesNotPressEnterWhenTheScreenChangedAfterThePaste(t *testing.T) {
	for name, after := range map[string]string{
		"a permission prompt came up": claudeBashPrompt,
		"the text is not on the line": claudeIdle,
		"the agent started working":   typedIdle("hello there") + "✻ Working (3s · esc to interrupt)\n",
		"another menu":                typedIdle("hello there") + "Enter to select · Esc to cancel\n",
	} {
		d, log := answerDesk(t, claudeIdle, after)
		_, err := d.Reply(context.Background(), agTarget, ProgramClaude, "hello there")
		if !errors.Is(err, ErrScreenChanged) {
			t.Errorf("%s: err = %v", name, err)
		}
		for _, c := range typed(t, log) {
			if c[0] == "send-keys" {
				t.Errorf("%s: a key was sent: %q", name, c)
			}
		}
	}
}

func TestReplyRefusesAChangedOrBusyScreen(t *testing.T) {
	for name, screen := range map[string]string{
		"a permission prompt came up": claudeBashPrompt,
		"trust dialog":                claudeTrust,
		"no input line":               "working...\n",
		"a shell prompt":              "~/code on main\n❯ \n",
		"a shell prompt under a rule": "────────────────────\n~/code\n❯ ls\n",
		"claude is working":           claudeIdle + "✻ Working (3s · esc to interrupt)\n",
	} {
		d, log := answerDesk(t, screen)
		if _, err := d.Reply(context.Background(), agTarget, ProgramClaude, "hi"); !errors.Is(err, ErrScreenChanged) {
			t.Errorf("%s: err = %v", name, err)
		}
		if len(typed(t, log)) != 0 {
			t.Errorf("%s: typed %q", name, typed(t, log))
		}
	}
	for name, screen := range map[string]string{
		"codex approval": codexCommandPrompt,
		"codex working":  "• Working (3s • esc to interrupt)\n\n› Ask Codex to do anything\n  ? for shortcuts\n",
	} {
		d, log := answerDesk(t, screen)
		t.Setenv("FAKE_TMUX_PANEINFO", "ag\tcodex\t100\tcodex")
		if _, err := d.Reply(context.Background(), Target{PaneID: "%7", Session: "ag"}, ProgramCodex, "hi"); !errors.Is(err, ErrScreenChanged) {
			t.Errorf("%s: err = %v", name, err)
		}
		if len(typed(t, log)) != 0 {
			t.Errorf("%s: typed %q", name, typed(t, log))
		}
	}
}

func TestReplyToIdleCodex(t *testing.T) {
	d, log := answerDesk(t, idleScreen, "  gpt\n\n› hello codex\n\n  ? for shortcuts\n")
	t.Setenv("FAKE_TMUX_PANEINFO", "ag\tcodex\t100\tcodex")
	if _, err := d.Reply(context.Background(), Target{PaneID: "%7", Session: "ag"}, ProgramCodex, "hello codex"); err != nil {
		t.Fatal(err)
	}
	if got := typed(t, log); len(got) != 2 || got[1][len(got[1])-1] != "Enter" {
		t.Errorf("typed %q", got)
	}
}

func TestReplyRefusesCommandPrefixes(t *testing.T) {
	for _, text := range []string{"/clear", "!rm -rf x", "# remember this", "  /model"} {
		d, log := answerDesk(t, claudeIdle, typedIdle("x"))
		_, err := d.Reply(context.Background(), agTarget, ProgramClaude, text)
		if err == nil || !strings.Contains(err.Error(), "which the agent would treat as a command") {
			t.Errorf("%q: err = %v", text, err)
		}
		if len(typed(t, log)) != 0 {
			t.Errorf("%q: typed %q", text, typed(t, log))
		}
	}
	if ReplyPrefixProblem("a / b") != "" || ReplyPrefixProblem("Re x: /clear") != "" {
		t.Error("a slash inside a reply was refused")
	}
}

func TestCleanReply(t *testing.T) {
	got, cut := CleanReply("a​b‮c\x1b[0m d­e\n\tf️")
	if got != "abc[0m de f" || cut {
		t.Errorf("got %q cut %v", got, cut)
	}
	long, cut := CleanReply(strings.Repeat("é", MaxReplyRunes+50))
	if !cut || len([]rune(long)) != MaxReplyRunes || !utf8.ValidString(long) {
		t.Errorf("long: %d runes, cut %v", len([]rune(long)), cut)
	}
	if _, cut := CleanReply("short"); cut {
		t.Error("short text reported as cut")
	}
	if got, _ := CleanReply("\x1b\x07\n​"); got != "" {
		t.Errorf("got %q", got)
	}
	d, log := answerDesk(t, claudeIdle, typedIdle("ééé"))
	if _, err := d.Reply(context.Background(), agTarget, ProgramClaude, "\x1b\x07\n"); err == nil {
		t.Error("an empty reply was sent")
	}
	if len(typed(t, log)) != 0 {
		t.Errorf("typed %q", typed(t, log))
	}
}

func TestReplyReportsACut(t *testing.T) {
	d, _ := answerDesk(t, claudeIdle, typedIdle("aaaaaaaaaaaaaaaaaaaa"))
	cut, err := d.Reply(context.Background(), agTarget, ProgramClaude, strings.Repeat("a", MaxReplyRunes+10))
	if err != nil || !cut {
		t.Errorf("cut %v err %v", cut, err)
	}
}

// A failed paste leaves no buffer behind.
func TestFailedPasteDeletesTheBuffer(t *testing.T) {
	d, log := answerDesk(t, claudeIdle)
	t.Setenv("FAKE_TMUX_FAIL_PASTE", "1")
	if _, err := d.Reply(context.Background(), agTarget, ProgramClaude, "hi"); err == nil {
		t.Fatal("the failure was not reported")
	}
	var sawDelete bool
	for _, c := range typed(t, log) {
		sawDelete = sawDelete || c[0] == "delete-buffer"
		if c[0] == "send-keys" {
			t.Errorf("Enter after a failed paste: %q", c)
		}
	}
	if !sawDelete {
		t.Errorf("the buffer was not deleted: %q", typed(t, log))
	}
}

// Screens as Claude Code 2.1 draws them (captured live): the command menu
// over the box with "/close" highlighted, then the line completed with the
// skill's argument hint after the first Enter.
const (
	slashRule       = "────────────────────────────────"
	slashTranscript = "❯ Please read README.md\n  Read 1 file\n⏺ README.md says scratch.\n"
	slashMenu       = slashTranscript + "  ❯ /close                          End-of-session ritual for Claude Code.\n" +
		"                                    Reviews the session, updates memory, writ…\n" +
		"    /ship                           Open a pull request if there is none,\n" +
		slashRule + "\n❯ /close\n" + slashRule + "\n  Sonnet 5.5 · ctx 4%\n"
	slashCompleted = slashTranscript + "✻ Crunched for 2s\n" + slashRule + "\n❯ /close  [mode]\n" + slashRule + "\n  Sonnet 5.5 · ctx 4%\n"
	slashRunning   = slashTranscript + "❯ /close\n✻ Working (3s · esc to interrupt)\n" + slashRule + "\n❯ \n" + slashRule + "\n"
)

// The command path types only an exact command of the fixed list ("/close"),
// as keys. With the menu open over the box and "/close" highlighted, the
// first Enter completes it and the second runs it; with no menu, one Enter
// runs it; when the first Enter already ran it, nothing more is typed.
func TestSlashCommandTypesCloseThenEnter(t *testing.T) {
	keys := []string{"send-keys", "-t", "%7", "-l", "--", "/close"}
	enter := []string{"send-keys", "-t", "%7", "Enter"}
	for name, c := range map[string]struct {
		screens []string
		enters  int
	}{
		"menu, then completed":     {[]string{claudeIdle, slashMenu, slashCompleted, slashRunning}, 2},
		"menu, then it ran":        {[]string{claudeIdle, slashMenu, slashRunning}, 1},
		"menu, then an empty box":  {[]string{claudeIdle, slashMenu, claudeIdle}, 1},
		"no menu":                  {[]string{claudeIdle, typedIdle("/close")}, 1},
		"an old /close in the log": {[]string{claudeIdle, "❯ /close\n" + typedIdle("/close")}, 1},
	} {
		d, log := answerDesk(t, c.screens...)
		if err := d.SlashCommand(context.Background(), agTarget, "/close"); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		got := typed(t, log)
		want := [][]string{keys}
		for i := 0; i < c.enters; i++ {
			want = append(want, enter)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: typed %q", name, got)
		}
	}
}

// Nothing but the exact words of the list: no /clear, no argument, no other
// case or spacing, no shell escape; nothing is typed.
func TestSlashCommandRefusesAnythingElse(t *testing.T) {
	for _, command := range []string{"/clear", "/close continue", "/close ", " /close", "/CLOSE", "close", "!close", "", "/compact"} {
		d, log := answerDesk(t, claudeIdle, typedIdle(command))
		if err := d.SlashCommand(context.Background(), agTarget, command); err == nil || !strings.Contains(err.Error(), "is not a command Arbor types") {
			t.Errorf("%q: err = %v", command, err)
		}
		if len(typed(t, log)) != 0 {
			t.Errorf("%q: typed %q", command, typed(t, log))
		}
	}
	if SlashCommandAllowed("/clear") || !SlashCommandAllowed("/close") {
		t.Error("the list is not just /close")
	}
	// An ordinary reply is as strict as before: "/close" is refused there.
	d, log := answerDesk(t, claudeIdle, typedIdle("/close"))
	if _, err := d.Reply(context.Background(), agTarget, ProgramClaude, "/close"); err == nil || !strings.Contains(err.Error(), "which the agent would treat as a command") {
		t.Errorf("reply: err = %v", err)
	}
	if len(typed(t, log)) != 0 {
		t.Errorf("reply: typed %q", typed(t, log))
	}
}

// A busy or changed screen before: nothing typed. A screen that is not
// exactly the command on the input line after: no Enter.
func TestSlashCommandChecksTheScreen(t *testing.T) {
	for name, screen := range map[string]string{
		"a permission prompt": claudeBashPrompt,
		"no input line":       "working...\n",
		"working":             claudeIdle + "✻ Working (3s · esc to interrupt)\n",
	} {
		d, log := answerDesk(t, screen)
		if err := d.SlashCommand(context.Background(), agTarget, "/close"); !errors.Is(err, ErrScreenChanged) {
			t.Errorf("%s: err = %v", name, err)
		}
		if len(typed(t, log)) != 0 {
			t.Errorf("%s: typed %q", name, typed(t, log))
		}
	}
	for name, after := range map[string]string{
		"a permission prompt came up": claudeBashPrompt,
		"not on the line":             claudeIdle,
		"more on the line":            typedIdle("hello/close"),
		"working":                     typedIdle("/close") + "✻ Working (3s · esc to interrupt)\n",
	} {
		d, log := answerDesk(t, claudeIdle, after)
		if err := d.SlashCommand(context.Background(), agTarget, "/close"); !errors.Is(err, ErrScreenChanged) {
			t.Errorf("%s: err = %v", name, err)
		}
		for _, c := range typed(t, log) {
			if c[len(c)-1] == "Enter" {
				t.Errorf("%s: Enter was pressed", name)
			}
		}
	}
}

// The command menu highlights something else (/close is no command there,
// say): Enter is not pressed. A menu still open after the completing Enter
// gets no second one.
func TestSlashCommandNeedsCloseHighlightedInTheMenu(t *testing.T) {
	for name, after := range map[string]string{
		"another command highlighted over the box": slashTranscript + "  ❯ /clear    Clear conversation history\n    /close    End-of-session ritual\n" +
			slashRule + "\n❯ /close\n" + slashRule + "\n",
		"a longer name highlighted":           slashTranscript + "  ❯ /close-all  Something else\n" + slashRule + "\n❯ /close\n" + slashRule + "\n",
		"another command first under the box": "\n" + slashRule + "\n❯ /close\n" + slashRule + "\n  /clear     Clear conversation history\n  /close     End-of-session ritual\n",
	} {
		d, log := answerDesk(t, claudeIdle, after)
		if err := d.SlashCommand(context.Background(), agTarget, "/close"); !errors.Is(err, ErrCommandMenu) {
			t.Errorf("%s: err = %v", name, err)
		}
		for _, c := range typed(t, log) {
			if c[len(c)-1] == "Enter" {
				t.Errorf("%s: Enter was pressed", name)
			}
		}
	}
	d, log := answerDesk(t, claudeIdle, slashMenu) // the menu stays
	if err := d.SlashCommand(context.Background(), agTarget, "/close"); !errors.Is(err, ErrScreenChanged) {
		t.Errorf("menu stays: err = %v", err)
	}
	enters := 0
	for _, c := range typed(t, log) {
		if c[len(c)-1] == "Enter" {
			enters++
		}
	}
	if enters != 1 {
		t.Errorf("menu stays: %d Enters", enters)
	}
}

// A context cancelled while the keys land: no Enter.
func TestSlashCommandCancelledBeforeEnter(t *testing.T) {
	d, log := answerDesk(t, claudeIdle, typedIdle("/close"))
	d.EnterDelay = 2 * time.Second
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(200 * time.Millisecond); cancel() }()
	if err := d.SlashCommand(ctx, agTarget, "/close"); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v", err)
	}
	for _, c := range typed(t, log) {
		if c[len(c)-1] == "Enter" {
			t.Error("Enter was pressed after the cancel")
		}
	}
}

// A long reply in a narrow pane: Claude scrolls its box, so only the end of
// the text shows under "↑ N more" (seen live). That end matching the text is
// enough for Enter; another end is not.
func TestReplyIntoAScrolledBox(t *testing.T) {
	text := "You were closed by Arbor. Read your brief (/a/very/long/path/to/the/brief.md) and the team file, and carry on. Your previous conversation is at /Users/x/.claude/projects/some-long-slug/abc.jsonl if you need a detail."
	scrolled := func(end string) string {
		return "\n─── ↑ 3 more ─────────────────────────────────────── repo-81 ─\n" + end + "\n────────────────────────────────────────────────────────────────\n  Sonnet 5.5\n"
	}
	d, log := answerDesk(t, claudeIdle, scrolled("  Your previous conversation is at /Users/x/.claude/projects/some-lo\n  ng-slug/abc.jsonl if you need a detail."))
	if _, err := d.Reply(context.Background(), agTarget, ProgramClaude, text); err != nil {
		t.Fatalf("scrolled: %v", err)
	}
	if got := typed(t, log); len(got) != 2 || got[1][len(got[1])-1] != "Enter" {
		t.Errorf("scrolled: typed %q", got)
	}
	for name, screen := range map[string]string{
		"another end":  scrolled("  something the owner typed long ago, not ours at all"),
		"working":      scrolled("  ng-slug/abc.jsonl if you need a detail.") + "✻ Working (3s · esc to interrupt)\n",
		"no more mark": "\n──────────────────────────────────────── repo-81 ─\n  ng-slug/abc.jsonl if you need a detail.\n────────────────────────────────────────\n",
	} {
		d, log := answerDesk(t, claudeIdle, screen)
		if _, err := d.Reply(context.Background(), agTarget, ProgramClaude, text); !errors.Is(err, ErrScreenChanged) {
			t.Errorf("%s: err = %v", name, err)
		}
		for _, c := range typed(t, log) {
			if c[len(c)-1] == "Enter" {
				t.Errorf("%s: Enter was pressed", name)
			}
		}
	}
}

func TestCodexTrustRefusalDoesNotNameClaude(t *testing.T) {
	screen := "  You are running Codex in /tmp/x\n  Do you trust the contents of this directory?\n› 1. Yes, continue\n  2. No, quit\n  Press enter to continue\n"
	p := ParsePrompt(screen)
	if p.Kind != PromptRefused || strings.Contains(p.Refusal, "Claude") || !strings.Contains(p.Refusal, "Codex") || len(p.Refusal) > 70 {
		t.Errorf("refusal = %q", p.Refusal)
	}
}
