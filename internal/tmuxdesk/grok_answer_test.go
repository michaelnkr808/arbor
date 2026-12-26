package tmuxdesk

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
)

var grokTarget = Target{PaneID: "%7", Session: "ag"}

var grokAnswerable = map[string][]Option{
	"approval-command-captured-130x42":         grokCommandRows("touch approval-test.txt"),
	"approval-command-captured-100x30":         grokCommandRows("touch approval-test.txt"),
	"approval-command-captured-80x24":          grokCommandRows("touch approval-test.txt"),
	"approval-command-widened-captured-130x42": grokCommandRows("touch"),
	"approval-edit-captured-130x42": {
		{2, "Yes, allow edits in proj/ and memory for this session"}, {3, "Yes"}, {4, "No, reject (type to add feedback)"},
	},
}

func grokCommandRows(allow string) []Option {
	return []Option{{1, "Always allow: " + allow}, {3, "Yes, proceed"}, {4, "No, reject (type to add feedback)"}, {5, "Never allow: touch approval-test.txt"}}
}

var grokRefused = map[string]string{
	"approval-command-captured-45x24":                    RefusalGrokCut,
	"approval-edit-captured-80x24":                       RefusalGrokCut,
	"approval-long-command-composed-from-source":         RefusalGrokCut,
	"approval-focus-scrollback-captured-130x42":          RefusalGrokKeys,
	"approval-focus-scrollback-captured-80x24":           RefusalGrokKeys,
	"approval-focus-scrollback-selected-captured-130x42": RefusalGrokKeys,
	"approval-command-parked-composed-from-source":       RefusalGrokKeys,
	"approval-feedback-typed-composed-from-source":       RefusalGrokKeys,
}

func grokAnswerDesk(t *testing.T, screens ...string) (*Desk, string) {
	t.Helper()
	d, log := answerDesk(t, screens...)
	t.Setenv("FAKE_TMUX_PANEINFO", "ag\tgrok\t100\tgrok")
	return d, log
}

func grokPromptOf(screen string) Prompt {
	p := ParsePromptFor(programs.ByID(programs.IDGrok).Program, screen)
	p.PaneID = "%7"
	return p
}

func TestEveryNumberOnACapturedGrokCardIsPressedOnce(t *testing.T) {
	for name, options := range grokAnswerable {
		screen := grokScreen(t, name)
		p := grokPromptOf(screen)
		if p.Kind != PromptGrokApproval || !p.Answerable() || !slices.Equal(p.Options, options) {
			t.Errorf("%s: read %+v", name, p)
			continue
		}
		for n := 1; n <= 9; n++ {
			d, log := grokAnswerDesk(t, screen)
			label, err := d.AnswerChoice(context.Background(), grokTarget, p, n)
			got := typed(t, log)
			if p.Label(n) == "" {
				if err == nil || len(got) != 0 {
					t.Errorf("%s: %d is not on the card: %v, typed %q", name, n, err, got)
				}
				continue
			}
			if err != nil || !strings.HasPrefix(label, strconv.Itoa(n)+" ") {
				t.Errorf("%s: %d: label %q, %v", name, n, label, err)
			}
			if len(got) != 1 || !reflect.DeepEqual(got[0], []string{"send-keys", "-t", "%7", "-l", "--", strconv.Itoa(n)}) {
				t.Errorf("%s: %d: typed %q", name, n, got)
			}
		}
	}
}

func TestAGrokCardThatIsCutOrHasNoKeysTakesNoDigit(t *testing.T) {
	for name, why := range grokRefused {
		screen := grokScreen(t, name)
		p := grokPromptOf(screen)
		if p.Kind != PromptRefused || p.Refusal != why || p.Answerable() || len(p.Options) != 0 {
			t.Errorf("%s: read %+v", name, p)
		}
		whole := grokPromptOf(grokScreen(t, "approval-command-captured-130x42"))
		d, log := grokAnswerDesk(t, screen)
		if _, err := d.AnswerChoice(context.Background(), grokTarget, whole, 3); !errors.Is(err, ErrScreenChanged) || len(typed(t, log)) != 0 {
			t.Errorf("%s: %v, typed %q", name, err, typed(t, log))
		}
	}
}

