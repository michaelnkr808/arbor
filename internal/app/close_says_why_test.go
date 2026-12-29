package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func TestAReasonNamesTheAgentInWordsThatRead(t *testing.T) {
	for _, c := range []struct{ why, want string }{
		{"Not closed: /close was left in spec's input box without Enter. Look at spec's pane before you close it again", "/close was left in its input box without Enter. Look at its pane before you close it again"},
		{"Not closed: spec: Arbor's record of \"spec\" is of an earlier start", "Arbor's record of it is of an earlier start"},
		{"Not closed: \"spec\" sits on a startup question; answer it first", "it sits on a startup question; answer it first"},
		{"Not closed: spec's row and spec-two's pane", "its row and spec-two's pane"},
	} {
		if got := strings.TrimPrefix(closeSkipWhy(c.why, "spec"), "it "); got != strings.TrimPrefix(c.want, "it ") {
			t.Errorf("%q: got %q, want %q", c.why, got, c.want)
		}
	}
}

func closedWithout(t *testing.T, name, why string, skipped bool) *Model {
	t.Helper()
	m := newCloseEnv(t).m
	now := time.Now()
	m.one.now = func() time.Time { return now }
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 40})
	b := &closeBatch{projectID: m.project.ID, project: "demo-lab"}
	if skipped {
		b.skipped = []closeSkip{{name, closeSkipWhy(why, name)}}
	} else {
		it := fakeItem(m.project.ID, name, false, closeNone)
		it.run, it.done, it.result = &closeState{}, true, why
		b.items = []*closeItem{it}
	}
	m.closeAll = b
	m.closeAllStep()
	now = now.Add(closeSaidStays + time.Second)
	pressCmd(m, "j")
	m.openOverlay(ovHome)
	return m
}

func closeLogWhys(m *Model) string {
	var whole, cut []string
	for _, line := range strings.Split(closeLogText(m), "\n") {
		switch _, said, _ := strings.Cut(line, " · Close"); {
		case strings.HasPrefix(said, " of "):
			whole = append(whole, line)
		case strings.HasPrefix(said, "d "):
			cut = append(cut, line)
		}
	}
	if len(whole) > 0 {
		return strings.Join(whole, "\n")
	}
	return strings.Join(cut, "\n")
}

