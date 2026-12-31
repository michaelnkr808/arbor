package main

import (
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestSendSaysWhenTheMessageWaitsBehindTheAgentsFirst(t *testing.T) {
	const says = "cx's own first message goes in before it."
	e := sendEnv(t)
	if _, out, _ := e.send("%1", "", "cx", "run the tests"); strings.Contains(out, says) {
		t.Errorf("nothing waits, yet: %q", out)
	}
	note := workspace.StartNote{Token: strings.Repeat("ab", 16), Project: e.project.ID, Session: "cx", At: e.now, First: &workspace.StartFirst{Text: "You are Px."}}
	if err := e.ws.PutStartNote(note); err != nil {
		t.Fatal(err)
	}
	if code, out, errOut := e.send("%1", "", "cx", "run the tests"); code != 0 || !strings.Contains(out, says) {
		t.Errorf("owed: code %d, %q %q", code, out, errOut)
	}
	if _, _, err := e.ws.TakeStartNote(note.Token, "cx"); err != nil {
		t.Fatal(err)
	}
	e.now = e.now.Add(time.Minute)
	const byHand = "cx's own first message waits for the person to send it: this one goes in after that, or once cx has worked since its start."
	if code, out, errOut := e.send("%1", "", "cx", "run the tests"); code != 0 || !strings.Contains(out, byHand) || strings.Contains(out, says) {
		t.Errorf("only the person can send it: code %d, %q %q", code, out, errOut)
	}
	if err := e.ws.SettleStartFirst(note.Token); err != nil {
		t.Fatal(err)
	}
	held := workspace.HeldMessage{ID: workspace.NewHeldID(), State: workspace.HeldWaiting, Project: e.project.ID, Agent: "cx", Program: "codex", Pane: "%3", Process: "42/43", Text: "You are Px.", At: e.now.UTC(), First: true}
	if _, err := e.ws.ChangeHeld(func(all map[string]workspace.HeldMessage) { all[workspace.HeldKey(held.Project, held.Agent)] = held }); err != nil {
		t.Fatal(err)
	}
	if code, out, errOut := e.send("%1", "", "cx", "run the tests"); code != 0 || !strings.Contains(out, says) {
		t.Errorf("held: code %d, %q %q", code, out, errOut)
	}
}
