package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func endPaneAfter(t *testing.T, d *tmuxdesk.Desk, keys string) {
	t.Helper()
	dir := t.TempDir()
	gone, bin := filepath.Join(dir, "gone"), filepath.Join(dir, "tmux")
	body := "#!/bin/sh\nif [ -e '" + gone + "' ]; then\n" +
		"  case \"$*\" in *capture-pane*|*send-keys*) echo \"can't find pane: %7\" >&2; exit 1 ;; *display-message*) printf '\\t\\n'; exit 0 ;; esac\nfi\n" +
		"case \"$*\" in *send-keys*" + keys + ") : > '" + gone + "' ;; esac\nexec '" + d.TmuxBin + "' \"$@\"\n"
	if err := os.WriteFile(bin, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	d.TmuxBin = bin
}

func TestACloseWhosePaneEndedSaysNothingRunsThere(t *testing.T) {
	menu := "  ❯ /close     End-of-session ritual (user)\n" + claudeTyped(CloseText)
	for _, keys := range []string{CloseText, "Enter"} {
		t.Run(keys, func(t *testing.T) {
			r := newCloseEnv(t)
			selectAgent(t, r.m, "spec")
			colon(r.m, "close")
			d, _ := autopilotDesk(t, claudeEmpty, claudeEmpty, menu)
			endPaneAfter(t, d, keys)
			r.m.leadSendFn = newAutopilotSender(d).SendCommand
			r.m.closing.target = autopilotTestTarget
			closeStep(r.m, pressCmd(r.m, "y"))
			for where, text := range map[string]string{"the notice": r.m.notice, "the log": closeLogText(r.m)} {
				if !strings.Contains(text, "ended while /close went in, and its pane is gone: nothing is running there") ||
					strings.Contains(text, "tmux failed") || strings.Contains(text, "may be running") || strings.Contains(text, "Look at") {
					t.Errorf("%s: %q", where, text)
				}
			}
		})
	}
}

func TestEachProgramsCloseSaysItsPaneEnded(t *testing.T) {
	eachClosingProgram(t, func(t *testing.T, k programs.Kind) {
		c := turnCloseOf(t, k.ID, "specialist")
		c.show(t, c.idle)
		c.send.fail = maybeSentError{cause: fmt.Errorf("%w: %w", tmuxdesk.ErrPaneEnded, tmuxdesk.ErrPasteUnknown)}
		c.plan(t)
		closeStep(c.m, pressCmd(c.m, "y"))
		what := closeWrapUpName
		if k.IsClaudeCode() {
			what = CloseText
		}
		if log := closeLogText(c.m); !strings.Contains(log, "ended while "+what+" went in, and its pane is gone: nothing is running there") || strings.Contains(log, "Look at") {
			t.Errorf("the log says %s", log)
		}
		if left := c.m.home.closeSaid.left; len(left) == 0 || left[0].todo != "c starts a new agent" || !strings.HasSuffix(left[0].why, "nothing is running there") {
			t.Errorf("Home keeps %+v", left)
		}
	})
}

func TestACloseSaysTypedOrPastedAsItWas(t *testing.T) {
	eachClosingProgram(t, func(t *testing.T, k programs.Kind) {
		c := turnCloseOf(t, k.ID, "specialist")
		c.show(t, c.idle)
		c.send.fail = maybeSentError{cause: fmt.Errorf("%w: %w", tmuxdesk.ErrLeftInBox, tmuxdesk.ErrScreenChanged)}
		selectAgent(t, c.m, c.name)
		colon(c.m, "close")
		closeStep(c.m, pressCmd(c.m, "y"))
		want := closeWrapUpName + " was pasted"
		if k.IsClaudeCode() {
			want = CloseText + " was typed"
		}
		for where, text := range map[string]string{"the notice": c.m.notice, "the log": closeLogText(c.m)} {
			if !strings.Contains(text, want) {
				t.Errorf("%s: %q, want %q", where, text, want)
			}
		}
	})
}

func TestHomeMarksACutReasonAndKeepsTheCount(t *testing.T) {
	long := "Arbor's record of it is of an earlier start under that name (process 8053, ended), and Arbor can't prove it started the one there now (process 9120), so it can't tell which conversation that is and leaves it alone as it stands: quit it in its own pane, then start it again from Arbor"
	for _, width := range []int{40, 80} {
		for _, project := range []string{"demo-lab", "demo-" + strings.Repeat("lab-", 6) + "end"} {
			for _, more := range []int{0, 8} {
				s := &closeSaid{project: project}
				for i := range more + 1 {
					s.left = append(s.left, closeLeftOf("demo-agent-"+strconv.Itoa(i), strings.ReplaceAll(long, "8053", "805"+strconv.Itoa(i)), false))
				}
				s.leftOut = closeLeftHome(s.project, s.left)
				for page := 0; page <= more; page++ {
					lines := s.leftPage.home("Not closed", s.project, s.leftOut, s.left, width)
					for _, l := range lines {
						if ansi.StringWidth(l) >= width {
							t.Errorf("%d columns: %q is too wide", width, l)
						}
					}
					reason, todo, _ := strings.Cut(strings.ReplaceAll(strings.Join(lines, " "), "- ", "-"), " What to do: ")
					whole := strings.Contains(reason, "leaves it alone as it stands)")
					if whole == strings.Contains(reason, "…") {
						t.Errorf("%d columns, page %d: a cut without its mark: %q", width, page, reason)
					}
					if !strings.HasPrefix(todo, "quit it in its own pane") || strings.Contains(todo, "…") {
						t.Errorf("%d columns, page %d: what to do is %q", width, page, todo)
					}
					if rest := len(s.left) - s.leftPage.next; rest > 0 && !strings.HasSuffix(reason, "and "+strconv.Itoa(rest)+" more: a key shows them") {
						t.Errorf("%d columns, page %d: %d more are not named: %q", width, page, rest, reason)
					}
					if !s.turnPage() {
						break
					}
				}
			}
		}
	}
}
