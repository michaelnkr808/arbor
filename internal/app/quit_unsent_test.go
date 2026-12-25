package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

type quitScene struct {
	*manyAgents
	name string
}

func newQuitScene(t *testing.T, k programs.Kind, text string) *quitScene {
	t.Helper()
	e := newAgentsOf(t, 1, []programs.Kind{k})
	e.start(e.agents)
	e.running(e.agents)
	e.m.Update(windowSize(140, 40))
	for range 2 {
		e.m.agents.Inner().Polling = false
		feedNoTick(e.m, e.poll(t))
	}
	e.m.agents.Inner().Polling = false
	if k.IsClaudeCode() {
		if err := os.WriteFile(filepath.Join(os.Getenv("FAKE_TMUX_CAPDIR"), "_"+e.agents[0].pane[1:]), []byte(projWorking), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("FAKE_TMUX_OWN", strconv.Itoa(e.agents[0].pid))
	e.m.agents.Desk().ReadJob = func(context.Context, int) (tmuxdesk.Job, error) { return tmuxdesk.Job{PGID: 100, TPGID: 100}, nil }
	s := &quitScene{manyAgents: e, name: e.agents[0].name}
	s.write(t, text)
	return s
}

func (s *quitScene) write(t *testing.T, text string) {
	t.Helper()
	selectAgent(t, s.m, s.name)
	_, cmd := s.m.Update(keyMsg("r"))
	feed(s.m, cmd)
	if !s.m.agents.ReplyOpen() {
		t.Fatalf("r opened no box: %q", s.m.notice)
	}
	s.m.View()
	s.m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(text), Paste: true})
	s.m.View()
}

func (s *quitScene) held(t *testing.T) []string {
	t.Helper()
	all, problem := s.ws.LoadHeld()
	if problem != "" {
		t.Fatal(problem)
	}
	var out []string
	for _, e := range all {
		out = append(out, e.Text)
	}
	return out
}

func eachProgram(t *testing.T, check func(t *testing.T, k programs.Kind)) {
	t.Helper()
	for _, k := range programs.All() {
		t.Run(k.ID, func(t *testing.T) { check(t, k) })
	}
}

func quitLog(t *testing.T, m *Model) string {
	t.Helper()
	files, _ := filepath.Glob(filepath.Join(m.ws.Home(), "log", "*.md"))
	var all string
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		all += string(data)
	}
	return all
}

func TestAMessageJustEnteredIsHeldOrFiledBeforeArborEnds(t *testing.T) {
	eachProgram(t, func(t *testing.T, k programs.Kind) {
		for _, key := range []string{"q", "ctrl+c"} {
			s := newQuitScene(t, k, "just entered")
			_, save := s.m.Update(keyMsg("enter"))
			if s.m.agents.ReplyOpen() || save == nil {
				t.Fatalf("%s: Enter held nothing: %q", key, s.m.notice)
			}
			if !isQuit(pressCmd(s.m, key)) {
				t.Fatalf("%s asked, although it is held on disk: %q", key, s.m.quitQuestion())
			}
			s.m.Shutdown()
			if got := s.held(t); len(got) != 1 || got[0] != "just entered" {
				t.Errorf("%s: held.json has %q", key, got)
			}
			if got := undelivered(t, s.m); len(got) != 0 {
				t.Errorf("%s: held and filed too: %q", key, got)
			}
		}
	})
}

func TestAMessageJustEnteredThatCannotBeHeldIsFiled(t *testing.T) {
	eachProgram(t, func(t *testing.T, k programs.Kind) {
		for _, key := range []string{"q", "ctrl+c"} {
			s := newQuitScene(t, k, "just entered")
			s.m.agents.Desk().ReadJob = func(context.Context, int) (tmuxdesk.Job, error) { return tmuxdesk.Job{}, errors.New("no such process") }
			if err := os.Mkdir(filepath.Join(s.ws.Home(), "held.json"), 0o700); err != nil {
				t.Fatal(err)
			}
			s.m.Update(keyMsg("enter"))
			if key == "q" {
				qAsks(t, s.m, "Your message to "+s.name+" is not sent; its text is in ")
				key = "y"
			}
			if !isQuit(pressCmd(s.m, key)) {
				t.Fatalf("%s did not quit", key)
			}
			s.m.Shutdown()
			if got := undelivered(t, s.m); len(got) != 1 || !strings.Contains(got[0], "just entered") {
				t.Errorf("%s: files %q", key, got)
			}
		}
	})
}

func TestAFileThatWasNotWrittenIsNeverNamed(t *testing.T) {
	eachProgram(t, func(t *testing.T, k programs.Kind) {
		s := newQuitScene(t, k, "half a tho")
		dir := filepath.Join(s.ws.Home(), workspace.UndeliveredDir)
		if err := os.Mkdir(dir, 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Chmod(dir, 0o700) })
		if !isQuit(pressCmd(s.m, "ctrl+c")) {
			t.Fatal("Ctrl+C did not quit")
		}
		s.m.Shutdown()
		if note := s.m.QuitNote(); note != "Your message to "+s.name+" is not sent and its text is lost" {
			t.Errorf("on the way out: %q", note)
		}
		if l := quitLog(t, s.m); !strings.Contains(l, "is not sent and its text is lost: it could not be written to a file") || !strings.Contains(l, "(permission denied)") || strings.Contains(l, "its text is in") {
			t.Errorf("log:\n%s", l)
		}
		if n := nextStart(t, s.m).startNotice; n != "Text you hadn't sent (to "+s.name+") was lost when Arbor quit: it could not be written to a file" {
			t.Errorf("the next start says %q", n)
		}
	})
}