func TestEveryReasonOfAProjectsCloseSaysWhatToDoInTheLogAndOnHome(t *testing.T) {
	quit := "quit it in its own pane, then start it again from Arbor"
	maybe := func(err error) string {
		return "Not closed: /close may have been typed into NAME, and " + closeMaybeWhy(err) + ". Look at NAME's pane before you close it again; Arbor types nothing more and restarts nothing"
	}
	for what, c := range map[string]struct{ why, log, home string }{
		"an earlier start": {"Not closed: NAME: Arbor's record of \"NAME\" is of an earlier start under that name (process 4194301, ended), and Arbor can't prove it started the one there now (process 4194302), so it can't tell which conversation that is: " + quit, quit, quit},
		"below a shell":    {"Not closed: NAME: it was resumed by hand below a shell in its tmux pane, and Arbor starts an agent again only in a pane of its own: " + quit, quit, quit},
		"maybe sent before": {"Not closed: NAME: " + errCloseMaybe.Error() + "; run :close on that agent itself to say whether it was sent",
			"run :close on that agent itself to say whether it was sent", "run :close on that agent itself to say whether it was sent"},
		"Enter pressed, not seen": {maybe(fmt.Errorf("%w: %w", tmuxdesk.ErrEnterPressed, tmuxdesk.ErrScreenChanged)), "Look at its pane before you close it again", "look at its pane before you close it again"},
		"it ended":                {maybe(tmuxdesk.ErrTypedAtShell), "Look at its pane before you close it again", "look at its pane before you close it again"},
		"left in the box":         {"Not closed: /close was left in NAME's input box without Enter (the screen changed after it went in); send it yourself or clear the box. Arbor restarts nothing", "send it yourself or clear the box", "send it yourself or clear the box, then :close NAME"},
		"the command menu":        {"Not closed: Claude's command menu in NAME does not put /close first, so Arbor did not press Enter; /close is left in its input box: clear it (is /close a command there?)", "clear it (is /close a command there?)", "clear it (is /close a command there?), then :close NAME"},
		"an older paste":          {"Not closed: Arbor typed nothing into NAME (" + tmuxdesk.ErrBoxHoldsPaste.Error() + "); try again when it is idle with an empty box", "open the agent and send or clear it", "open the agent and send or clear it, then :close NAME"},
		"not finished starting":   {"Not closed: NAME: has not finished starting; Enter opens it to see why", "Enter opens it to see why", "Enter opens it to see why, then :close NAME"},
		"on a question":           {"Not closed: \"NAME\" sits on a startup question; answer it first", "answer it first", "answer it first, then :close NAME"},
		"paused":                  {"Not closed: NAME: " + closeAtRestWhy("paused"), "w on its row brings it back, then :close closes it", "w on its row brings it back, then :close closes it"},
	} {
		for _, name := range []string{"demo-model", "demo-" + strings.Repeat("long-", 8) + "name"} {
			for _, skipped := range []bool{true, false} {
				if skipped != (name == "demo-model") && what != "an earlier start" {
					continue
				}
				m := closedWithout(t, name, strings.ReplaceAll(c.why, "NAME", name), skipped)
				log := closeLogWhys(m)
				home := strings.ReplaceAll(strings.Join(m.closeSaidHome(), " "), "- ", "-")
				if !strings.Contains(log, c.log) || strings.Contains(log, "…") || strings.Contains(log, "it's") || strings.Contains(log, "\"it\"") {
					t.Errorf("%s, %s, skipped %v: the log says\n%s", what, name, skipped, log)
				}
				if want := "What to do: " + strings.ReplaceAll(c.home, "NAME", name); !strings.Contains(home, want) || strings.Contains(home, "it's") || strings.Contains(home, "\"it\"") {
					t.Errorf("%s, %s, skipped %v: Home says %q, want %q", what, name, skipped, home, want)
				}
				if name == "demo-model" && strings.Contains(home, "…") {
					t.Errorf("%s, skipped %v: Home cuts it: %q", what, skipped, home)
				}
			}
		}
	}
}

func TestAReasonTooLongForOneLogLineGoesOnInTheNext(t *testing.T) {
	reason := strings.TrimSpace(strings.Repeat("a long part of the reason ", 20))
	todo := "quit it in its own pane, then start it again from Arbor"
	log := closeLogWhys(closedWithout(t, "demo-model", "Not closed: demo-model: "+reason+": "+todo, false))
	said := ""
	for _, line := range strings.Split(log, "\n") {
		if _, rest, ok := strings.Cut(line, "not closed: demo-model: "); ok {
			said += " " + strings.TrimSpace(rest)
		}
	}
	if strings.TrimSpace(said) != reason || !strings.HasSuffix(log, "not closed: demo-model, what to do: "+todo) {
		t.Errorf("the log says\n%s", log)
	}
}

func TestDifferentThingsToDoAreAllReadOnHome(t *testing.T) {
	s := &closeSaid{project: "demo-lab"}
	for i, why := range []string{
		"it was resumed by hand below a shell: quit it in its own pane, then start it again from Arbor",
		"/close was left in its input box without Enter; send it yourself or clear the box",
		"has not finished starting; Enter opens it to see why",
		"the agent's input box already holds a pasted text; open the agent and send or clear it",
		"it sits on a startup question; answer it first",
	} {
		s.left = append(s.left, closeLeftOf(fmt.Sprintf("demo-%d", i), why, false))
	}
	s.leftOut = closeLeftHome(s.project, s.left)
	said := ""
	for {
		page := strings.Join(s.leftPage.home("Not closed", s.project, s.leftOut, s.left, 80), " ")
		if strings.Contains(page, "…") {
			t.Errorf("cut: %q", page)
		}
		said += page
		if !s.turnPage() {
			break
		}
	}
	for _, l := range s.left {
		if todo := strings.ReplaceAll(l.todo, "NAME", l.name); !strings.Contains(said, l.name+": "+todo) && !strings.Contains(said, "What to do: "+todo) {
			t.Errorf("Home never says %q: %q", todo, said)
		}
	}
}

