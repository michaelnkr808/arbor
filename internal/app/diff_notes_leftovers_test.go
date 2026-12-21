package app

import (
	"strings"
	"testing"
	"time"
)

func TestShiftArrowsScrollTheDiffDuringTheHold(t *testing.T) {
	e, now := notesScene(t)
	notesEntries[0].give(e, now)
	e.m.agents.SetCursorKey("claude:pppp1111")
	e.m.Update(burstFlushMsg{seq: -1})
	e.m.agents.SetCursorKey("claude:cccc2222")
	e.m.View()
	if !e.m.agents.NotesTakeKeys() || !e.m.agents.DiffShown() {
		t.Fatalf("keys held %v, diff shown %v: %q", e.m.agents.NotesTakeKeys(), e.m.agents.DiffShown(), e.m.notice)
	}
	before := e.m.agents.Inner().Diff.Scroll
	*now = now.Add(time.Second)
	e.m.Update(keyMsg("shift+down"))
	if got := e.m.agents.Inner().Diff.Scroll; got <= before {
		t.Errorf("Shift+Down did not scroll the diff: %d -> %d", before, got)
	}
	if !e.m.agents.NotesTakeKeys() || strings.Contains(e.m.notice, "1 key ignored") {
		t.Errorf("the hold counted a scroll as a typed key: %q", e.m.notice)
	}
}

func TestWhatIsSaidInTheUpdateTheDiffGoesIsNotCoveredByTheHold(t *testing.T) {
	for _, said := range []string{"Closed child-tmux", "Closed child-tmux: it starts again from its brief"} {
		e, now := notesScene(t)
		notesEntries[0].give(e, now)
		e.m.agents.SetCursorKey("claude:pppp1111")
		e.m.notice = said
		e.m.Update(burstFlushMsg{seq: -1})
		if !strings.Contains(e.m.notice, said) || !strings.Contains(e.m.notice, "Esc to use the list") {
			t.Errorf("said %q, the bottom line is %q", said, e.m.notice)
		}
		if !e.m.agents.NotesTakeKeys() {
			t.Errorf("the keys are not held: %q", e.m.notice)
		}
	}
}

func TestQuittingWithUnsentNotesAsksFirst(t *testing.T) {
	e := newDiffEnv(t)
	notesOnTwoPlaces(t, e)
	e.pressDrawn("esc")
	e.m.View()
	_, cmd := e.m.Update(keyMsg("q"))
	if isQuit(cmd) || !e.m.quitAsk {
		t.Fatalf("q with notes quit without asking: ask %v, notice %q", e.m.quitAsk, e.m.notice)
	}
	q := e.m.quitQuestion()
	if !strings.Contains(q, "2 diff notes (1 agent) are not sent and will be lost if you quit.") || !strings.HasSuffix(q, "y/n") {
		t.Fatalf("question %q", q)
	}
	_, cmd = e.m.Update(keyMsg("n"))
	if isQuit(cmd) || e.m.quitAsk || e.m.notice != "Not quit; your diff notes stay" {
		t.Fatalf("n: quit %v, ask %v, notice %q", isQuit(cmd), e.m.quitAsk, e.m.notice)
	}
	if n, _ := e.m.agents.UnsentNotes(); n != 2 {
		t.Errorf("n dropped notes: %d left", n)
	}
	e.m.Update(keyMsg("q"))
	_, cmd = e.m.Update(keyMsg("y"))
	if !isQuit(cmd) {
		t.Errorf("y did not quit")
	}
}

func TestQuittingWithoutNotesDoesNotAsk(t *testing.T) {
	e := newDiffEnv(t)
	e.m.View()
	_, cmd := e.m.Update(keyMsg("q"))
	if !isQuit(cmd) || e.m.quitAsk {
		t.Errorf("q with no notes asked: ask %v, quit %v", e.m.quitAsk, isQuit(cmd))
	}
}

func TestATypedNoteLossIsAlwaysOnTheBottomLine(t *testing.T) {
	e, now := notesScene(t)
	notesEntries[0].give(e, now)
	e.pressDrawn("enter")
	e.typeKeys("half a note")
	e.m.agents.Inner().Diff.Mode = 0
	e.m.notice = "Closed child-tmux"
	e.m.Update(burstFlushMsg{seq: -1})
	at, also := strings.Index(e.m.notice, "Your text is kept"), strings.Index(e.m.notice, "Closed child-tmux")
	if at < 0 || also < 0 || at > also {
		t.Errorf("bottom line %q: want the kept text first, then the other message", e.m.notice)
	}
}
