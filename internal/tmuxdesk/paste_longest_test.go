package tmuxdesk

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func tellsBracketedPaste(run func(...string) string, pane string) bool {
	return strings.TrimSpace(run("display-message", "-p", "-t", pane, "#{bracket_paste_flag}")) != ""
}

func TestTheLongestMessageFollowsThePanesBracketedPaste(t *testing.T) {
	r := newShellRace(t)
	ctx := context.Background()
	for name, text := range map[string]string{
		"load-buffer": strings.Repeat(strings.Repeat("\U0001d11e", 499)+"\n", 20),
		"set-buffer":  linesOf(30, 300)[:MaxSendBytes-1],
	} {
		if name == "load-buffer" && utf8.RuneCountInString(text) != MaxMessageRunes {
			t.Fatalf("the message is %d characters", utf8.RuneCountInString(text))
		}
		typed := strings.ReplaceAll(text, "\n", "\r")
		for _, bracket := range []bool{true, false} {
			out := filepath.Join(t.TempDir(), "got")
			pane := r.reader(out, bracket, false)
			run := func(args ...string) string {
				t.Helper()
				s, err := r.run(args...)
				if err != nil {
					t.Fatal(err)
				}
				return s
			}
			g := agentGuard{pane: pane, token: replyToken(), pid: os.Getpid()}
			if _, err := r.d.captureForPaste(ctx, pane, false, g.token); err != nil {
				t.Fatal(err)
			}
			err := r.d.paste(ctx, g, text)
			if !bracket && tellsBracketedPaste(run, pane) {
				if !errors.Is(err, errPasteRefused) || !r.noneOf(pane, out, typed[:20]) {
					t.Errorf("%s into a pane without bracketed paste: err %v", name, err)
				}
			} else {
				want := typed
				if bracket {
					want = "\x1b[200~" + typed + "\x1b[201~"
				}
				if err != nil {
					t.Fatalf("%s, bracketed paste %v: %v", name, bracket, err)
				}
				r.waitFile(out, "the whole message", func(s string) bool { return s == want })
			}
			if bufs := run("list-buffers", "-F", "#{buffer_name}"); strings.Contains(bufs, "arbor-reply") {
				t.Errorf("%s, bracketed paste %v: a buffer stayed behind: %q", name, bracket, bufs)
			}
		}
	}
}
