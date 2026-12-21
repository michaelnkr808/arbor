package app

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

const notesPastedScreen = "\n────────────────────────────────\n❯ [Pasted text #1 +11 lines]\n────────────────────────────────\n  ? for shortcuts\n"

func TestSentNotesGiveTheKeysBackToTheList(t *testing.T) {
	e := newDiffEnv(t)
	notesOnTwoPlaces(t, e)
	e.notesScreens(t, treeIdleScreen, treeIdleScreen, notesPastedScreen)
	e.pressDrawn("ctrl+s")
	if !strings.HasPrefix(e.m.notice, "Sent 2 notes to arbor-live-one") {
		t.Fatalf("notice %q", e.m.notice)
	}
	if e.m.agents.NotesTakeKeys() {
		t.Fatal("the diff still has the keys after the notes were sent")
	}
	if !strings.Contains(e.m.notice, "back on the list") || len([]rune(e.m.notice)) > 80 {
		t.Errorf("the notice does not say where the keys are in one short line: %q", e.m.notice)
	}
	if !e.m.agents.DiffShown() {
		t.Error("the diff closed when the notes were sent")
	}
	e.pressDrawn("w")
	if strings.HasPrefix(e.m.notice, "In the diff") {
		t.Errorf("w went to the diff: %q", e.m.notice)
	}
}

func TestEscLeavesTheDiffInOneStepAndSaysWhatToDo(t *testing.T) {
	e := newDiffEnv(t)
	e.pick(t, "arbor-live-one")
	e.D()
	e.pressDrawn("tab", "j")
	if !e.m.agents.NotesTakeKeys() {
		t.Fatalf("Tab did not give the diff the keys: %q", e.m.notice)
	}
	e.pressDrawn("esc")
	if e.m.agents.NotesTakeKeys() {
		t.Fatalf("one Esc did not leave the diff's lines: %q", e.m.notice)
	}
	if strings.Contains(e.m.notice, "has the keys") || !strings.Contains(e.m.notice, "Tab") {
		t.Errorf("notice %q", e.m.notice)
	}
	e.pressDrawn("tab")
	if !e.m.agents.NotesTakeKeys() {
		t.Fatalf("Tab did not go back to the diff's lines: %q", e.m.notice)
	}
	e.pressDrawn("enter")
	e.typeKeys("half a note")
	e.pressDrawn("esc", "esc")
	if e.m.agents.NotesTakeKeys() {
		t.Fatalf("two Esc from a note box did not leave the diff: %q", e.m.notice)
	}
	e.pressDrawn("esc")
	if e.m.agents.DiffShown() {
		t.Errorf("Esc on the list did not close the diff, as the notice says: %q", e.m.notice)
	}
}

func TestANoteBoxOpenWhenTheSendEndsKeepsTheKeys(t *testing.T) {
	e := newDiffEnv(t)
	notesOnTwoPlaces(t, e)
	e.notesScreens(t, treeIdleScreen, treeIdleScreen, notesPastedScreen)
	e.m.View()
	_, cmd := e.m.Update(keyMsg("ctrl+s"))
	e.pressDrawn("g", "enter")
	e.typeKeys("still writing")
	if !e.m.agents.NoteBoxOpen() {
		t.Fatalf("no note box: %q", e.m.notice)
	}
	cmds := []tea.Cmd{cmd}
	for i := 0; len(cmds) > 0 && i < 8; i++ {
		var next []tea.Cmd
		for _, c := range cmds {
			next = append(next, feed(e.m, c)...)
		}
		cmds = next
	}
	e.m.View()
	if !strings.HasPrefix(e.m.notice, "Sent 2 notes") {
		t.Fatalf("notice %q", e.m.notice)
	}
	if !e.m.agents.NoteBoxOpen() || !strings.Contains(e.view(), "still writing") {
		t.Errorf("the note being written was closed by the send:\n%s", e.view())
	}
}

func TestTheDropQuestionCannotBeOpenWhenTheSendEnds(t *testing.T) {
	e := newDiffEnv(t)
	notesOnTwoPlaces(t, e)
	e.notesScreens(t, treeIdleScreen, treeIdleScreen, notesPastedScreen)
	e.m.View()
	_, cmd := e.m.Update(keyMsg("ctrl+s"))
	e.pressDrawn("ctrl+x")
	if e.m.agents.NotesPanelState() == "notes · drop all?" || !strings.Contains(e.m.notice, "being sent") {
		t.Fatalf("Ctrl+X during the send: panel %q, notice %q", e.m.agents.NotesPanelState(), e.m.notice)
	}
	cmds := []tea.Cmd{cmd}
	for i := 0; len(cmds) > 0 && i < 8; i++ {
		var next []tea.Cmd
		for _, c := range cmds {
			next = append(next, feed(e.m, c)...)
		}
		cmds = next
	}
	e.m.View()
	if !strings.HasPrefix(e.m.notice, "Sent 2 notes") || e.m.agents.NotesTakeKeys() {
		t.Errorf("after the send: notice %q, diff has the keys %v", e.m.notice, e.m.agents.NotesTakeKeys())
	}
}

func TestHeldNotesKeepTheKeysInTheDiff(t *testing.T) {
	e := newDiffEnv(t)
	notesOnTwoPlaces(t, e)
	e.notesScreens(t, notesWorkingScreen)
	e.pressDrawn("ctrl+s")
	if !strings.HasPrefix(e.m.notice, "Held 2 notes") || !e.m.agents.NotesTakeKeys() {
		t.Errorf("notice %q, diff has the keys %v", e.m.notice, e.m.agents.NotesTakeKeys())
	}
}
