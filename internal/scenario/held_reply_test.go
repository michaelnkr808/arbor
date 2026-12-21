package scenario

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Held messages, end to end: r on a working agent holds the message, and
// Arbor sends it, exactly, once the agent is at rest at its plain input line
// (internal/agentsview/held.go). The stand-in claude works on a message with
// WORK-UNTIL-WORD in it until the test releases it, and takes typing while it
// works.

// keepBusy types a message with WORK-UNTIL-WORD into the agent's own pane, so
// it works until release is called, and waits for its row to say so.
func keepBusy(d *Desk, pane, name string) (job string, release func()) {
	d.T.Helper()
	return keepBusyWith(d, pane, name, "first job")
}

func keepBusyWith(d *Desk, pane, name, text string) (job string, release func()) {
	d.T.Helper()
	_, p, ok := agentIn(d, name)
	if !ok {
		d.T.Fatalf("no agent in %s\n%s", name, d.Dump())
	}
	word := fmt.Sprintf("job%d", jobs.Add(1))
	job = "WORK-UNTIL-" + word + " " + text
	d.Tmux("send-keys", "-t", p.ID, "-l", job)
	d.Tmux("send-keys", "-t", p.ID, "Enter")
	waitRow(d, pane, name, "work")
	return job, func() {
		d.T.Helper()
		dir := filepath.Join(d.Home, ".fakeclaude", "release")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			d.T.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, word), nil, 0o644); err != nil {
			d.T.Fatal(err)
		}
	}
}

var jobs atomic.Int64

// holdFor writes text (lines joined with Ctrl+J) as a held message for the
// working agent name.
func holdFor(d *Desk, pane, name string, lines ...string) {
	d.T.Helper()
	act(d, pane, name, "r", "the box that holds", func(s string) bool { return strings.Contains(s, "Hold for "+name) })
	d.WaitText(pane, "the message is held and sent when it is at rest")
	for i, l := range lines {
		if i > 0 {
			d.Keys(pane, "C-j")
		}
		d.Type(pane, l)
	}
	d.WaitText(pane, lines[len(lines)-1])
	d.Keys(pane, "Enter")
	d.WaitText(pane, "Held for "+name+": it is sent when "+name+" is at rest")
}

// countMessage is how many user messages are text, exactly.
func countMessage(d *Desk, text string) int {
	n := 0
	for _, m := range userMessages(d) {
		if m == text {
			n++
		}
	}
	return n
}

// Held while it works, the row shows the pencil, and the message arrives
// exactly, after the job it was working on, once.
func TestHeldWhileWorkingArrivesExactAtRest(t *testing.T) {
	d, pane := open(t)
	name := startAgent(d, pane)
	job, release := keepBusy(d, pane, name)
	holdFor(d, pane, name, "When you are done: run the tests.", "Then tell me what failed.")
	waitRow(d, pane, name, "✎")
	release()
	want := "When you are done: run the tests.\nThen tell me what failed."
	waitMessage(d, want)
	d.WaitText(pane, "Sent the held message to "+name)
	msgs := userMessages(d)
	if len(msgs) != 2 || msgs[0] != job || msgs[1] != want {
		t.Fatalf("messages %q", msgs)
	}
	time.Sleep(3 * time.Second) // a few polls: nothing goes twice
	if n := countMessage(d, want); n != 1 {
		t.Fatalf("sent %d times", n)
	}
}

// r again on the agent opens the held message to change it; what arrives is
// the changed text, and the first version never goes.
func TestHeldEditedBeforeDelivery(t *testing.T) {
	d, pane := open(t)
	name := startAgent(d, pane)
	_, release := keepBusy(d, pane, name)
	holdFor(d, pane, name, "first version")
	act(d, pane, name, "r", "the held message to change", func(s string) bool {
		return strings.Contains(s, "Hold for "+name) && strings.Contains(s, "Ctrl+X drops it") && strings.Contains(s, "> first version")
	})
	d.Type(pane, " edited")
	d.WaitText(pane, "> first version edited")
	d.Keys(pane, "Enter")
	d.WaitText(pane, "Held for "+name)
	release()
	waitMessage(d, "first version edited")
	if n := countMessage(d, "first version"); n != 0 {
		t.Fatalf("the first version went too: %q", userMessages(d))
	}
}

// The agent's box holds a draft of yours when it comes to rest: nothing is
// typed, the message stays held and the status line says why; once the draft
// is cleared it goes, exactly.
func TestHeldRefusedByADraftThenDeliveredOnceCleared(t *testing.T) {
	d, pane := open(t)
	name := startAgent(d, pane)
	_, release := keepBusy(d, pane, name)
	holdFor(d, pane, name, "after your draft")
	_, agent, _ := agentIn(d, name)
	d.Tmux("send-keys", "-t", agent.ID, "-l", "my own draft")
	d.WaitText(agent.ID, "❯ my own draft")
	release()
	waitRow(d, pane, name, "idle")
	d.WaitText(pane, "waits: the agent's input box holds text")
	d.WaitScreen(agent.ID, "the draft alone in the agent's box", func(s string) bool {
		return strings.Contains(s, "❯ my own draft") && !strings.Contains(s, "after your draft")
	})
	if n := countMessage(d, "after your draft"); n != 0 {
		t.Fatalf("sent over the draft: %q", userMessages(d))
	}
	d.Tmux("send-keys", "-t", agent.ID, "C-u") // the draft is cleared
	waitMessage(d, "after your draft")
	d.WaitText(pane, "Sent the held message to "+name)
}

