package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/autopilot"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func TestOnceEnterWasPressedTheCloseMayHaveRun(t *testing.T) {
	menu := "  ❯ /close     End-of-session ritual (user)\n" + claudeTyped(CloseText)
	for name, c := range map[string]struct {
		screens []string
		env     string
		said    string
	}{
		"the menu stays drawn":              {[]string{claudeEmpty, claudeEmpty, menu}, "", "Arbor pressed Enter, but the screen did not show whether it ran"},
		"a person types after it":           {[]string{claudeEmpty, claudeEmpty, menu, claudeTyped("and then")}, "", "Arbor pressed Enter, but the screen did not show whether it ran"},
		"tmux fails on Enter, text in box":  {[]string{claudeEmpty, claudeEmpty, menu}, "FAKE_TMUX_FAIL_ENTER", "tmux failed after it went in"},
		"tmux fails on Enter, no menu open": {[]string{claudeEmpty, claudeEmpty, claudeTyped(CloseText)}, "FAKE_TMUX_FAIL_ENTER", "tmux failed after it went in"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newCloseEnv(t)
			selectAgent(t, r.m, "spec")
			colon(r.m, "close")
			d, _ := autopilotDesk(t, c.screens...)
			if c.env != "" {
				t.Setenv(c.env, "1")
			}
			s := newAutopilotSender(d)
			r.m.leadSendFn = s.SendCommand
			r.m.closing.target = autopilotTestTarget
			closeStep(r.m, pressCmd(r.m, "y"))
			for where, text := range map[string]string{"the notice": r.m.notice, "the log": closeLogText(r.m)} {
				if !strings.Contains(text, c.said) || strings.Contains(text, "without Enter") || strings.Contains(text, "send it yourself") {
					t.Errorf("%s: %q", where, text)
				}
			}
			if n := maybeMarks(t, r); n != 1 {
				t.Errorf("%d maybe-sent marks", n)
			}
			colon(r.m, "close spec")
			if !r.m.closing.forget {
				t.Errorf("a second :close does not ask first: %q", r.m.closePrompt())
			}
			if err := s.Send(context.Background(), autopilotTestTarget, "go on"); err == nil {
				t.Error("a later message was typed over the text in the box")
			}
		})
	}
}

func TestEachProgramsCloseMarksAnEnterThatFailedWithTextInTheBox(t *testing.T) {
	eachClosingProgram(t, func(t *testing.T, k programs.Kind) {
		c := turnCloseOf(t, k.ID, "specialist")
		c.show(t, c.idle)
		c.send.fail = maybeSentError{left: !k.IsClaudeCode(), cause: fmt.Errorf("%w: %w", tmuxdesk.ErrEnterPressed, &tmuxdesk.Error{Op: "send-keys", TimedOut: true})}
		c.plan(t)
		closeStep(c.m, pressCmd(c.m, "y"))
		if log := closeLogText(c.m); !strings.Contains(log, "may have been typed") || strings.Contains(log, "without Enter") {
			t.Errorf("the log says %s", log)
		}
		all, err := c.m.ws.CloseJournal()
		if err != nil || len(all) != 1 {
			t.Fatalf("journal %+v, %v", all, err)
		}
		for _, e := range all {
			if !e.MaybeSent {
				t.Errorf("no maybe-sent mark: %+v", e)
			}
		}
	})
}

func TestACommandWhoseEnterWasNotPressedIsStillLeftInTheBox(t *testing.T) {
	d, _ := autopilotDesk(t, claudeEmpty, claudeEmpty, claudeTyped("x"+CloseText))
	if err := newAutopilotSender(d).SendCommand(context.Background(), autopilotTestTarget, CloseText); !errors.Is(err, errCommandLeft) || errors.Is(err, autopilot.ErrMaybeSent) {
		t.Errorf("err = %v", err)
	}
}

func TestTheProgramsOwnWayOutIsWholeOnANarrowHome(t *testing.T) {
	for why, want := range map[string]string{
		"it is in a new Codex conversation with no message yet, and Codex keeps nothing of it to bring back: send it a message, or open the old one again with /resume, then try again":                                                                                                                                     "send it a message, or open the old one again with /resume, then :close demo-model",
		"it is in Codex conversation abc, which another agent's record has too: open its own again with /resume (def), then try again":                                                                                                                                                                                      "open its own again with /resume (def), then :close demo-model",
		"try again in a minute: Codex keeps the conversation you left open for about a minute, and until then Arbor can't tell which is on its screen (it has abc open beside def)":                                                                                                                                         ":close demo-model in a minute",
		"Arbor can't tell which OpenCode session is this agent's: its screen shows a session called \"notes\", and OpenCode has more than one of that name (rename one in OpenCode's session list, then try again), so it will not guess one":                                                                               "rename one in OpenCode's session list, then :close demo-model",
		"Arbor can't tell which Grok Build session is this agent's: Grok Build has 2 sessions open in it, and it shows its dashboard, not a session (send a message in the session you started with /new, then try again, or end Grok Build there with /exit, which prints the id to go on with), so it will not guess one": "send a message in the session you started with /new, then :close demo-model, or end Grok Build there with /exit, which prints the id to go on with",
		"Grok Build's list of its open sessions names none for this agent's process (it has just started, or shows its welcome screen: send it a message)":                                                                                                                                                                  "send it a message, then :close demo-model",
		"OpenCode's title in its tmux pane names no session. If it has just started, wait a moment. If its titles are turned off, pick \"Enable terminal title\" in OpenCode's command list, and if tmux keeps programs from setting titles, run tmux set -g allow-set-title on":                                            "if it has just started, wait a moment. If its titles are turned off, pick \"Enable terminal title\" in OpenCode's command list, and if tmux keeps programs from setting titles, run tmux set -g allow-set-title on, then :close demo-model",
	} {
		for _, width := range []int{40, 80} {
			s := &closeSaid{project: "demo-lab", left: []closeLeft{closeLeftOf("demo-model", why, false)}}
			s.leftOut = closeLeftHome(s.project, s.left)
			home := strings.ReplaceAll(strings.Join(s.leftPage.home("Not closed", s.project, s.leftOut, s.left, width), " "), "- ", "-")
			if !strings.HasSuffix(home, "What to do: "+want) {
				t.Errorf("%d columns: Home says %q, want %q", width, home, want)
			}
		}
	}
}
