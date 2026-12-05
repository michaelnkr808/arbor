package tmuxdesk

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

// codeModeAsk is the bottom of a real Claude Code pane that opens on the
// one-time Code Mode question (captured from a live session). The cursor is
// on the first choice.
const codeModeAsk = `
────────────────────────────────────────────────────────────────────────────────
  Code Mode (experimental)

  In Code Mode, Claude works by writing and running JavaScript that calls its
  tools, instead of calling them one at a time.

  This is an early experiment. It can behave differently from normal Claude
  Code, and it may change or be removed in any release.

  A session that you start in Code Mode can be resumed only with Code Mode on.
  If you turn Code Mode off, turn it on again to resume the session. Where
  Code Mode isn't available, the session can't be resumed: cloud sessions and
  the Claude apps can't continue it, and older versions of Claude Code may
  open it but not work properly in it.

  Sessions start in the same permission mode as without Code Mode, which can
  be auto mode where it's available. In auto mode, the safety check reads each
  piece of JavaScript once, before it runs. It doesn't check each tool call
  that the code then makes, so it can't see values that the code works out as
  it runs.

  ❯ No, start without it
    Yes, turn on Code Mode

  Tell us how it goes with /feedback

  Enter to confirm · Esc to start without it
`

// codeModeAskOn is the same screen with the cursor moved to the second choice.
var codeModeAskOn = strings.Replace(strings.Replace(codeModeAsk,
	"  ❯ No, start without it\n    Yes, turn on Code Mode", "    No, start without it\n  ❯ Yes, turn on Code Mode", 1), "", "", 1)

func TestCodeModeQuestionIsRecognisedFromTheRealScreen(t *testing.T) {
	for name, screen := range map[string]string{"cursor on 1": codeModeAsk, "cursor on 2": codeModeAskOn} {
		p := ParsePrompt(screen)
		if p.Kind != PromptClaudeStartup || !p.Answerable() {
			t.Fatalf("%s: %+v", name, p)
		}
		if p.Label(1) != "start without Code Mode" || p.Label(2) != "turn on Code Mode" || len(p.Options) != 2 {
			t.Errorf("%s: options %+v", name, p.Options)
		}
		if got := p.ShortLabel(2); got != "2 turn on Code Mode" {
			t.Errorf("%s: ShortLabel(2) = %q", name, got)
		}
	}
	// A short pane has scrolled the explanation off; the question is still it.
	short := codeModeAsk[strings.Index(codeModeAsk, "  ❯ No"):]
	if p := ParsePrompt(short); p.Kind != PromptClaudeStartup {
		t.Errorf("short pane: %+v", p)
	}
	// Moving the cursor does not change the prompt, so a choice made on one
	// look is still valid on the next.
	if a, b := ParsePrompt(codeModeAsk), ParsePrompt(codeModeAskOn); a.Block != b.Block {
		t.Errorf("block changes with the cursor:\n%q\n%q", a.Block, b.Block)
	}
}

func TestCodeModeLookalikesAreNotThePrompt(t *testing.T) {
	cases := map[string]string{
		"no footer":     strings.Replace(codeModeAsk, "Enter to confirm · Esc to start without it", "", 1),
		"no feedback":   strings.Replace(codeModeAsk, "Tell us how it goes with /feedback", "Something else", 1),
		"choices swap":  strings.Replace(strings.Replace(codeModeAsk, "No, start without it", "XX", 1), "Yes, turn on Code Mode", "No, start without it", 1),
		"scrolled away": codeModeAsk + "\n❯ \n",
		"two cursors":   strings.Replace(codeModeAsk, "    Yes, turn on Code Mode", "  ❯ Yes, turn on Code Mode", 1),
		"model text":    "I would say: No, start without it, or Yes, turn on Code Mode.\n",
	}
	for name, screen := range cases {
		if p := ParsePrompt(screen); p.Kind == PromptClaudeStartup || p.Answerable() {
			t.Errorf("%s: %+v", name, p)
		}
	}
	// The answer never goes to a typed reply.
	if ok, why := ReplyReady(codeModeAsk, ProgramClaude); ok || why == "" {
		t.Errorf("ReplyReady on the question = %v %q", ok, why)
	}
}

func TestCodeModeAnswerMovesTheCursorThenPressesEnter(t *testing.T) {
	// Cursor starts on 1. Choosing 2: one Down, a look at the screen, then Enter.
	d, log := answerDesk(t, codeModeAsk, codeModeAskOn)
	label, err := d.AnswerChoice(context.Background(), agTarget, promptOf(codeModeAsk), 2)
	if err != nil || label != "2 turn on Code Mode" {
		t.Fatalf("label %q, err %v", label, err)
	}
	want := [][]string{{"send-keys", "-t", "%7", "Down"}, {"send-keys", "-t", "%7", "Enter"}}
	if got := typed(t, log); !reflect.DeepEqual(got, want) {
		t.Errorf("typed %q, want %q", got, want)
	}
	// Choosing 1 with the cursor already on 1: just Enter.
	d, log = answerDesk(t, codeModeAsk, codeModeAsk)
	if label, err = d.AnswerChoice(context.Background(), agTarget, promptOf(codeModeAsk), 1); err != nil || label != "1 start without Code Mode" {
		t.Fatalf("label %q, err %v", label, err)
	}
	if got := typed(t, log); !reflect.DeepEqual(got, [][]string{{"send-keys", "-t", "%7", "Enter"}}) {
		t.Errorf("typed %q", got)
	}
}

// An older drawing of the question left above the live one (scrollback, or a
// redraw in a short pane) is not what is read: the live one at the bottom is.
func TestCodeModeQuestionTakesTheLiveDrawingAtTheBottom(t *testing.T) {
	both := codeModeAsk + "\n" + codeModeAskOn
	p := ParsePrompt(both)
	if p.Kind != PromptClaudeStartup || startupCursor(cleanLines(both)) != 2 {
		t.Errorf("cursor = %d, prompt %+v", startupCursor(cleanLines(both)), p)
	}
	if p.Block != ParsePrompt(codeModeAsk).Block {
		t.Errorf("block differs from the single drawing")
	}
}

func TestCodeModeAnswerStopsWhenTheScreenIsNotWhatWasChosenFrom(t *testing.T) {
	want := promptOf(codeModeAsk)
	// The question is gone before anything is pressed.
	d, log := answerDesk(t, claudeIdle)
	if _, err := d.AnswerChoice(context.Background(), agTarget, want, 2); !errors.Is(err, ErrScreenChanged) || len(typed(t, log)) != 0 {
		t.Errorf("gone: err %v typed %q", err, typed(t, log))
	}
	// The cursor did not land on the chosen line: Enter is not pressed.
	d, log = answerDesk(t, codeModeAsk, codeModeAsk)
	if _, err := d.AnswerChoice(context.Background(), agTarget, want, 2); !errors.Is(err, ErrScreenChanged) {
		t.Errorf("cursor stuck: err %v", err)
	}
	for _, k := range typed(t, log) {
		if k[len(k)-1] == "Enter" {
			t.Errorf("Enter was pressed: %q", typed(t, log))
		}
	}
	// A different pane than the prompt was read from.
	other := want
	other.PaneID = "%9"
	d, log = answerDesk(t, codeModeAsk)
	if _, err := d.AnswerChoice(context.Background(), agTarget, other, 1); !errors.Is(err, ErrScreenChanged) || len(typed(t, log)) != 0 {
		t.Errorf("other pane: err %v typed %q", err, typed(t, log))
	}
}