// An agent that comes to rest at a question is not sent the held message;
// once the question is answered and it is at rest, it is.
func TestHeldNotDeliveredAtAQuestion(t *testing.T) {
	d, pane := open(t)
	name := startAgent(d, pane)
	_, agent, _ := agentIn(d, name)
	_, release := keepBusyWith(d, pane, name, "then ask permission")
	holdFor(d, pane, name, "only at the input line")
	release()
	d.WaitText(agent.ID, "Do you want to make this edit")
	time.Sleep(4 * time.Second) // several polls at the question
	if n := countMessage(d, "only at the input line"); n != 0 {
		t.Fatalf("sent at a question: %q", userMessages(d))
	}
	d.Tmux("send-keys", "-t", agent.ID, "1")
	waitMessage(d, "only at the input line")
}

// Quitting Arbor keeps the held message: Arbor opened again shows it and
// sends it once the agent is at rest.
func TestHeldSurvivesQuittingArbor(t *testing.T) {
	d, pane := open(t)
	name := startAgent(d, pane)
	_, release := keepBusy(d, pane, name)
	holdFor(d, pane, name, "kept through the quit")
	d.Keys(pane, "q")
	d.Wait("Arbor to quit", Timeout, func() bool { return !d.HasSession("main") })
	pane = d.StartArbor("main")
	toList(d, pane)
	waitRow(d, pane, name, "✎")
	release()
	waitMessage(d, "kept through the quit")
	if n := countMessage(d, "kept through the quit"); n != 1 {
		t.Fatalf("sent %d times", n)
	}
}

// Two Arbor windows on one home both see the agent come to rest: the held
// message goes once. This is a smoke test: the two windows poll on their own
// clocks and seldom try in the same instant. The proof that one message can't
// go twice is the unit test of the same name in internal/agentsview, which
// runs two sends at once against one held.json.
func TestHeldTwoWindowsSendItOnce(t *testing.T) {
	d, a := open(t)
	name := startAgent(d, a)
	b := d.StartArbor("second")
	toList(d, b)
	waitRow(d, b, name, "idle")
	_, release := keepBusy(d, a, name)
	holdFor(d, a, name, "one copy only")
	waitRow(d, b, name, "✎") // the other window sees it held too
	release()
	waitMessage(d, "one copy only")
	time.Sleep(4 * time.Second) // both windows poll on
	if n := countMessage(d, "one copy only"); n != 1 {
		t.Fatalf("sent %d times: %q", n, userMessages(d))
	}
	sentIn := 0
	for _, p := range []string{a, b} {
		if strings.Contains(d.Screen(p), "Sent the held message to "+name) {
			sentIn++
		}
	}
	if sentIn > 1 {
		t.Errorf("both windows say they sent it")
	}
}

// The agent's pane was left in copy mode: tmux would give the paste to the
// agent but keep Enter for the mode, so the held message waits and the row
// says why; once copy mode is left, it goes, exactly.
func TestHeldWaitsWhileTheAgentsPaneIsInCopyMode(t *testing.T) {
	d, pane := open(t)
	name := startAgent(d, pane)
	_, release := keepBusy(d, pane, name)
	holdFor(d, pane, name, "after copy mode")
	_, agent, _ := agentIn(d, name)
	d.Tmux("copy-mode", "-t", agent.ID)
	release()
	waitRow(d, pane, name, "idle")
	d.WaitText(pane, "copy mode (press q there)")
	time.Sleep(3 * time.Second) // several polls in copy mode
	if n := countMessage(d, "after copy mode"); n != 0 {
		t.Fatalf("sent in copy mode: %q", userMessages(d))
	}
	d.Tmux("send-keys", "-t", agent.ID, "-X", "cancel") // q in copy mode
	waitMessage(d, "after copy mode")
	d.WaitText(pane, "Sent the held message to "+name)
	if n := countMessage(d, "after copy mode"); n != 1 {
		t.Fatalf("sent %d times", n)
	}
}

// A reply you send yourself to a pane in copy mode is refused before
// anything is typed, and your text is given back.
func TestReplyRefusedWhileTheAgentsPaneIsInCopyMode(t *testing.T) {
	d, pane := open(t)
	name := startAgent(d, pane)
	_, agent, _ := agentIn(d, name)
	d.Tmux("copy-mode", "-t", agent.ID)
	act(d, pane, name, "r", "the reply box", func(s string) bool { return strings.Contains(s, "Reply to "+name) })
	d.Type(pane, "not into copy mode")
	d.WaitText(pane, "not into copy mode")
	d.Keys(pane, "Enter")
	d.WaitText(pane, "copy mode (press q there)")
	d.Tmux("send-keys", "-t", agent.ID, "-X", "cancel")
	time.Sleep(2 * time.Second)
	if n := countMessage(d, "not into copy mode"); n != 0 {
		t.Fatalf("typed: %q", userMessages(d))
	}
}
