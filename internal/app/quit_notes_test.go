package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func notesFor(t *testing.T, k programs.Kind) *diffEnv {
	t.Helper()
	e := newDiffEnv(t)
	notesOnTwoPlaces(t, e)
	e.pressDrawn("esc")
	e.node.AgentRuntime = k.Runtime
	return e
}

func TestQThenYFilesDiffNotesAndTheNextStartSaysWhere(t *testing.T) {
	eachProgram(t, func(t *testing.T, k programs.Kind) {
		e := notesFor(t, k)
		qAsks(t, e.m, "2 diff notes (1 agent) are not sent; their text is in ")
		filed := undelivered(t, e.m)
		if len(filed) != 1 {
			t.Fatalf("files %q", filed)
		}
		for _, want := range []string{"say why this file is new", "keep it lowercase", "new.go", "tracked.txt"} {
			if !strings.Contains(filed[0], want) {
				t.Errorf("%q is not in the file:\n%s", want, filed[0])
			}
		}
		path := ""
		for _, p := range e.m.quitFiled {
			path = p
		}
		if q := e.m.quitQuestion(); !strings.Contains(q, "their text is in "+path+". Quit anyway?") || strings.Contains(q, "lost") {
			t.Errorf("question %q, file %q", q, path)
		}
		if !isQuit(pressCmd(e.m, "y")) {
			t.Fatalf("y did not quit: %q", e.m.notice)
		}
		e.m.Shutdown()
		if got := undelivered(t, e.m); len(got) != 1 || got[0] != filed[0] {
			t.Errorf("after the quit: %q", got)
		}
		if want := "Your 2 diff notes for arbor-live-one are not sent; their text is in " + path; e.m.QuitNote() != want || !strings.Contains(quitLog(t, e.m), "Your 2 diff notes for arbor-live-one are not sent; their text is in ") {
			t.Errorf("printed %q, want %q; log:\n%s", e.m.QuitNote(), want, quitLog(t, e.m))
		}
		next := nextStart(t, e.m)
		if want := "Text you hadn't sent (to arbor-live-one) is in " + next.wholePath(path); next.startNotice != want {
			t.Errorf("the next start says %q, want %q", next.startNotice, want)
		}
	})
}

func TestNToQTakesTheNotesFileAwayAndKeepsTheNotes(t *testing.T) {
	eachProgram(t, func(t *testing.T, k programs.Kind) {
		e := notesFor(t, k)
		qAsks(t, e.m, "their text is in ")
		if isQuit(pressCmd(e.m, "n")) || e.m.notice != "Not quit; your diff notes stay" {
			t.Fatalf("n: %q", e.m.notice)
		}
		if n, _ := e.m.agents.UnsentNotes(); n != 2 || len(undelivered(t, e.m)) != 0 {
			t.Errorf("%d notes, files %q", n, undelivered(t, e.m))
		}
	})
}

func TestNotesThatCannotBeFiledAreSaidToBeLost(t *testing.T) {
	eachProgram(t, func(t *testing.T, k programs.Kind) {
		e := notesFor(t, k)
		if err := os.WriteFile(filepath.Join(e.m.ws.Home(), workspace.UndeliveredDir), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		qAsks(t, e.m, "2 diff notes (1 agent) are not sent and their text is lost if you quit.")
		if !isQuit(pressCmd(e.m, "y")) {
			t.Fatal("y did not quit")
		}
		e.m.Shutdown()
		if want := "Your 2 diff notes for arbor-live-one are not sent and their text is lost"; e.m.QuitNote() != want || !strings.Contains(quitLog(t, e.m), want+": it could not be written to a file") {
			t.Errorf("printed %q", e.m.QuitNote())
		}
		if n := nextStart(t, e.m).startNotice; n != "Text you hadn't sent (to arbor-live-one) was lost when Arbor quit: it could not be written to a file" {
			t.Errorf("the next start says %q", n)
		}
	})
}

func TestQFilesNotesBesideAMessage(t *testing.T) {
	e := notesFor(t, programs.All()[0])
	e.m.remote.drafts = []remoteDraft{{who: remoteAgent{machine: "studio", project: "p", id: "claude:a"}, name: "alpha", text: "for alpha"}}
	for _, size := range [][2]int{{140, 40}, {80, 24}, {60, 14}, {60, 10}, {80, 7}, {40, 7}} {
		e.m.Update(windowSize(size[0], size[1]))
		qAsks(t, e.m, "Your message to alpha on studio is not sent; its text is in ")
		if q := e.m.quitQuestion(); !strings.Contains(q, "2 diff notes (1 agent) are not sent; their text is in ") || strings.Contains(q, "lost") {
			t.Errorf("question %q", q)
		}
		if s := ansi.Strip(e.m.View()); strings.Contains(s, "is lost") || strings.Contains(s, "are not. Quit") {
			t.Errorf("%dx%d says text is lost:\n%s", size[0], size[1], s)
		}
		pressCmd(e.m, "n")
	}
	qAsks(t, e.m, "alpha on studio")
	if !isQuit(pressCmd(e.m, "y")) {
		t.Fatal("y did not quit")
	}
	e.m.Shutdown()
	if got := undelivered(t, e.m); len(got) != 2 {
		t.Errorf("files %q", got)
	}
}

func TestQFilesANoteHalfWritten(t *testing.T) {
	for _, c := range []struct {
		notes bool
		want  string
	}{
		{false, "The diff note you were writing is not sent; its text is in "},
		{true, "3 diff notes (1 agent) are not sent; their text is in "},
	} {
		e := newDiffEnv(t)
		if c.notes {
			notesOnTwoPlaces(t, e)
			e.pressDrawn("j", "enter")
		} else {
			e.pick(t, "arbor-live-one")
			e.D()
			e.pressDrawn("tab", "enter")
		}
		e.typeKeys("half a note")
		e.m.agents.Inner().Diff.Mode = 0
		e.m.Update(burstFlushMsg{seq: -1})
		e.pressDrawn("esc")
		qAsks(t, e.m, c.want)
		if !isQuit(pressCmd(e.m, "y")) {
			t.Fatal("y did not quit")
		}
		e.m.Shutdown()
		if got := undelivered(t, e.m); len(got) != 1 || !strings.Contains(got[0], "half a note") {
			t.Errorf("files %q", got)
		}
	}
}
