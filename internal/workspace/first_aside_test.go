package workspace

import (
	"testing"
	"time"
)

func TestATextThatStepsAsideIsSettledOnlyWhileItsHeldCopyIsThere(t *testing.T) {
	w := Open(t.TempDir())
	e := HeldMessage{ID: NewHeldID(), State: HeldWaiting, Project: "p1", Agent: "keen", Program: "codex", Pane: "%1", PID: 100, Process: "100/555", Text: "Read your brief.", At: time.Now().UTC(), First: true}
	n := noteWithFirst(AsideToken(e.ID))
	n.Taken = true
	if err := w.PutStartNote(n); err != nil {
		t.Fatal(err)
	}
	if err := w.SettleFirstKeptAs(e.ID); err != nil {
		t.Fatal(err)
	}
	if notes, _ := w.StartNotes(); len(notes) != 1 {
		t.Fatal("the only copy of the text is gone")
	}
	if _, err := w.ChangeHeld(func(all map[string]HeldMessage) { all[HeldKey(e.Project, e.Agent)] = e }); err != nil {
		t.Fatal(err)
	}
	if err := w.SettleFirstKeptAs(e.ID); err != nil {
		t.Fatal(err)
	}
	if notes, _ := w.StartNotes(); len(notes) != 0 {
		t.Errorf("one text in two places: %+v", notes)
	}
}

func TestOneRuleSaysWhichOlderFirstMessageIsSpared(t *testing.T) {
	task := WorkerTaskText("lead", "fix the login page")
	for _, c := range []struct {
		older  string
		edited bool
		newer  string
		spared bool
	}{
		{"Read your brief.", false, "Read your brief.", false},
		{"Read your brief, slowly.", true, "Read your brief.", true},
		{task, false, "Read your brief.", true},
		{task, false, task, false},
	} {
		if got := SparesFirst(c.older, c.edited, c.newer); got != c.spared {
			t.Errorf("%q (edited %v) before %q: spared %v", c.older, c.edited, c.newer, got)
		}
	}
}