func TestAGrokCardChangedToOneThatIsNotWholeTakesNoDigit(t *testing.T) {
	captured := grokScreen(t, "approval-command-captured-130x42")
	edit := grokScreen(t, "approval-edit-captured-130x42")
	for name, c := range map[string]struct{ screen, old, next, why string }{
		"a command with an ellipsis": {captured, "│ touch approval-test.txt", "│ touch approval-te …", RefusalGrokCut},
		"a folded command":           {captured, "│ touch approval-test.txt", "│ touch approval-test.txt\n  ┃  ... Ctrl-F to expand", RefusalGrokCut},
		"a fold only in the footer":  {captured, "Ctrl+c:cancel", "Ctrl+f:expand", RefusalGrokCut},
		"a choice with an ellipsis":  {captured, "Never allow: touch approval-test.txt", "Never allow: touch approval…", RefusalGrokCut},
		"a file cut with no mark":    {edit, "notes.txt?", "notes.t", RefusalGrokCut},
		"an edit row cut":            {edit, "for this session", "for thi", RefusalGrokCut},
		"rows below the pane":        {captured, "  ┃  5 (○) Never allow: touch approval-test.txt\n  ┃    (○) Yes, and don't ask again for anything (always-approve mode)\n", "", RefusalGrokCut},
		"the pattern editor":         {captured, "1/5:select  │  Tab:next option", "Enter:save  │  Esc:cancel", RefusalGrokKeys},
		"the stop panel's keys":      {captured, "1/5:select  │  Tab:next option", "1/4:select  │  Tab:next choice", RefusalGrokKeys},
		"feedback left on the row":   {captured, "No, reject (type to add feedback)", "❯ use another name", RefusalGrokKeys},
	} {
		screen := strings.ReplaceAll(c.screen, c.old, c.next)
		if screen == c.screen {
			t.Fatalf("%s: nothing changed", name)
		}
		if p := grokPromptOf(screen); p.Kind != PromptRefused || p.Refusal != c.why {
			t.Errorf("%s: read %+v", name, p)
		}
		d, log := grokAnswerDesk(t, screen)
		if _, err := d.AnswerChoice(context.Background(), grokTarget, grokPromptOf(c.screen), 3); !errors.Is(err, ErrScreenChanged) || len(typed(t, log)) != 0 {
			t.Errorf("%s: %v, typed %q", name, err, typed(t, log))
		}
	}
}

func TestOnlyTheVeryGrokCardThatWasChosenFromTakesTheDigit(t *testing.T) {
	screen := grokScreen(t, "approval-command-captured-130x42")
	want := grokPromptOf(screen)
	for name, now := range map[string]string{
		"another command, the same choices": strings.Replace(screen, "│ touch approval-test.txt", "│ touch approval-test.txt && rm -r proj", 1),
		"another title, the same choices":   strings.Replace(screen, "›  Create approval-test.txt empty file", "›  Remove everything", 1),
		"a wider rule on a choice":          grokScreen(t, "approval-command-widened-captured-130x42"),
		"an edit":                           grokScreen(t, "approval-edit-captured-130x42"),
		"the trust question":                grokScreen(t, "trust-question"),
		"a card that is gone":               grokScreen(t, "turn-finished"),
		"an empty box":                      grokScreen(t, "idle-empty"),
	} {
		if now == screen {
			t.Fatalf("%s: nothing changed", name)
		}
		d, log := grokAnswerDesk(t, now)
		if _, err := d.AnswerChoice(context.Background(), grokTarget, want, 3); !errors.Is(err, ErrScreenChanged) {
			t.Errorf("%s: %v", name, err)
		}
		if got := typed(t, log); len(got) != 0 {
			t.Errorf("%s: typed %q", name, got)
		}
	}
	moved := strings.NewReplacer("3 (●)", "3 (○)", "4 (○)", "4 (●)", "13s", "14s").Replace(screen)
	d, log := grokAnswerDesk(t, moved)
	if _, err := d.AnswerChoice(context.Background(), grokTarget, want, 3); err != nil || len(typed(t, log)) != 1 {
		t.Errorf("only the mark and the clock moved: %v, typed %q", err, typed(t, log))
	}
}

func TestAGrokDigitGoesOnlyIntoTheCardsOwnPaneWhileItRunsGrok(t *testing.T) {
	screen := grokScreen(t, "approval-command-captured-130x42")
	want := grokPromptOf(screen)
	for _, info := range []string{"ag\tzsh\t100\tgrok", "ag\tclaude\t100\tclaude", "ag\tcodex\t100\tcodex", "ag\tmuse\t100\tmuse", "other\tgrok\t100\tgrok"} {
		d, log := grokAnswerDesk(t, screen)
		t.Setenv("FAKE_TMUX_PANEINFO", info)
		if _, err := d.AnswerChoice(context.Background(), grokTarget, want, 3); !errors.Is(err, ErrNotAgent) || len(typed(t, log)) != 0 {
			t.Errorf("%q: %v, typed %q", info, err, typed(t, log))
		}
	}
	d, log := grokAnswerDesk(t, screen)
	if _, err := d.AnswerChoice(context.Background(), Target{PaneID: "%8", Session: "ag"}, want, 3); !errors.Is(err, ErrScreenChanged) || len(typed(t, log)) != 0 {
		t.Errorf("another pane: %v, typed %q", err, typed(t, log))
	}
	t.Setenv("FAKE_TMUX_GONE", "1")
	if _, err := d.AnswerChoice(context.Background(), grokTarget, want, 3); !errors.Is(err, ErrNotAgent) || len(typed(t, log)) != 0 {
		t.Errorf("a pane that is gone: %v, typed %q", err, typed(t, log))
	}
}

