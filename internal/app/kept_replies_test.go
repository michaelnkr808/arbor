package app

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/testkit"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

var keptTexts = []string{"first for one", "second for one", "only for two"}

func threeKept(t *testing.T, k programs.Kind) (m *Model, one, two string) {
	t.Helper()
	e := newAgentsOf(t, 2, []programs.Kind{k})
	e.start(e.agents)
	e.running(e.agents)
	e.m.Update(windowSize(140, 40))
	for range 2 {
		e.m.agents.Inner().Polling = false
		feedNoTick(e.m, e.poll(t))
	}
	e.m.agents.Inner().Polling = false
	if k.IsClaudeCode() {
		for _, a := range e.agents {
			if err := os.WriteFile(filepath.Join(os.Getenv("FAKE_TMUX_CAPDIR"), "_"+a.pane[1:]), []byte(projWorking), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	t.Setenv("FAKE_TMUX_OWN", strconv.Itoa(e.agents[0].pid))
	e.m.agents.Desk().ReadJob = func(context.Context, int) (tmuxdesk.Job, error) {
		return tmuxdesk.Job{}, errors.New("no such process")
	}
	if err := os.Mkdir(filepath.Join(e.ws.Home(), "held.json"), 0o700); err != nil {
		t.Fatal(err)
	}
	one, two = e.agents[0].name, e.agents[1].name
	s := &quitScene{manyAgents: e}
	enter := func(name, text string) tea.Cmd {
		s.name = name
		s.write(t, text)
		_, save := e.m.Update(keyMsg("enter"))
		return save
	}
	first, second := enter(one, keptTexts[0]), enter(one, keptTexts[1])
	feed(e.m, first)
	feed(e.m, second)
	feed(e.m, enter(two, keptTexts[2]))
	return e.m, one, two
}

func filedEach(t *testing.T, m *Model, texts ...string) {
	t.Helper()
	got := undelivered(t, m)
	all := strings.Join(got, "\n")
	if len(got) != len(texts) {
		t.Fatalf("files %q, want one for each of %q", got, texts)
	}
	for _, text := range texts {
		if n := strings.Count(all, text); n != 1 {
			t.Errorf("%q is filed %d times", text, n)
		}
	}
}

func TestEveryKeptReplyIsFiledOnceHoweverArborEndsAndHomeNamesThemOnce(t *testing.T) {
	eachProgram(t, func(t *testing.T, k programs.Kind) {
		for _, way := range []string{"q", "ctrl+c", "a stop signal", "the reopen"} {
			t.Run(way, func(t *testing.T) {
				m, one, two := threeKept(t, k)
				said := "3 messages (to " + two + ", " + one + ") are not sent; their texts are in "
				switch way {
				case "q":
					qAsks(t, m, said)
					filedEach(t, m, keptTexts...)
					pressCmd(m, "n")
					filedEach(t, m)
					qAsks(t, m, said)
					if !isQuit(pressCmd(m, "y")) {
						t.Fatal("y did not quit")
					}
				case "ctrl+c":
					if !isQuit(pressCmd(m, "ctrl+c")) {
						t.Fatal("Ctrl+C did not quit")
					}
				case "the reopen":
					inPlace(m)
					if m.updateAnswer(true); m.Reopen() || !strings.HasPrefix(m.home.update.why, said) {
						t.Fatalf("reopened %v: %q", m.Reopen(), m.home.update.why)
					}
					filedEach(t, m, keptTexts...)
					if m.updateAnswer(true); !m.Reopen() {
						t.Fatalf("the second y did not reopen: %q", m.home.update.why)
					}
				}
				m.Shutdown()
				m.Shutdown()
				filedEach(t, m, keptTexts...)
				if n := strings.Count(m.QuitNote(), "its text is in "); n != 3 {
					t.Errorf("printed %q", m.QuitNote())
				}
				if n := nextStart(t, m).startNotice; !strings.HasPrefix(n, "3 texts you hadn't sent (to "+two+", "+one+") are in ") {
					t.Errorf("the next start says %q", n)
				}
				if n := nextStart(t, m).startNotice; n != "" {
					t.Errorf("said twice: %q", n)
				}
			})
		}
	})
}

func TestRBringsBackTheAgentsOwnKeptReplies(t *testing.T) {
	eachProgram(t, func(t *testing.T, k programs.Kind) {
		m, one, two := threeKept(t, k)
		for _, c := range []struct{ name, want string }{{one, keptTexts[1]}, {two, keptTexts[2]}, {one, keptTexts[0]}, {two, ""}} {
			selectAgent(t, m, c.name)
			_, cmd := m.Update(keyMsg("r"))
			feed(m, cmd)
			if got := m.agents.Inner().Answer.Reply.Input.Value(); !m.agents.ReplyOpen() || got != c.want {
				t.Errorf("r on %s: open %v, box %q, want %q", c.name, m.agents.ReplyOpen(), got, c.want)
			}
			m.View()
			m.Update(keyMsg("esc"))
		}
	})
}

func TestAChangedReplyOnItsWayToAnotherComputerIsFiledOnceBesideAnotherKeptOne(t *testing.T) {
	g := newGuardScene(t, false)
	stubAct(t, refusedThere("the screen changed"))
	g.replyTo(t, alphaRow, "for alpha")
	g.replyTo(t, zedRow, "for zed")
	g.pressOn(t, alphaRow, "r", "!")
	g.m.Update(keyOf("enter"))
	if g.m.remote.sending == nil {
		t.Fatalf("nothing is being sent: %q", g.m.notice)
	}
	qAsks(t, g.m, "2 messages (to ")
	filedEach(t, g.m, "for alpha!", "for zed")
}

func TestUpdateSaysThereIsNoReleaseYet(t *testing.T) {
	for what, set := range map[string]func(e *updateEnv) func(*testkit.Release){
		"404": func(*updateEnv) func(*testkit.Release) {
			return func(r *testkit.Release) { r.Status = http.StatusNotFound }
		},
		"sent to the empty list": func(e *updateEnv) func(*testkit.Release) {
			return func(r *testkit.Release) { r.Status, r.Location = http.StatusFound, e.src.From+"/releases" }
		},
	} {
		t.Run(what, func(t *testing.T) {
			e := newUpdateEnv(t, 120)
			e.r.Set(set(e))
			feed(e.m, e.m.updateCommand())
			e.shows("There is no Arbor release to update to yet")
			e.hides("check your connection")
		})
	}
}