func TestACloseThatPressedEnterDoesNotBlameTmux(t *testing.T) {
	menu := "  ❯ /close     End-of-session ritual (user)\n" + claudeTyped(CloseText)
	noBox := "⏺ Stopped.\n"
	for name, c := range map[string]struct {
		screens []string
		waits   bool
	}{
		"the box is back in time":   {[]string{claudeEmpty, claudeEmpty, menu, noBox, claudeEmpty}, true},
		"the box is not seen again": {[]string{claudeEmpty, claudeEmpty, menu, noBox}, false},
	} {
		t.Run(name, func(t *testing.T) {
			r := newCloseEnv(t)
			selectAgent(t, r.m, "spec")
			colon(r.m, "close")
			d, log := autopilotDesk(t, c.screens...)
			r.m.leadSendFn = newAutopilotSender(d).SendCommand
			r.m.closing.target = autopilotTestTarget
			closeStep(r.m, pressCmd(r.m, "y"))
			if got := autopilotTyped(t, log); len(got) != 2 {
				t.Errorf("typed %q", got)
			}
			if c.waits {
				if r.m.closing.phase != closeWaiting {
					t.Errorf("phase %v notice %q", r.m.closing.phase, r.m.notice)
				}
				return
			}
			said := "may be running there: Arbor pressed Enter, but the screen did not show whether it ran"
			for where, text := range map[string]string{"the notice": r.m.notice, "the log": closeLogText(r.m)} {
				if !strings.Contains(text, said) || strings.Contains(text, "tmux failed") {
					t.Errorf("%s: %q", where, text)
				}
			}
			if r.m.closing.phase != closeNone || maybeMarks(t, r) != 1 {
				t.Errorf("phase %v, marks %d", r.m.closing.phase, maybeMarks(t, r))
			}
		})
	}
}

func TestEachProgramsCloseBlamesTmuxOnlyWhenItFailed(t *testing.T) {
	eachClosingProgram(t, func(t *testing.T, k programs.Kind) {
		for _, c := range []struct {
			cause error
			want  string
			tmux  bool
		}{
			{&tmuxdesk.Error{Op: "send-keys", TimedOut: true}, "tmux failed after it went in (tmux send-keys timed out)", true},
			{tmuxdesk.ErrTypedAtShell, "the agent ended as it went in, so it is on the shell's line in its pane", false},
			{tmuxdesk.ErrEndedWhilePasting, "the agent ended as it went in, so the shell in its pane may have it", false},
			{tmuxdesk.ErrPasteUnknown, "Arbor could not tell whether the agent still ran after it went in", false},
			{context.DeadlineExceeded, "Arbor's typing was cut short after it went in", false},
			{errors.New("something else"), "Arbor could not see what became of it after it went in", false},
		} {
			c1 := turnCloseOf(t, k.ID, "specialist")
			m := c1.m
			c1.show(t, c1.idle)
			c1.send.fail = maybeSentError{cause: c.cause}
			c1.plan(t)
			closeStep(m, pressCmd(m, "y"))
			log := closeLogText(m)
			if m.closeAll != nil || !strings.Contains(log, c.want) || strings.Contains(log, "tmux failed") != c.tmux || !strings.Contains(log, "Look at its pane before you close it again") {
				t.Errorf("%v: the log says\n%s", c.cause, log)
			}
			if !strings.Contains(strings.Join(closeLeftEach(m.home.closeSaid.left), " "), "look at its pane before you close it again") {
				t.Errorf("%v: left %+v", c.cause, m.home.closeSaid.left)
			}
		}
	})
}
