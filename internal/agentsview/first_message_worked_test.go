package agentsview

import (
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tokens"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func (r *mailRig) owes(t *testing.T, taken bool) {
	t.Helper()
	note := workspace.StartNote{Token: strings.Repeat("ab", 16), Project: r.project.ID, Program: r.k.Program, Name: "ag", Session: "ag", At: *r.now, Taken: taken, First: &workspace.StartFirst{Text: "You are Px."}}
	if err := r.h.ws.PutStartNote(note); err != nil {
		t.Fatal(err)
	}
	if taken {
		r.s.starts.owed = []workspace.StartNote{note}
	}
}

func (r *mailRig) turnEnded(t *testing.T, at time.Time) {
	t.Helper()
	r.s.agents.Tokens = map[string]tokens.Figure{r.agRow(t).Key: {Tokens: 900, LastActive: at}}
}

func TestAnOwedFirstMessageHoldsMailOnlyUntilTheAgentHasWorked(t *testing.T) {
	eachMailRig(t, func(t *testing.T, r *mailRig) {
		r.owes(t, true)
		r.turnEnded(t, r.now.Add(-time.Minute))
		r.mail(t, "lead", "use the new parser", "%7", 100, *r.now)
		r.polls(t, 4, 30*time.Second)
		if line := r.s.HeldLine(r.agRow(t)); r.pasted() != 0 || len(r.mailFile(t)) != 1 || !strings.Contains(line, "1 message to it can't go in before this one") {
			t.Fatalf("it has not worked since its start: typed %q, row %q", r.text(), line)
		}
		r.turnEnded(t, *r.now)
		if line := r.s.HeldLine(r.agRow(t)); strings.Contains(line, "can't go in") || !strings.Contains(line, "r opens it") {
			t.Errorf("row %q", line)
		}
		r.polls(t, 4, 30*time.Second)
		if r.pasted() != 1 || !strings.Contains(r.text(), "use the new parser") || !r.h.ws.OwesFirst(r.project.ID, "ag", "", time.Time{}) {
			t.Errorf("typed %d times, %q, notice %q", r.pasted(), r.text(), r.h.notice)
		}
	})
}

func TestAFirstMessageArborStillTypesHoldsMailAlsoAfterWork(t *testing.T) {
	eachMailRig(t, func(t *testing.T, r *mailRig) {
		r.owes(t, false)
		r.turnEnded(t, r.now.Add(time.Second))
		r.mail(t, "lead", "use the new parser", "%7", 100, *r.now)
		r.polls(t, 4, 30*time.Second)
		if r.pasted() != 0 || len(r.mailFile(t)) != 1 {
			t.Errorf("typed %q", r.text())
		}
	})
}

func TestAStoppedFirstMessageStepsAsideOnceTheAgentHasWorked(t *testing.T) {
	eachMailRig(t, func(t *testing.T, r *mailRig) {
		key := workspace.HeldKey(r.project.ID, "ag")
		first := workspace.HeldMessage{ID: workspace.NewHeldID(), State: workspace.HeldWaiting, Project: r.project.ID, Agent: "ag", Program: r.k.Program, Pane: "%7", PID: 100,
			Process: "100/777", Text: "You are Px.", At: r.now.UTC(), First: true, Stopped: "ag was restarted since"}
		if _, err := r.h.ws.ChangeHeld(func(all map[string]workspace.HeldMessage) { all[key] = first }); err != nil {
			t.Fatal(err)
		}
		r.mail(t, "lead", "use the new parser", "%7", 100, *r.now)
		r.polls(t, 4, 30*time.Second)
		if e := onlyHeld(t, r.heldFile(t)); r.pasted() != 0 || !e.First {
			t.Fatalf("it has not worked since: typed %q, held %+v", r.text(), e)
		}
		r.s.agents.LastAt = map[string]time.Time{r.agRow(t).Key: *r.now}
		free := locks(t, r.h.ws, journalLock)
		r.polls(t, 1, 30*time.Second)
		if e := onlyHeld(t, r.heldFile(t)); !e.First {
			t.Fatalf("held %+v", e)
		}
		free()
		r.polls(t, 6, 30*time.Second)
		if r.pasted() != 1 || !strings.Contains(r.text(), "use the new parser") {
			t.Errorf("typed %d times, %q, notice %q", r.pasted(), r.text(), r.h.notice)
		}
		notes, err := r.h.ws.StartNotes()
		if err != nil || len(notes) != 1 {
			t.Fatalf("%v, notes %+v", err, notes)
		}
		for _, n := range notes {
			if !n.Taken || n.First == nil || n.First.Text != "You are Px." || n.Session != "ag" {
				t.Errorf("note %+v", n)
			}
		}
	})
}
