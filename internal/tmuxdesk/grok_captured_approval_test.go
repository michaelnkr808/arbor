package tmuxdesk

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

var grokCapturedCards = []string{
	"approval-command-captured-130x42", "approval-command-captured-100x30", "approval-command-captured-80x24", "approval-command-captured-45x24",
	"approval-command-widened-captured-130x42", "approval-edit-captured-130x42", "approval-edit-captured-80x24",
	"approval-focus-scrollback-captured-130x42", "approval-focus-scrollback-captured-80x24", "approval-focus-scrollback-selected-captured-130x42",
}

func TestEveryCapturedGrokCardIsReadWithItsOwnNumbers(t *testing.T) {
	const (
		asks   = "Grok Build asks for your permission: Create approval-test.txt empty file touch approval-test.txt A permission rule asks before this action."
		about  = "Create approval-test.txt empty file\ntouch approval-test.txt\nA permission rule asks before this action."
		always = "Yes, and don't ask again for anything (always-approve mode)"
		reject = "4. No, reject (type to add feedback)"
	)
	command := []string{"1. Always allow: touch approval-test.txt", "3. Yes, proceed", reject, "5. Never allow: touch approval-test.txt", always}
	widened := slices.Clone(command)
	widened[0] = "1. Always allow: touch"
	fourth := strings.NewReplacer("approval-test.txt", "fourth.txt")
	var scrollback []string
	for _, choice := range command {
		scrollback = append(scrollback, fourth.Replace(choice))
	}
	edit := []string{"2. Yes, allow edits in proj/ and memory for this session", "3. Yes", reject, always}
	for name, c := range map[string]struct {
		asks, about string
		choices     []string
	}{
		"approval-command-captured-130x42":         {asks, about, command},
		"approval-command-captured-100x30":         {asks, about, command},
		"approval-command-captured-80x24":          {asks, about, command},
		"approval-command-widened-captured-130x42": {asks, about, widened},
		"approval-command-captured-45x24": {strings.Replace(asks, "empty file", "empty f…", 1), "",
			[]string{"1. Always allow: touch approval…", "3. Yes, proceed", "4. No, reject (type to add feedba", "5. Never allow: touch approval-…", always}},
		"approval-focus-scrollback-captured-130x42":          {fourth.Replace(asks), fourth.Replace(about), scrollback},
		"approval-focus-scrollback-captured-80x24":           {fourth.Replace(asks), fourth.Replace(about), scrollback},
		"approval-focus-scrollback-selected-captured-130x42": {fourth.Replace(asks), fourth.Replace(about), scrollback},
		"approval-edit-captured-130x42": {"Allow Edit to /p/work/proj/notes.txt? A permission rule asks before this action.",
			"Allow Edit to /p/work/proj/notes.txt?\nA permission rule asks before this action.", edit},
		"approval-edit-captured-80x24": {"Allow Edit to /p/work/pr…/notes.txt? A permission rule asks before this action.", "", edit},
	} {
		screen := grokScreen(t, name)
		a, ok := readGrokApproval(grokLines(screen))
		if !ok || !slices.Equal(a.choices, c.choices) {
			t.Errorf("%s: read %v, choices %q", name, ok, a.choices)
		}
		if got := GrokAsking(screen); got != c.asks {
			t.Errorf("%s: asks %q", name, got)
		}
		want := Question{}
		if c.about != "" {
			want = Question{About: c.about, Choices: strings.Join(c.choices, "\n")}
		}
		if got := GrokAsked(screen); got != want {
			t.Errorf("%s:\n got %q\nwant %q", name, got, want)
		}
	}
}

func TestACapturedGrokCardHoldsEverythingBack(t *testing.T) {
	for _, name := range grokCapturedCards {
		screen := grokScreen(t, name)
		if got, _ := GrokReadiness(screen); got != NotReadyAsking {
			t.Errorf("%s: readiness %v", name, got)
		}
		if got := GrokNotIdle(screen); got != GrokAsksWhy {
			t.Errorf("%s: not idle: %q", name, got)
		}
		if got := grokQuitReady(screen); got != HeldByQuestion {
			t.Errorf("%s: quit: %q", name, got)
		}
		if got := GrokHoldsBack(screen); got != HeldByQuestion {
			t.Errorf("%s: holds back: %q", name, got)
		}
	}
}