func TestQNamesNoFileThatWasNotWritten(t *testing.T) {
	g := newGuardScene(t, false)
	stubAct(t, refusedThere("the screen changed"))
	g.replyTo(t, alphaRow, "for alpha")
	dir := filepath.Join(g.m.ws.Home(), workspace.UndeliveredDir)
	if err := os.Mkdir(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o700) })
	qAsks(t, g.m, "Your message to alpha on studio is not sent and its text is lost if you quit.")
}

func nextStart(t *testing.T, was *Model) *Model {
	t.Helper()
	next := newTestModel(t)
	next.ws, next.userHome = was.ws, filepath.Dir(was.ws.Home())
	next.unsentStart()
	return next
}

func TestTheNextStartSaysOnceOnHomeWhereUnsentTextIs(t *testing.T) {
	eachProgram(t, func(t *testing.T, k programs.Kind) {
		s := newQuitScene(t, k, "half a tho")
		pressCmd(s.m, "ctrl+c")
		s.m.Shutdown()
		path := ""
		for _, p := range s.m.quitFiled {
			path = p
		}
		if !strings.HasSuffix(s.m.QuitNote(), "its text is in "+path) {
			t.Errorf("printed %q", s.m.QuitNote())
		}
		unread := nextStart(t, s.m)
		unread.Shutdown()
		next := nextStart(t, s.m)
		if want := "Text you hadn't sent (to " + s.name + ") is in " + next.wholePath(path); next.startNotice != want {
			t.Fatalf("the next start says %q, want %q", next.startNotice, want)
		}
		next.openOverlay(ovHome)
		next.Update(windowSize(140, 40))
		if v := strings.Join(strings.Fields(ansi.Strip(next.View())), ""); !strings.Contains(v, strings.Join(strings.Fields(next.wholePath(path)), "")) {
			t.Errorf("Home does not show the whole path:\n%s", ansi.Strip(next.View()))
		}
		next.Shutdown()
		if again := nextStart(t, s.m); again.startNotice != "" {
			t.Errorf("said twice: %q", again.startNotice)
		}
	})
}

func TestAnOpenedHeldMessageIsFiledOnlyWhenChanged(t *testing.T) {
	eachProgram(t, func(t *testing.T, k programs.Kind) {
		for _, more := range []string{"", " and more"} {
			s := newQuitScene(t, k, "for later")
			_, save := s.m.Update(keyMsg("enter"))
			for cmds := []tea.Cmd{save}; len(cmds) > 0; cmds = cmds[1:] {
				cmds = append(cmds, feed(s.m, cmds[0])...)
			}
			s.write(t, more)
			if got := s.m.agents.Inner().Answer.Reply.Input.Value(); got != "for later"+more {
				t.Fatalf("the box holds %q", got)
			}
			if !isQuit(pressCmd(s.m, "ctrl+c")) {
				t.Fatal("Ctrl+C did not quit")
			}
			s.m.Shutdown()
			if got := s.held(t); len(got) != 1 || got[0] != "for later" {
				t.Errorf("held.json has %q", got)
			}
			got, note := undelivered(t, s.m), s.m.QuitNote()
			if more == "" {
				if len(got) != 0 || note != "" {
					t.Errorf("unchanged, but filed: %q, %q", got, note)
				}
				continue
			}
			if len(got) != 1 || !strings.Contains(got[0], "for later and more") || !strings.Contains(note, "is not saved (the one held before stays as it was); its text is in ") {
				t.Errorf("changed: files %q, said %q", got, note)
			}
		}
	})
}

func TestDiffNotesAreFiledWhenArborEndsWithoutAsking(t *testing.T) {
	eachProgram(t, func(t *testing.T, k programs.Kind) {
		for _, way := range []string{"ctrl+c", "a signal", "q and y"} {
			e := newDiffEnv(t)
			notesOnTwoPlaces(t, e)
			e.pressDrawn("j", "enter")
			e.typeKeys("half a note")
			e.node.AgentRuntime = k.Runtime
			switch way {
			case "ctrl+c":
				if !isQuit(pressCmd(e.m, "ctrl+c")) {
					t.Fatal("Ctrl+C did not quit")
				}
			case "q and y":
				e.pressDrawn("esc", "esc")
				pressCmd(e.m, "q")
				if !strings.Contains(e.m.quitQuestion(), "2 diff notes (1 agent) are not sent; their text is in ") || !isQuit(pressCmd(e.m, "y")) {
					t.Fatalf("q, y: %q", e.m.quitQuestion())
				}
			}
			e.m.Shutdown()
			got, note := undelivered(t, e.m), e.m.QuitNote()
			texts, said := []string{"say why this file is new", "keep it lowercase", "like the rest", "half a note", "new.go", "tracked.txt"}, "Your 3 diff notes for arbor-live-one are not sent"
			if way == "q and y" {
				texts, said = slices.DeleteFunc(texts, func(s string) bool { return s == "half a note" }), "Your 2 diff notes for arbor-live-one are not sent"
			}
			if len(got) != 1 {
				t.Fatalf("%s: files %q", way, got)
			}
			for _, want := range texts {
				if !strings.Contains(got[0], want) {
					t.Errorf("%s: %q is not in the file:\n%s", way, want, got[0])
				}
			}
			if !strings.Contains(note, said+"; their text is in ") || !strings.Contains(quitLog(t, e.m), said) {
				t.Errorf("%s: said %q", way, note)
			}
		}
	})
}
