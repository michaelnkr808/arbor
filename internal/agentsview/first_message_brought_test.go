package agentsview

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestANewWorkersTaskReplacesTheOneItsNameWasOwed(t *testing.T) {
	for name, c := range map[string]struct {
		older  string
		edited bool
		stays  bool
	}{
		"a task":         {workspace.WorkerTaskText("boss", "fix the login page"), false, false},
		"an edited task": {workspace.WorkerTaskText("boss", "fix the login page, slowly"), true, true},
	} {
		t.Run(name, func(t *testing.T) {
			for _, program := range workspace.RoleBackends() {
				t.Run(program, func(t *testing.T) {
					r, _ := workerRig(t)
					note := workspace.StartNote{Token: strings.Repeat("ef", 16), Project: r.alpha.ID, Name: "w1", Session: "w1", At: time.Now(), Taken: true, First: &workspace.StartFirst{Text: c.older, Edited: c.edited}}
					if err := r.h.ws.PutStartNote(note); err != nil {
						t.Fatal(err)
					}
					r.s.SetBranchOps(r.g, func(ctx context.Context, o tmuxdesk.StartOptions) (tmuxdesk.Started, error) {
						return tmuxdesk.Started{Name: o.Name, Pane: "%7", PID: 4242}, tmuxdesk.MarkIn(ctx).Take(o.Name, tmuxdesk.Report{})
					})
					cmd, why := r.s.StartWorker(approvedWorker(t, r, program, ""))
					if cmd == nil || why != "" {
						t.Fatalf("why %q", why)
					}
					if msg := cmd().(AgentStartedMsg); msg.Err != nil {
						t.Fatal(msg.Err)
					}
					notes, err := r.h.ws.StartNotes()
					if _, there := notes[note.Token]; err != nil || there != c.stays {
						t.Errorf("there %v, want %v (%v)", there, c.stays, err)
					}
				})
			}
		})
	}
}

func TestAnOwedTextHeldAgainIsTypedOnlyOnceItsNoteIsSettled(t *testing.T) {
	for name, first := range map[string]bool{"as a first message": true, "as the person's own": false} {
		t.Run(name, func(t *testing.T) {
			eachMailRig(t, func(t *testing.T, r *mailRig) {
				e := r.holdsFirst(t, func(e *workspace.HeldMessage) {
					e.First = first
					if r.k.IsClaudeCode() {
						e.PID, e.Conversation, e.Process = 4242, "conv-ag", ""
					}
				})
				note := workspace.StartNote{Token: e.ID + strings.Repeat("0", 16), Project: e.Project, Session: "ag", At: e.At, Taken: true, First: &workspace.StartFirst{Text: e.Text}}
				if err := r.h.ws.PutStartNote(note); err != nil {
					t.Fatal(err)
				}
				if r.k.IsCodex() {
					r.setScreens(t, "_7", codexIdleBox)
				}
				free := locks(t, r.h.ws, journalLock)
				r.pollsAnew(t, 2)
				if line := r.s.HeldLine(r.agRow(t)); r.pasted() != 0 || !strings.Contains(line, "Arbor can't write its start journal") {
					t.Errorf("typed %q, row %q, notice %q", r.text(), line, r.h.notice)
				}
				free()
				r.pollsAnew(t, 4)
				if notes, err := r.h.ws.StartNotes(); r.pasted() != 1 || !strings.Contains(r.text(), "You are Px.") || err != nil || len(notes) != 0 {
					t.Errorf("typed %d times, %q, notes %+v, %v, row %q, notice %q", r.pasted(), r.text(), notes, err, r.s.HeldLine(r.agRow(t)), r.h.notice)
				}
			})
		})
	}
}