func TestAGrokCardOverAComposedFooterAsksWhateverItsFirstKeyIs(t *testing.T) {
	captured := grokScreen(t, "approval-focus-scrollback-captured-80x24")
	at := strings.LastIndex(captured, "\n") + 1
	for footer, asks := range map[string]bool{
		"  y:copy  │  Tab:permission  │  Ctrl+c:cancel": true,
		"  ←:scope  │  Tab:permission":                  true,
		"  ?:help":                                      true,
		"  a word  │  Tab:permission":                   true,
		"     y:copy  │  Tab:permission":                false,
		"  a word  │  another":                          false,
	} {
		if got := GrokNotIdle(captured[:at]+footer) == GrokAsksWhy; got != asks {
			t.Errorf("%q: asks %v", footer, got)
		}
	}
}

func TestAChoiceGrokCutWithNoMarkIsNotShownAsWhole(t *testing.T) {
	screen := grokScreen(t, "approval-command-captured-80x24")
	cut := strings.Replace(screen, "(type to add feedback)", "(type to add feedba", 1)
	if got := GrokAsked(cut); got.Read() || GrokNotIdle(cut) != GrokAsksWhy {
		t.Errorf("a cut choice: %q, %q", got, GrokNotIdle(cut))
	}
}

func TestAGrokCardWithARowArborCannotPlaceStillAsksButIsNotShownAsWhole(t *testing.T) {
	screen := strings.Replace(grokScreen(t, "approval-command-captured-80x24"), "  4 (○) No, reject", "  something else\n  ┃  4 (○) No, reject", 1)
	if got := GrokAsked(screen); got.Read() || GrokNotIdle(screen) != GrokAsksWhy {
		t.Errorf("got %q, %q", got, GrokNotIdle(screen))
	}
}

func TestACapturedGrokCardCountsOnlyWhereGrokDrawsIt(t *testing.T) {
	idle := grokScreen(t, "idle-empty")
	box := strings.LastIndex(idle, "  ╭")
	for _, name := range grokCapturedCards {
		screen := grokScreen(t, name)
		lines := strings.Split(screen, "\n")
		first := slices.IndexFunc(lines, func(l string) bool { return strings.HasPrefix(l, "  ┃") })
		end := first
		for strings.HasPrefix(lines[end], "  ┃") {
			end++
		}
		card := strings.Join(lines[first:end], "\n") + "\n"
		if got := GrokNotIdle(idle[:box] + card + idle[box:]); got != "" {
			t.Errorf("%s: a card above an empty box: %q", name, got)
		}
		for what, changed := range map[string]string{
			"quoted in an answer":    strings.ReplaceAll(screen, "\n  ┃", "\n     ┃"),
			"in scrollback":          screen + "\n     Worked for 6.3s\n     Done.\n",
			"numbers that go back":   strings.Replace(screen, "  4 (○)", "  2 (○)", 1),
			"a number twice":         strings.Replace(screen, "  4 (○)", "  3 (○)", 1),
			"no choice that rejects": strings.Replace(screen, "No, reject", "Keep going", 1),
		} {
			if changed == screen {
				t.Fatalf("%s: %s changed nothing", name, what)
			}
			if got := GrokNotIdle(changed); got == GrokAsksWhy {
				t.Errorf("%s: %s: read as an approval prompt", name, what)
			}
			if got, _ := GrokReadiness(changed); got == Ready {
				t.Errorf("%s: %s: a message would be typed", name, what)
			}
		}
	}
}

func TestNothingIsTypedIntoACapturedGrokCard(t *testing.T) {
	for _, name := range []string{"approval-command-captured-130x42", "approval-edit-captured-130x42"} {
		r := newGrokScreenRig(t, name)
		ctx := context.Background()
		if _, err := r.d.Reply(ctx, Target{PaneID: r.pane, Session: "kid"}, programs.ByID(programs.IDGrok).Program, "go on"); err == nil {
			t.Errorf("%s: a reply went into the card", name)
		}
		try := r.d.tryQuit(ctx, "kid", r.pane, r.pid, programs.ByID(programs.IDGrok).Quit())
		if try.Entered || try.Why != "Arbor did not type /exit: it is asking a question" {
			t.Errorf("%s: quit %+v", name, try)
		}
		if got := r.entered(); got != "" {
			t.Errorf("%s: keys reached the card: %q", name, got)
		}
	}
}
