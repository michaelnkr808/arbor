package tmuxdesk

import (
	"context"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

const idleScreen = "  gpt-6-luna low · ~/work\n\n› Ask Codex to do anything\n\n  ? for shortcuts\n"
const updateScreen = "✨ Update available! 0.166 -> 0.170\n\n› 1. Update now\n  2. Skip\n\nPress enter to continue\n"

func TestCleanSendText(t *testing.T) {
	long := strings.Repeat("ab ", 5000)
	cases := []struct{ name, in, want string }{
		{"plain", "You are the lead.", "You are the lead."},
		{"newlines become spaces", "line one\nline two\r\n\nline three", "line one line two line three"},
		{"escape and bell dropped", "a\x1b[31mb\x07c", "a[31mbc"},
		{"tabs and runs squeezed", "  a\t\tb   c  ", "a b c"},
		{"empty", "\n\x1b\n", ""},
		{"bidi override and zero-width dropped", "a\u202eb\u200bc\ufeffd\u2066e", "abcde"},
		{"line and paragraph separators become spaces", "a b c", "a b c"},
		{"unicode kept", "naïve › ok", "naïve › ok"},
	}
	for _, c := range cases {
		if got := CleanSendText(c.in); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
	got, cut := CleanSendTextCut(long)
	if len(got) > MaxSendBytes || !cut {
		t.Errorf("long text kept %d bytes (cut %v), want at most %d and cut", len(got), cut, MaxSendBytes)
	}
	// Multi-byte characters: the cap is in bytes and never splits one.
	got, cut = CleanSendTextCut(strings.Repeat("é", MaxSendBytes))
	if len(got) > MaxSendBytes || !cut || !utf8.ValidString(got) {
		t.Errorf("multi-byte text kept %d bytes (cut %v, valid %v)", len(got), cut, utf8.ValidString(got))
	}
	if _, cut := CleanSendTextCut("short"); cut {
		t.Error("short text reported as cut")
	}
}

// A text that ends in ";" is sent as "\;" or tmux would read it as a command end.
func TestSendTextEscapesATrailingSemicolon(t *testing.T) {
	d, log := fakeDesk(t, false)
	d.EnterDelay = 0
	if err := d.SendText(context.Background(), "%7", "run a; b;"); err != nil {
		t.Fatal(err)
	}
	if got, want := calls(t, log)[0], []string{"send-keys", "-t", "%7", "-l", "--", `run a; b\;`}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestComposerVisible(t *testing.T) {
	cases := []struct {
		name, screen string
		want         bool
	}{
		{"idle composer", idleScreen, true},
		{"update screen", updateScreen, false},
		{"trust screen", "Do you trust the files in this folder?\n› 1. Yes, continue\n  2. No\n", false},
		{"menu choice only", "Which one?\n› 1. Yes\n  2. No\n", false},
		{"skipped update banner above the input line", "╭──────────╮\n│ ✨ Update available! 0.166.0 -> 0.167.0 │\n╰──────────╯\n\n  >_ OpenAI Codex\n\n› Ask Codex to do anything\n\n  ? for shortcuts\n", true},
		{"the real update menu", "  Update available · 0.166.0 → 0.167.0\n\n› 1. Update now (runs `npm install -g @openai/codex`)\n  2. Skip\n  3. Skip until next version\n\n  enter continue · esc skip\n", false},
		{"blank start", "\n\n", false},
		{"working, no composer", "• Working (3s • esc to interrupt)\n", false},
	}
	for _, c := range cases {
		if got := ComposerVisible(c.screen); got != c.want {
			t.Errorf("%s: ComposerVisible = %v, want %v", c.name, got, c.want)
		}
	}
}

// codexDesk is a fake desk with one Codex pane, %7 in session "cx".
func codexDesk(t *testing.T, screen string) (*Desk, string) {
	t.Helper()
	d, log := fakeDesk(t, false)
	d.SettleDelay, d.PollEvery, d.EnterDelay = 0, 5*time.Millisecond, 0
	t.Setenv("FAKE_TMUX_PANES", writeFile(t, pane("cx", "%7", "codex", "/w", "1", "codex")))
	t.Setenv("FAKE_TMUX_CAPTURE", writeFile(t, screen))
	t.Setenv("FAKE_TMUX_PANEINFO", "cx\tcodex\t100\tcodex")
	return d, log
}

func TestSendFirstMessageDropsHiddenCharsKeepsNewlinesAsSpaces(t *testing.T) {
	d, log := codexDesk(t, idleScreen)
	if err := d.SendFirstMessage(context.Background(), "cx", "Be\u202e the\u200b lead.\nNext\r\nline\u2028two\u2029three", time.Second); err != nil {
		t.Fatal(err)
	}
	cs := calls(t, log)
	want := []string{"send-keys", "-t", "%7", "-l", "--", "Be the lead. Next line two three"}
	if got := cs[len(cs)-2]; !reflect.DeepEqual(got, want) {
		t.Errorf("typed call = %q, want %q", got, want)
	}
}

func TestSendFirstMessageRefusesOwnPane(t *testing.T) {
	d, log := codexDesk(t, idleScreen)
	d.Getenv = func(name string) string {
		if name == "TMUX_PANE" {
			return "%7"
		}
		return ""
	}
	if err := d.SendFirstMessage(context.Background(), "cx", "hi", time.Second); err == nil {
		t.Error("typed the first message into Arbor's own pane")
	}
	for _, c := range calls(t, log) {
		if c[0] == "send-keys" {
			t.Errorf("typed into Arbor's own pane: %q", c)
		}
	}
}

func TestSendTextArgs(t *testing.T) {
	d, log := fakeDesk(t, false)
	d.EnterDelay = 0
	if err := d.SendText(context.Background(), "%7", "-x hello\nEnter"); err != nil {
		t.Fatal(err)
	}
	want := [][]string{
		{"send-keys", "-t", "%7", "-l", "--", "-x hello Enter"},
		{"send-keys", "-t", "%7", "Enter"},
	}
	if got := calls(t, log); !reflect.DeepEqual(got, want) {
		t.Errorf("got %q\nwant %q", got, want)
	}
}

func TestSendTextRefusals(t *testing.T) {
	d, log := fakeDesk(t, false)
	for _, id := range []string{"", "-t", "=s:", "s1", "%1\n"} {
		if err := d.SendText(context.Background(), id, "hi"); err == nil {
			t.Errorf("SendText into %q should fail", id)
		}
	}
	if err := d.SendText(context.Background(), "%1", "\x1b\n"); err == nil {
		t.Error("text that is empty after cleaning should not be sent")
	}
	if c := calls(t, log); len(c) != 0 {
		t.Errorf("tmux was called: %q", c)
	}
}

// The composer is on screen: the text is typed into the codex pane.
func TestSendFirstMessageSentWhenComposerShows(t *testing.T) {
	d, log := codexDesk(t, idleScreen)
	if err := d.SendFirstMessage(context.Background(), "cx", "Be the lead.", time.Second); err != nil {
		t.Fatal(err)
	}
	cs := calls(t, log)
	if len(cs) < 4 {
		t.Fatalf("calls = %q", cs)
	}
	if got, want := cs[len(cs)-2], []string{"send-keys", "-t", "%7", "-l", "--", "Be the lead."}; !reflect.DeepEqual(got, want) {
		t.Errorf("typed call = %q, want %q", got, want)
	}
	if got, want := cs[len(cs)-1], []string{"send-keys", "-t", "%7", "Enter"}; !reflect.DeepEqual(got, want) {
		t.Errorf("enter call = %q, want %q", got, want)
	}
}

// An update screen is up and never goes away: nothing is typed.
func TestSendFirstMessageNotSentOverAnotherScreen(t *testing.T) {
	d, log := codexDesk(t, updateScreen)
	err := d.SendFirstMessage(context.Background(), "cx", "Be the lead.", 100*time.Millisecond)
	if !errors.Is(err, ErrComposerNotShown) {
		t.Fatalf("err = %v, want ErrComposerNotShown", err)
	}
	for _, c := range calls(t, log) {
		if c[0] == "send-keys" {
			t.Errorf("typed into a screen that was not the input line: %q", c)
		}
	}
}

// The composer shows up a little later (after the user, or a timer, clears
// the notice): the text is typed then.
func TestSendFirstMessageWaitsForTheComposer(t *testing.T) {
	d, log := codexDesk(t, updateScreen)
	capture := os.Getenv("FAKE_TMUX_CAPTURE")
	go func() {
		time.Sleep(60 * time.Millisecond)
		_ = os.WriteFile(capture, []byte(idleScreen), 0o644)
	}()
	if err := d.SendFirstMessage(context.Background(), "cx", "Hello", 3*time.Second); err != nil {
		t.Fatal(err)
	}
	sent := false
	for _, c := range calls(t, log) {
		sent = sent || c[0] == "send-keys"
	}
	if !sent {
		t.Error("the text was never typed")
	}
}

func TestSendFirstMessageNoCodexPane(t *testing.T) {
	d, _ := codexDesk(t, idleScreen)
	if err := d.SendFirstMessage(context.Background(), "other", "hi", time.Second); err == nil {
		t.Error("a session with no codex pane should be an error")
	}
}

func TestSendFirstMessageStopsWhenCancelled(t *testing.T) {
	d, _ := codexDesk(t, updateScreen)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := d.SendFirstMessage(ctx, "cx", "hi", time.Second); err == nil {
		t.Error("a cancelled context should stop the wait")
	}
}