func TestTheGrokTrustQuestionIsNoCardToAnswer(t *testing.T) {
	if p := grokPromptOf(grokScreen(t, "trust-question")); p.Answerable() || len(p.Options) != 0 {
		t.Errorf("read %+v", p)
	}
	for _, name := range []string{"idle-empty", "idle-draft", "turn-finished", "turn-waiting", "working-shell-command", "slash-menu"} {
		if p := grokPromptOf(grokScreen(t, name)); p.Kind != PromptNone {
			t.Errorf("%s: read %+v", name, p)
		}
	}
}

func TestTheGrokRowThatStopsAskingShowsItsWholeWords(t *testing.T) {
	const always = "Yes, and don't ask again for anything (always-approve mode)"
	older := grokPromptOf(grokScreen(t, "approval-command-older-order-composed-from-source"))
	if older.Label(1) != always || older.ShortLabel(1) != "1 Yes, and don't ask again" {
		t.Errorf("numbered: %q, %q", older.Label(1), older.ShortLabel(1))
	}
	for name := range grokAnswerable {
		for _, o := range grokPromptOf(grokScreen(t, name)).Options {
			if o.Label == always {
				t.Errorf("%s: %d is offered for a row with no number", name, o.Number)
			}
		}
	}
}

func TestAGrokPromptSaysWhatItIsAboutAndLogsNoCommand(t *testing.T) {
	p := grokPromptOf(grokScreen(t, "approval-command-captured-130x42"))
	if got := strings.Join(p.Above(), "|"); got != "Create approval-test.txt empty file|touch approval-test.txt|A permission rule asks before this action.|← widen scope · e edit pattern" {
		t.Errorf("above %q", got)
	}
	for n, want := range map[int]string{1: "1 Always allow", 3: "3 Yes, proceed", 4: "4 No, reject", 5: "5 Never allow"} {
		if got := p.ShortLabel(n); got != want {
			t.Errorf("%d: %q", n, got)
		}
	}
	if PromptGrokApproval.program().ID != programs.IDGrok {
		t.Errorf("program %q", PromptGrokApproval.program().ID)
	}
}

func TestADigitTheGuardKeepsRefusingNeverReachesGrok(t *testing.T) {
	screen := grokScreen(t, "approval-command-captured-130x42")
	d, log := grokAnswerDesk(t, screen)
	bin, err := filepath.Abs("testdata/fake-tmux-refuse-digit.sh")
	if err != nil {
		t.Fatal(err)
	}
	d.TmuxBin = bin
	if label, err := d.AnswerChoice(context.Background(), grokTarget, grokPromptOf(screen), 3); !errors.Is(err, ErrScreenChanged) || label != "" {
		t.Errorf("label %q, %v", label, err)
	}
	if got := typed(t, log); len(got) != 0 {
		t.Errorf("typed %q", got)
	}
}

func grokPane(t *testing.T, screen, size string, tick time.Duration) (*Desk, Target, func() string) {
	t.Helper()
	d, run := privateDesk(t)
	d.Timeout = 10 * time.Second
	bin := filepath.Join(t.TempDir(), "grok")
	if out, err := exec.Command("go", "build", "-o", bin, "./testdata/fakegrok").CombinedOutput(); err != nil {
		t.Fatalf("building the stand-in: %v %s", err, out)
	}
	shown, err := filepath.Abs(filepath.Join("testdata", "grok", screen+".txt"))
	if err != nil {
		t.Fatal(err)
	}
	cols, rows, _ := strings.Cut(size, "x")
	log := filepath.Join(t.TempDir(), "keys.log")
	pane := strings.TrimSpace(run("new-session", "-d", "-s", "kid", "-x", cols, "-y", rows, "-P", "-F", "#{pane_id}", bin, shown, log, tick.String()))
	for deadline := time.Now().Add(15 * time.Second); !strings.Contains(run("capture-pane", "-p", "-t", pane), "Tab:next option"); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the stand-in did not start")
		}
	}
	return d, Target{PaneID: pane, Session: "kid"}, func() string {
		data, _ := os.ReadFile(log)
		return string(data)
	}
}

func TestADigitReachesARunningGrokPaneExactlyOnce(t *testing.T) {
	for _, c := range []struct {
		screen, size string
		tick         time.Duration
	}{
		{"approval-command-captured-130x42", "130x42", time.Hour},
		{"approval-command-captured-80x24", "80x24", 60 * time.Millisecond},
		{"approval-edit-captured-130x42", "130x42", 60 * time.Millisecond},
	} {
		d, target, keys := grokPane(t, c.screen, c.size, c.tick)
		ctx := context.Background()
		screen, err := d.CapturePaneByID(ctx, target.PaneID, answerLines)
		if err != nil {
			t.Fatal(err)
		}
		p := ParsePromptFor(programs.ByID(programs.IDGrok).Program, screen)
		p.PaneID = target.PaneID
		if label, err := d.AnswerChoice(ctx, target, p, 3); err != nil || !strings.HasPrefix(label, "3 Yes") {
			t.Fatalf("%s: %q, %v", c.screen, label, err)
		}
		for deadline := time.Now().Add(5 * time.Second); keys() == "" && time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		}
		time.Sleep(200 * time.Millisecond)
		if got := keys(); got != "\"3\"\n" {
			t.Errorf("%s: keys %q", c.screen, got)
		}
	}
}
