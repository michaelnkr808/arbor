package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/machines"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func undelivered(t *testing.T, m *Model) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(m.ws.Home(), workspace.UndeliveredDir, "*.txt"))
	if err != nil {
		t.Fatal(err)
	}
	var texts []string
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		texts = append(texts, string(data))
	}
	return texts
}

func qAsks(t *testing.T, m *Model, want string) {
	t.Helper()
	if isQuit(pressCmd(m, "q")) || !m.quitAsk {
		t.Fatalf("q quit without a word: notice %q", m.notice)
	}
	if q := m.quitQuestion(); !strings.Contains(q, want) || !strings.HasSuffix(q, "Quit anyway? y/n") {
		t.Fatalf("question %q, want %q in it", q, want)
	}
	if s := onOneLine(m.View()); !strings.Contains(s, "y/n") {
		t.Errorf("the y/n is not on the screen:\n%s", s)
	}
}

func filedOnce(t *testing.T, m *Model, text string) {
	t.Helper()
	got := undelivered(t, m)
	if len(got) != 1 || !strings.Contains(got[0], text) {
		t.Fatalf("files %q, want one with %q", got, text)
	}
	for _, path := range m.quitFiled {
		if path == "" || !strings.Contains(m.quitQuestion(), "its text is in "+path) {
			t.Errorf("the question does not say where: %q, file %q", m.quitQuestion(), path)
		}
	}
}

func TestQSaysAReplyKeptForAnotherComputerIsNotSentAndWhereItsTextIs(t *testing.T) {
	g := newGuardScene(t, false)
	stubAct(t, refusedThere("the screen changed"))
	g.replyTo(t, alphaRow, "for alpha")
	qAsks(t, g.m, "Your message to alpha on studio is not sent; its text is in ")
	filedOnce(t, g.m, "for alpha")
	if cmd := pressCmd(g.m, "n"); isQuit(cmd) || g.m.quitAsk || g.m.notice != "Not quit; nothing is lost" {
		t.Fatalf("n: ask %v, notice %q", g.m.quitAsk, g.m.notice)
	}
	if got := undelivered(t, g.m); len(got) != 0 || len(g.m.remote.drafts) != 1 {
		t.Fatalf("n left files %q and %d drafts", got, len(g.m.remote.drafts))
	}
	qAsks(t, g.m, "alpha on studio")
	if !isQuit(pressCmd(g.m, "y")) {
		t.Fatal("y did not quit")
	}
	g.m.Shutdown()
	if got := undelivered(t, g.m); len(got) != 1 || !strings.Contains(got[0], "for alpha") {
		t.Errorf("after the quit: %q", got)
	}
	for _, path := range g.m.quitFiled {
		if note := g.m.QuitNote(); !strings.HasSuffix(note, "its text is in "+path) || !filepath.IsAbs(path) {
			t.Errorf("after y the whole path is not said: %q", note)
		}
	}
}

func TestQSaysAReplyKeptForAnAgentThatIsGoneIsNotSent(t *testing.T) {
	g := newGuardScene(t, false)
	stubAct(t, refusedThere("the screen changed"))
	g.replyTo(t, alphaRow, "for alpha")
	withStatuses(g.m)
	qAsks(t, g.m, "Your message to alpha on studio is not sent")
	filedOnce(t, g.m, "for alpha")
}

func TestQSaysAReplyStillOnItsWayToAnotherComputer(t *testing.T) {
	g := newGuardScene(t, false)
	stubAct(t, refusedThere("the screen changed"))
	g.pressOn(t, alphaRow, "r")
	g.m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("for alpha"), Paste: true})
	_, send := g.m.Update(keyOf("enter"))
	if g.m.remote.sending == nil {
		t.Fatalf("nothing is being sent: %q", g.m.notice)
	}
	qAsks(t, g.m, "Your message to alpha on studio is still on its way; its text is in ")
	filedOnce(t, g.m, "for alpha")
	settleKey(g.m, send, 0)
	if !g.m.quitAsk || !strings.Contains(g.m.quitQuestion(), "alpha on studio is not sent") {
		t.Errorf("once it was refused: %q", g.m.quitQuestion())
	}
	if !isQuit(pressCmd(g.m, "y")) {
		t.Error("y did not quit")
	}
	if got := undelivered(t, g.m); len(got) != 1 {
		t.Errorf("files %q", got)
	}
}

func TestQSaysAnotherComputerHasNotAnsweredAStartOrAClose(t *testing.T) {
	for act, want := range map[string]string{
		machines.ActStart: "studio has not said yet whether the agent you asked for started",
		machines.ActClose: "studio has not said yet whether alpha is closed",
	} {
		g := newGuardScene(t, false)
		s := &g.m.remote
		s.busy, s.busyAct, s.machine, s.name = true, act, "studio", "alpha"
		qAsks(t, g.m, want)
		if len(undelivered(t, g.m)) != 0 {
			t.Error("a file was written for no text")
		}
		if !isQuit(pressCmd(g.m, "y")) {
			t.Errorf("%s: y did not quit", act)
		}
	}
}

