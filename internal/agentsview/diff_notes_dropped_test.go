package agentsview

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestNotesOfAnOutsideAgentInANewPaneAreDroppedWithAWord(t *testing.T) {
	for _, change := range []struct {
		name string
		do   func(r *diffRig)
	}{
		{"it runs in another pane", func(r *diffRig) { r.node.Process.TmuxPane = "%9" }},
		{"w stopped it", func(r *diffRig) { r.node.Process.TmuxPane = ""; r.node.Outside = false }},
	} {
		t.Run(change.name, func(t *testing.T) {
			r := newDiffRig(t, false)
			r.node.Outside, r.node.ClaudeCwd, r.node.Process.TmuxPane = true, "/elsewhere/proj", "%1"
			r.s.SetDiffOps(&notesDiffGit{fakeDiffGit: r.g, text: sampleDiff})
			r.d(t)
			r.writeOneNote(t)
			r.h.notice = ""
			change.do(r)
			r.s.notesTidy()
			if len(r.s.agents.Notes.All) != 0 {
				t.Fatalf("the notes were kept: %v", r.s.agents.Notes.All)
			}
			for _, want := range []string{"Dropped 1 note", "/elsewhere/proj", "another pane"} {
				if !strings.Contains(r.h.notice, want) {
					t.Errorf("notice %q lacks %q", r.h.notice, want)
				}
			}
		})
	}
}

func TestNoteLossIsSaidBesideAnotherMessage(t *testing.T) {
	for _, tc := range []struct {
		name string
		lose func(r *diffRig)
		want string
	}{
		{"the record is gone", func(r *diffRig) {
			if err := r.h.tree.RemoveNode(r.node.ID); err != nil {
				t.Fatal(err)
			}
			r.s.agents.Sessions = nil
		}, "the agent's record is gone, and the note you were writing with it"},
		{"the diff is put away", func(r *diffRig) { r.s.agents.Diff.Mode = diffOff }, "Your text is kept: Enter on"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, _ := newNotesRig(t)
			r.press(t, "tab", "enter")
			r.s.UpdateNoteInput(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("half a note")})
			tc.lose(r)
			r.h.notice = "Closed parent"
			if r.s.NoteBoxOpen() {
				t.Fatal("the box stayed open")
			}
			hold := r.s.NotesHoldNotice()
			at, also := strings.Index(hold, tc.want), strings.Index(hold, "Closed parent")
			if at < 0 || also < 0 || at > also {
				t.Errorf("hold line %q, want %q first and then the other message", hold, tc.want)
			}
		})
	}
}

func TestDroppedNotesLineKeepsAnotherMessageSaidInThePoll(t *testing.T) {
	r := newDiffRig(t, false)
	r.node.Outside, r.node.ClaudeCwd, r.node.Process.TmuxPane = true, "/elsewhere/proj", "%1"
	r.s.SetDiffOps(&notesDiffGit{fakeDiffGit: r.g, text: sampleDiff})
	r.d(t)
	r.writeOneNote(t)
	r.node.Process.TmuxPane = "%9"
	r.h.notice = "Closed parent"
	r.s.notesTidy()
	if !strings.Contains(r.h.notice, "Dropped 1 note") || !strings.Contains(r.h.notice, "Closed parent") {
		t.Errorf("notice %q", r.h.notice)
	}
}

func TestADraftAloneIsNotCountedAsAgents(t *testing.T) {
	r, _ := newNotesRig(t)
	r.press(t, "tab", "enter")
	r.s.UpdateNoteInput(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("half a note")})
	r.s.agents.Diff.Mode = diffOff
	r.s.NoteBoxOpen()
	if n, a := r.s.UnsentNotes(); n != 1 || a != 0 {
		t.Errorf("notes %d, agents %d", n, a)
	}
}

func TestADraftOfAnotherAgentCountsAsAnotherAgent(t *testing.T) {
	r, _ := newNotesRig(t)
	r.writeOneNote(t)
	r.s.agents.Notes.Draft = &noteDraft{Box: noteBox{Owner: "elsewhere"}, Text: "half"}
	if n, a := r.s.UnsentNotes(); n != 2 || a != 2 {
		t.Errorf("notes %d, agents %d", n, a)
	}
	r.s.agents.Notes.Draft.Box.Owner = r.s.agents.Diff.Owner
	if n, a := r.s.UnsentNotes(); n != 2 || a != 1 {
		t.Errorf("same agent: notes %d, agents %d", n, a)
	}
}
