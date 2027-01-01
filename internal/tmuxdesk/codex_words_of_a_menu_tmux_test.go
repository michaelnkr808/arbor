package tmuxdesk

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var menuWords = []string{
	"1. Fix the login 2. Add a test for it",
	"Fix the Update now button, then Skip the old one",
	"Reword the Do you trust the contents of this directory question",
	"Say esc to interrupt in the footer",
}

func codexWays() map[string]func(r *frontRig, text string) error {
	ways := map[string]func(r *frontRig, text string) error{
		"a reply": func(r *frontRig, text string) error {
			_, err := r.d.Reply(context.Background(), Target{PaneID: r.pane, Session: "keen"}, ProgramCodex, text)
			return err
		},
	}
	for way, send := range firstWays {
		ways[way] = send
	}
	return ways
}

func TestATextWithTheWordsOfACodexMenuIsSent(t *testing.T) {
	eachOwnCodex(t, func(t *testing.T, begin func(*testing.T, string, ...string) (*frontRig, string), bin string) {
		for way, send := range codexWays() {
			for _, text := range append([]string{"1. " + strings.Repeat("Fix the login. ", 60) + "End."}, menuWords...) {
				t.Run(fmt.Sprintf("%s, %.20s, %d", way, text, len(text)), func(t *testing.T) {
					r, dir := begin(t, bin)
					if err := send(r, text); err != nil {
						t.Fatal(err)
					}
					r.waits("took the message", func() bool {
						got, _ := os.ReadFile(filepath.Join(dir, "codex-got"))
						return string(got) == text+"\n"
					})
				})
			}
		}
	})
}

func TestAShortTextThatIsAWholeLineOfACodexMenuIsSent(t *testing.T) {
	ways := codexWays()
	ways["a reply as r sends it"] = func(r *frontRig, text string) error {
		_, err := r.d.ReplyMessage(context.Background(), Target{PaneID: r.pane, Session: "keen"}, ProgramCodex, text)
		return err
	}
	eachOwnCodex(t, func(t *testing.T, begin func(*testing.T, string, ...string) (*frontRig, string), bin string) {
		for way, send := range ways {
			for _, text := range []string{"1. Fix the login", "Update now", "2. Skip\n3. Skip until next version", "Press enter to confirm or esc to cancel", "Do you trust", "esc to interrupt"} {
				t.Run(way+", "+strings.ReplaceAll(text, "\n", " "), func(t *testing.T) {
					r, dir := begin(t, bin)
					if err := send(r, text); err != nil {
						t.Fatal(err)
					}
					r.waits("took the message", func() bool {
						got, _ := os.ReadFile(filepath.Join(dir, "codex-got"))
						return strings.HasSuffix(string(got), "\n") && noSpace(string(got)) == noSpace(text)
					})
				})
			}
		}
	})
}

func TestACodexDialogThatComesAfterThePasteStopsEnter(t *testing.T) {
	rule := strings.Repeat("─", 60) + "\n"
	box := func(text string) string { return rule + "› " + text + "\n" + rule }
	approval := "  Would you like to run the following command?\n\n  $ touch x\n\n› 1. Yes, proceed (y)\n  2. No (esc)\n\n  Press enter to confirm or esc to cancel\n"
	screens := map[string]func(text string) string{
		"an approval instead of the box": func(string) string { return approval },
		"an approval under the box":      func(text string) string { return box(text) + "\n" + approval },
		"another menu under the box":     func(text string) string { return box(text) + "\n  Pick one\n\n› 1. This\n  2. That\n" },
		"the trust question": func(string) string {
			return "  Do you trust the contents of this directory?\n\n› 1. Yes, continue\n  2. No, quit\n\n  Press enter to continue\n"
		},
		"a running turn": func(text string) string {
			return "• Working (3s • esc to interrupt)\n\n" + box(text) + "  GPT-6 Luna low · ~/proj\n"
		},
	}
	eachOwnCodex(t, func(t *testing.T, begin func(*testing.T, string, ...string) (*frontRig, string), bin string) {
		for way, send := range codexWays() {
			for name, screen := range screens {
				text := menuWords[0]
				switch name {
				case "the trust question":
					text = "1. Yes, continue 2. No, quit"
				case "another menu under the box":
					text = "Fix the login"
				}
				t.Run(way+", "+name, func(t *testing.T) {
					r, dir := begin(t, bin)
					r.d.EnterDelay = 3 * time.Second
					tty := strings.TrimSpace(r.run("display-message", "-p", "-t", r.pane, "#{pane_tty}"))
					sent := make(chan error, 1)
					go func() { sent <- send(r, text) }()
					r.waits("shows the text", func() bool { return strings.Contains(r.run("capture-pane", "-p", "-t", r.pane), text) })
					f, err := os.OpenFile(tty, os.O_WRONLY, 0)
					if err != nil {
						t.Fatal(err)
					}
					_, err = f.WriteString("\x1b[2J\x1b[H" + strings.ReplaceAll(screen(text), "\n", "\r\n"))
					f.Close()
					if err != nil {
						t.Fatal(err)
					}
					if err := <-sent; !errors.Is(err, ErrPasteTried) {
						t.Errorf("err = %v", err)
					}
					time.Sleep(500 * time.Millisecond)
					if got, err := os.ReadFile(filepath.Join(dir, "codex-got")); err == nil {
						t.Errorf("Enter was pressed; it took %q", got)
					}
				})
			}
		}
	})
}

func TestAWideTextInANarrowCodexPaneIsSent(t *testing.T) {
	text := strings.Repeat("字", 600)
	for _, way := range []string{"right after the start", "held", "a reply"} {
		for _, columns := range []int{20, 36} {
			var rows []string
			for left := []rune(text); len(left) > 0; {
				n := min((columns-2)/2, len(left))
				rows, left = append(rows, string(left[:n])), left[n:]
			}
			t.Run(fmt.Sprintf("%s, %d", way, columns), func(t *testing.T) {
				if enters, err := ruledSend(t, way, text, strings.Join(rows, "\n  "), columns); err != nil || enters != 1 {
					t.Errorf("%d Enters, err %v", enters, err)
				}
			})
		}
	}
}