func TestQSaysAReplyToAnAgentHereIsOnItsWayAndThenThatItIsKept(t *testing.T) {
	e := newPreviewEnv(t)
	e.answerable(t)
	e.setScreen(projIdle)
	oneOnAt(e.m, 160, 40)
	e.pick(t, "arbor-live-one")
	e.key("r")
	e.m.View()
	e.typeBox(t, "for one here")
	_, send := e.m.Update(keyMsg("enter"))
	if e.m.agents.Inner().Answer.Sending == nil {
		t.Fatalf("nothing is being sent: %q", e.m.notice)
	}
	qAsks(t, e.m, "Your message to arbor-live-one is still on its way; its text is in ")
	filedOnce(t, e.m, "for one here")
	e.setScreen("\n────────────────────────────────\n❯ somebody else types\n────────────────────────────────\n  ? for shortcuts\n")
	feed(e.m, send)
	if e.m.agents.Inner().Answer.Kept == nil || !e.m.quitAsk {
		t.Fatalf("not kept, or no longer asking (%v): %q", e.m.quitAsk, e.m.notice)
	}
	if q := e.m.quitQuestion(); !strings.Contains(q, "Your message to arbor-live-one is not sent; its text is in ") {
		t.Errorf("once it was refused: %q", q)
	}
	if !isQuit(pressCmd(e.m, "y")) {
		t.Error("y did not quit")
	}
	if got := undelivered(t, e.m); len(got) != 1 {
		t.Errorf("files %q", got)
	}
}

func TestQSaysAMessageKeptForAProjectIsNotSent(t *testing.T) {
	e := newProjectReplyEnv(t)
	e.askProject(t, "for all of you")
	e.key("n")
	if !strings.Contains(e.m.notice, "brings your message back") {
		t.Fatalf("notice %q", e.m.notice)
	}
	qAsks(t, e.m, "Your message to the agents of proj-005 is not sent; its text is in ")
	filedOnce(t, e.m, "for all of you")
}

func TestCtrlCFilesAHalfWrittenMessageAndSaysWhereOnTheWayOut(t *testing.T) {
	for _, where := range []string{"here", "on another computer"} {
		t.Run(where, func(t *testing.T) {
			var m *Model
			if where == "here" {
				e := newPreviewEnv(t)
				e.answerable(t)
				e.setScreen(projIdle)
				oneOnAt(e.m, 160, 40)
				e.pick(t, "arbor-live-one")
				e.key("r")
				e.m.View()
				e.typeBox(t, "half a tho")
				m = e.m
			} else {
				g := newGuardScene(t, false)
				g.pressOn(t, alphaRow, "r")
				g.m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("half a tho"), Paste: true})
				m = g.m
			}
			if !isQuit(pressCmd(m, "ctrl+c")) {
				t.Fatal("Ctrl+C did not quit at once")
			}
			m.Shutdown()
			m.Shutdown()
			if got := undelivered(t, m); len(got) != 1 || !strings.Contains(got[0], "half a tho") {
				t.Fatalf("files %q", got)
			}
			if note := m.QuitNote(); !strings.Contains(note, "is not sent; its text is in ") {
				t.Errorf("on the way out: %q", note)
			}
			if err := m.SaveErr(); err != nil {
				t.Errorf("a filed message counts as a failed save: %v", err)
			}
		})
	}
}

func TestQSaysYourOwnCommandIsStillRunning(t *testing.T) {
	e := newHomeEnv(t, true, keys.DefaultSettings())
	r := e.m.ownRunnerOf()
	done := make(chan ownResult, 1)
	r.claim("build\x00here")
	go func() {
		done <- r.run(ownJob{Key: "build\x00here", Script: "sleep 60", Dir: e.b.Path, Env: os.Environ(), Timeout: time.Minute})
	}()
	for end := time.Now().Add(20 * time.Second); len(r.shells()) == 0; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the command never started")
		}
	}
	qAsks(t, e.m, "Your command build is still running and ends if you quit.")
	pressCmd(e.m, "n")
	if len(r.shells()) != 1 {
		t.Fatal("n ended the command")
	}
	qAsks(t, e.m, "build")
	if !isQuit(pressCmd(e.m, "y")) {
		t.Fatal("y did not quit")
	}
	if res := <-done; !res.Quit {
		t.Errorf("the command went on: %+v", res)
	}
}

func TestAMessageThatCannotBeFiledIsSaidToBeLost(t *testing.T) {
	g := newGuardScene(t, false)
	stubAct(t, refusedThere("the screen changed"))
	g.replyTo(t, alphaRow, "for alpha")
	if err := os.WriteFile(filepath.Join(g.m.ws.Home(), workspace.UndeliveredDir), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	qAsks(t, g.m, "Your message to alpha on studio is not sent and its text is lost if you quit.")
	if !isQuit(pressCmd(g.m, "y")) {
		t.Error("y did not quit")
	}
}

func TestQWithNothingOwedQuitsAtOnce(t *testing.T) {
	g := newGuardScene(t, false)
	g.m.autopilot.busy, g.m.leadKeep.busy = true, true
	if !isQuit(pressCmd(g.m, "q")) || g.m.quitAsk {
		t.Errorf("q asked: %q", g.m.quitQuestion())
	}
}

func TestTheYNOfALongQuitQuestionIsNeverCutOff(t *testing.T) {
	g := newGuardScene(t, false)
	stubAct(t, refusedThere("the screen changed"))
	g.replyTo(t, alphaRow, "for alpha")
	g.m.remote.busy, g.m.remote.busyAct, g.m.remote.machine = true, machines.ActStart, "studio"
	for _, size := range [][2]int{{140, 40}, {80, 24}, {60, 14}, {60, 10}, {80, 7}, {40, 7}, {40, 20}} {
		g.m.Update(windowSize(size[0], size[1]))
		pressCmd(g.m, "q")
		if s := ansi.Strip(g.m.View()); !g.m.quitAsk || !strings.Contains(onOneLine(s), "y/n") {
			t.Errorf("%dx%d: no y/n:\n%s", size[0], size[1], s)
		}
		pressCmd(g.m, "n")
	}
}
