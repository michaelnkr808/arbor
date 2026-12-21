package tmuxdesk

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// codexPane is a Codex pane of width columns and height rows with text in
// its box, wrapped the way Codex wraps it: "› " on the box's first row, two
// spaces before each row under it, the footer below. The box grows with the
// text; when it is taller than the pane, its top rows are off the screen.
func codexPane(text string, width, height int) string {
	per := width - 2
	var box []string
	r := []rune(text)
	for i := 0; i < len(r); i += per {
		lead := "  "
		if i == 0 {
			lead = "› "
		}
		box = append(box, lead+string(r[i:min(len(r), i+per)]))
	}
	rows := append([]string{"• Done earlier.", ""}, box...)
	rows = append(rows, "", "  gpt-6-luna low · ~/work", "  ? for shortcuts")
	return strings.Join(rows[max(0, len(rows)-height):], "\n") + "\n"
}

// A long text pasted into Codex in an 80-column pane fills a box of a dozen
// rows, with "›" far above the bottom: Enter is pressed once the box shows
// it. In a pane too narrow for the box to fit, "›" is off the screen: the
// text is left in the box without Enter, and the error says so.
func TestReplyToCodexSeesALongTextInItsBox(t *testing.T) {
	text := strings.TrimSpace(strings.Repeat("Look back over this session, save your notes and commit. ", 17))
	if n := len([]rune(text)); n < 950 || n > 1000 {
		t.Fatalf("the text is %d characters", n)
	}
	at80 := codexPane(text, 80, 24)
	if strings.Count(at80, "\n") > 24 || !strings.Contains(at80, "› Look back") || ComposerVisible(at80) {
		t.Fatalf("not the screen this test is about:\n%s", at80)
	}
	d, log := answerDesk(t, idleScreen, at80)
	t.Setenv("FAKE_TMUX_PANEINFO", "ag\tcodex\t100\tcodex")
	if _, err := d.Reply(context.Background(), Target{PaneID: "%7", Session: "ag"}, ProgramCodex, text); err != nil {
		t.Fatal(err)
	}
	if got := typed(t, log); len(got) != 2 || got[1][len(got[1])-1] != "Enter" {
		t.Errorf("80 columns: typed %q", got)
	}

	at40 := codexPane(text, 40, 24)
	if strings.Contains(at40, "›") {
		t.Fatalf("the box fits a 40-column pane:\n%s", at40)
	}
	d, log = answerDesk(t, idleScreen, at40)
	t.Setenv("FAKE_TMUX_PANEINFO", "ag\tcodex\t100\tcodex")
	_, err := d.Reply(context.Background(), Target{PaneID: "%7", Session: "ag"}, ProgramCodex, text)
	if !errors.Is(err, ErrLeftInBox) || !errors.Is(err, ErrScreenChanged) {
		t.Errorf("40 columns: err = %v", err)
	}
	for _, c := range typed(t, log) {
		if c[len(c)-1] == "Enter" {
			t.Errorf("40 columns: Enter was pressed: %q", c)
		}
	}
}
