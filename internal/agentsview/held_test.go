package agentsview

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// Held messages (held.go): r on a working agent holds the message, and it
// is sent when the agent is at rest, through the reply's own checks.

const workingClaudeScreen = idleClaudeScreen + "✻ Working (3s · esc to interrupt)\n"

// heldRig is the answer rig with a poll seen, a clock the test moves, and
// nobody typing in any pane.
func heldRig(t *testing.T) (*answerRig, *time.Time) {
	t.Helper()
	r := newAnswerRig(t, workingClaudeScreen)
	r.s.agents.Polled = true
	now := time.Now()
	r.s.agents.Now = func() time.Time { return now }
	r.s.agents.Answer.Held.active = func(context.Context) (map[string]bool, error) { return map[string]bool{}, nil }
	return r, &now
}

// hold writes text as a held message on the rig's working agent: r, the
// text, Enter.
func (r *answerRig) hold(t *testing.T, text string) {
	t.Helper()
	r.setScreens(t, "_7", workingClaudeScreen)
	cmd, _ := r.key("r")
	r.run(t, cmd)
	if !r.s.ReplyOpen() || r.s.agents.Answer.Reply.Hold == holdNone {
		t.Fatalf("no box to hold the message; notice %q", r.h.notice)
	}
	r.typeText(text)
	cmd, _ = r.key("enter")
	r.runHeld(t, cmd)
	r.s.agents.Answer.Held.tried = map[string]time.Time{} // the try right after the hold does not count against the test's own
}

// runHeld runs a held-message command and gives its result to the view; the
// command that follows (a read and a send) is run too, until none is left.
func (r *answerRig) runHeld(t *testing.T, cmd tea.Cmd) []heldMsg {
	t.Helper()
	var out []heldMsg
	for i := 0; cmd != nil && i < 6; i++ {
		msg, ok := cmd().(heldMsg)
		if !ok {
			t.Fatalf("not a held message: %T", msg)
		}
		out = append(out, msg)
		cmd = r.s.handleHeld(msg)
		if msg.kind == heldTried || msg.kind == heldStopped {
			r.s.agents.Answer.Held.reading = false // the read that follows is left to the next tick
			break
		}
	}
	return out
}

// tick stands for a poll: the file is read and one message maybe tried.
func (r *answerRig) tick(t *testing.T) []heldMsg {
	t.Helper()
	return r.runHeld(t, r.s.heldTick())
}

// heldFile is what held.json holds now.
func (r *answerRig) heldFile(t *testing.T) map[string]workspace.HeldMessage {
	t.Helper()
	all, problem := r.h.ws.LoadHeld()
	if problem != "" {
		t.Fatal(problem)
	}
	return all
}

func onlyHeld(t *testing.T, all map[string]workspace.HeldMessage) workspace.HeldMessage {
	t.Helper()
	if len(all) != 1 {
		t.Fatalf("held: %+v", all)
	}
	for _, e := range all {
		return e
	}
	return workspace.HeldMessage{}
}

// r on a working agent opens the box with a header that says it holds;
// Enter writes the message to held.json with the agent as it is, and
// types nothing.
func TestHeldOnAWorkingAgentIsHeldNotTyped(t *testing.T) {
	r, _ := heldRig(t)
	r.setScreens(t, "_7", workingClaudeScreen)
	cmd, _ := r.key("r")
	r.run(t, cmd)
	head := r.s.ReplyLines()
	if !strings.HasPrefix(head[0], "Hold for ") || !strings.Contains(head[0], "(Enter holds, Esc cancels):") || !strings.Contains(head[1], "is working; the message is held") {
		t.Errorf("header %q", head[:3])
	}
	r.typeText("look at the tests")
	cmd, _ = r.key("enter")
	r.runHeld(t, cmd)
	if !strings.HasPrefix(r.h.notice, "Held for ") || !strings.HasSuffix(r.h.notice, " is at rest") {
		t.Errorf("notice %q", r.h.notice)
	}
	e := onlyHeld(t, r.heldFile(t))
	if e.Text != "look at the tests" || e.Agent != "ag" || e.Pane != "%7" || e.PID != 4242 || e.Program != "claude" {
		t.Errorf("held %+v", e)
	}
	if len(r.typed()) != 0 {
		t.Errorf("typed %q", r.typed())
	}
	if held, draft := r.s.HeldOf(r.cursor(t)); !held || draft {
		t.Errorf("HeldOf = %v, %v", held, draft)
	}
	if line := r.s.HeldLine(r.cursor(t)); !strings.HasPrefix(line, "✎ held: look at the tests · sent when ") {
		t.Errorf("line %q", line)
	}
}

func (r *answerRig) cursor(t *testing.T) Row {
	t.Helper()
	row, ok := r.s.CursorRow()
	if !ok {
		t.Fatal("no row")
	}
	return row
}

// At rest the held message goes through the reply's path (the box looked at
// before, the paste, the look again, Enter), and leaves the file.
func TestHeldIsSentAtRestThroughTheReplyPath(t *testing.T) {
	r, _ := heldRig(t)
	r.hold(t, "first line")
	r.setScreens(t, "_7", idleClaudeScreen, idleClaudeScreen, typedClaude("first line"))
	r.tick(t)
	got := r.typed()
	if len(got) != 2 || !strings.Contains(got[0], "first line") || got[1] != "send-keys -t %7 Enter" {
		t.Fatalf("typed %q", got)
	}
	if !strings.HasPrefix(r.h.notice, "Sent the held message to ") {
		t.Errorf("notice %q", r.h.notice)
	}
	if all := r.heldFile(t); len(all) != 0 {
		t.Errorf("still held: %+v", all)
	}
	r.tick(t)
	if len(r.typed()) != 2 {
		t.Errorf("sent twice: %q", r.typed())
	}
}

// The message is marked as being sent by this window before anything is
// typed: no other window can take it.
func TestHeldMarkedSendingBeforeThePaste(t *testing.T) {
	r, _ := heldRig(t)
	r.hold(t, "once only")
	r.setScreens(t, "_7", idleClaudeScreen, idleClaudeScreen, typedClaude("once only"))
	var atPaste map[string]workspace.HeldMessage
	onTake(t, func() { atPaste, _ = r.h.ws.LoadHeld() })
	r.tick(t)
	e := onlyHeld(t, atPaste)
	if e.State != workspace.HeldSending || e.Sender == "" || e.SendingAt.IsZero() {
		t.Errorf("held when the paste began: %+v", e)
	}
	if len(r.typed()) == 0 {
		t.Error("nothing was typed")
	}
}

// onTake runs f between taking a held message and typing it.
func onTake(t *testing.T, f func()) {
	heldTaken = f
	t.Cleanup(func() { heldTaken = func() {} })
}

// Pasted but not sent (the screen never showed it): kept as an unsent
// draft, dim, never sent again by itself; the notice and the row say it may
// be in the agent's box.
func TestHeldLeftInTheBoxIsAnUnsentDraft(t *testing.T) {
	r, now := heldRig(t)
	r.hold(t, "sits there")
	r.setScreens(t, "_7", idleClaudeScreen)
	r.tick(t)
	if !strings.Contains(r.h.notice, "may already have been sent, or may be in ag's input box: look at ag before sending it again") {
		t.Errorf("notice %q", r.h.notice)
	}
	r.assertUnsentDraft(t, now, "may be in ")
}

// assertUnsentDraft checks the one held message is an unsent draft that is
// not tried again, and that the row says why (why) and how to send it again.
func (r *answerRig) assertUnsentDraft(t *testing.T, now *time.Time, why string) {
	t.Helper()
	r.reread(t)
	e := onlyHeld(t, r.heldFile(t))
	if e.State != workspace.HeldInBox || e.Sender != "" {
		t.Errorf("held %+v", e)
	}
	if held, draft := r.s.HeldOf(r.cursor(t)); !held || !draft {
		t.Errorf("HeldOf = %v, %v", held, draft)
	}
	if line := r.s.HeldLine(r.cursor(t)); !strings.Contains(line, why) || !strings.Contains(line, "may already have been sent, or may be in ") || !strings.Contains(line, "before sending it again") {
		t.Errorf("line %q", line)
	}
	pastes := r.pastes()
	*now = now.Add(time.Minute)
	r.setScreens(t, "_7", idleClaudeScreen, idleClaudeScreen, typedClaude(e.Text))
	r.tick(t)
	if r.pastes() != pastes {
		t.Errorf("tried again: %q", r.calls())
	}
}

// reread gives the view held.json as it is now (the read that follows a
// try in the app).
func (r *answerRig) reread(t *testing.T) {
	t.Helper()
	r.s.agents.Answer.Held.All = r.heldFile(t)
}

// pastes counts the paste steps tried (set-buffer or load-buffer).
func (r *answerRig) pastes() int {
	n := 0
	for _, c := range r.calls() {
		if strings.HasPrefix(c, "set-buffer") || strings.HasPrefix(c, "load-buffer") {
			n++
		}
	}
	return n
}

// The paste step itself fails (a tmux error after it may have written):
// the message may be in the box, so it is an unsent draft, not put back.
func TestHeldPasteFailedIsNotSentAgain(t *testing.T) {
	r, now := heldRig(t)
	r.hold(t, "maybe typed")
	r.setScreens(t, "_7", idleClaudeScreen)
	t.Setenv("FAKE_TMUX_FAIL_PASTE", "1")
	r.tick(t)
	if r.pastes() != 1 {
		t.Fatalf("calls %q", r.calls())
	}
	os.Unsetenv("FAKE_TMUX_FAIL_PASTE")
	r.assertUnsentDraft(t, now, "may be in ")
}

// Arbor quits in the middle of the paste (its context is cancelled while
// tmux loads the text): an unsent draft, not put back.
func TestHeldQuitMidPasteIsNotSentAgain(t *testing.T) {
	r, now := heldRig(t)
	long := strings.Repeat("a long instruction ", tmuxdesk.MaxSendBytes/18+10) // goes by load-buffer
	r.putHeld(t, long)
	r.setScreens(t, "_7", idleClaudeScreen)
	t.Setenv("FAKE_TMUX_SLOW_LOAD", "5")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r.s.agents.Ctx = ctx
	onTake(t, func() { time.AfterFunc(300*time.Millisecond, cancel) })
	r.tick(t)
	if r.pastes() != 1 {
		t.Fatalf("calls %q", r.calls())
	}
	os.Unsetenv("FAKE_TMUX_SLOW_LOAD")
	r.s.agents.Ctx = context.Background()
	r.assertUnsentDraft(t, now, "may be in ")
}

// putHeld writes a held message for the rig's agent straight into the file.
func (r *answerRig) putHeld(t *testing.T, text string) workspace.HeldMessage {
	t.Helper()
	row := r.cursor(t)
	e := workspace.HeldMessage{ID: workspace.NewHeldID(), State: workspace.HeldWaiting, Project: row.ProjectID, Agent: "ag", Shown: "s1",
		Program: "claude", Pane: "%7", PID: 4242, Text: text, At: r.s.now().UTC()}
	if _, err := r.h.ws.ChangeHeld(func(all map[string]workspace.HeldMessage) { all[workspace.HeldKey(e.Project, e.Agent)] = e }); err != nil {
		t.Fatal(err)
	}
	return e
}

// Dropped (Ctrl+X) or changed while a send is under way: the person's
// change wins. Before the paste (the stamp right before it finds the mark
// gone) nothing is typed and nothing comes back. During the paste the send
// finishes: one that went says the earlier text was already sent, one left
// in the box says it may be there; nothing comes back either way.
func TestHeldDropOrEditWhileSending(t *testing.T) {
	for _, tc := range []struct {
		name, change string
		during, sent bool
	}{
		{"dropped before the paste", "drop", false, false},
		{"changed before the paste", "edit", false, false},
		{"dropped during the paste, sent", "drop", true, true},
		{"changed during the paste, sent", "edit", true, true},
		{"dropped during the paste, left in the box", "drop", true, false},
		{"changed during the paste, left in the box", "edit", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, now := heldRig(t)
			r.hold(t, "old text")
			cmd, _ := r.key("r") // the box opens on the held message
			if cmd != nil {
				r.run(t, cmd)
			}
			box := r.s.agents.Answer.Reply
			r.s.closeReply()
			if tc.sent || !tc.during {
				r.setScreens(t, "_7", idleClaudeScreen, idleClaudeScreen, typedClaude("old text"))
			} else {
				r.setScreens(t, "_7", idleClaudeScreen) // the look after the paste never shows it
			}
			key := workspace.HeldKey(box.HoldProject, box.Who.Name)
			change := func() { // the person, in another window, while it is sent
				var c tea.Cmd
				if tc.change == "drop" {
					c = r.s.dropHeld(box.Who, key, box.HoldID)
				} else {
					e := workspace.HeldMessage{ID: workspace.NewHeldID(), State: workspace.HeldWaiting, Project: box.HoldProject, Agent: "ag", Shown: "s1",
						Program: "claude", Pane: "%7", PID: 4242, Text: "new text", At: now.UTC()}
					c = r.s.saveHeld(e, true, box.HoldID, box.Who)
				}
				if res := c().(heldMsg); res.err != nil || res.gone {
					t.Errorf("the change: %+v", res)
				}
			}
			if tc.during {
				onStamp(t, change)
			} else {
				onTake(t, change)
			}
			out := r.tick(t)
			onTake(t, func() {})
			onStamp(t, func() {})
			all := r.heldFile(t)
			// A change made during the paste is kept as a draft (the earlier
			// text went, or may have); one made before it is held.
			keptDraft := tc.change == "edit" && tc.during
			switch {
			case tc.change == "drop" && len(all) != 0:
				t.Errorf("came back: %+v", all)
			case tc.change == "edit" && (len(all) != 1 || onlyHeld(t, all).Text != "new text" || onlyHeld(t, all).State != workspace.HeldWaiting):
				t.Errorf("held %+v", all)
			case keptDraft && !strings.HasPrefix(onlyHeld(t, all).Stopped, "the earlier text "):
				t.Errorf("not a draft: %+v", all)
			case tc.change == "edit" && !keptDraft && onlyHeld(t, all).Stopped != "":
				t.Errorf("not held: %+v", all)
			}
			last := out[len(out)-1]
			if last.sent != tc.sent || !last.changed || last.leftInBox != (tc.during && !tc.sent) {
				t.Errorf("result %+v", last)
			}
			if pasted := r.pastes(); pasted != map[bool]int{false: 0, true: 1}[tc.during] {
				t.Errorf("pasted %d: %q", pasted, r.calls())
			}
			switch {
			case keptDraft && tc.sent && r.h.notice != "The earlier text was already sent to ag; your changed text is kept (r to look at it and send it too)":
				t.Errorf("notice %q", r.h.notice)
			case keptDraft && !tc.sent && !strings.HasSuffix(r.h.notice, "; your changed text is kept (r to look at it and send it too)"):
				t.Errorf("notice %q", r.h.notice)
			case tc.sent && !strings.Contains(r.h.notice, "already sent to"):
				t.Errorf("notice %q", r.h.notice)
			case tc.during && !tc.sent && !strings.Contains(r.h.notice, "may already have been sent"):
				t.Errorf("notice %q", r.h.notice)
			case strings.Contains(r.h.notice, "waits"):
				t.Errorf("notice %q", r.h.notice)
			}
			// Later, at rest: only the changed text is ever sent again, once.
			*now = now.Add(time.Minute)
			r.setScreens(t, "_7", idleClaudeScreen, idleClaudeScreen, typedClaude("new text"))
			r.tick(t)
			oldSent, newSent := 0, 0
			for _, c := range r.calls() {
				if strings.HasPrefix(c, "set-buffer") {
					if strings.Contains(c, "old text") {
						oldSent++
					}
					if strings.Contains(c, "new text") {
						newSent++
					}
				}
			}
			if want := map[bool]int{false: 0, true: 1}[tc.during]; oldSent != want {
				t.Errorf("old text typed %d times: %q", oldSent, r.calls())
			}
			want := map[string]int{"drop": 0, "edit": 1}[tc.change]
			if keptDraft {
				want = 0 // only by r, Enter
			}
			if newSent != want {
				t.Errorf("new text typed %d times: %q", newSent, r.calls())
			}
			if !keptDraft {
				return
			}
			// r, Enter on the draft holds it, and then it goes, once.
			cmd, _ = r.key("r")
			if cmd != nil {
				r.run(t, cmd)
			}
			if r.value() != "new text" || r.s.agents.Answer.Reply.Hold != holdEdit {
				t.Fatalf("box %q", r.value())
			}
			r.setScreens(t, "_7", workingClaudeScreen)
			cmd, _ = r.key("enter")
			r.runHeld(t, cmd)
			*now = now.Add(time.Minute)
			r.s.agents.Answer.Held.tried = map[string]time.Time{}
			r.setScreens(t, "_7", idleClaudeScreen, idleClaudeScreen, typedClaude("new text"))
			r.tick(t)
			n := 0
			for _, c := range r.calls() {
				if strings.HasPrefix(c, "set-buffer") && strings.Contains(c, "new text") {
					n++
				}
			}
			if n != 1 {
				t.Errorf("new text typed %d times after r, Enter: %q", n, r.calls())
			}
		})
	}
}

// onStamp runs f right after the stamp before the paste.
func onStamp(t *testing.T, f func()) {
	heldStamped = f
	t.Cleanup(func() { heldStamped = func() {} })
}

// The "sending" stamp is written when the message is marked, and again right
// before the paste: the time a slow check took before it does not count.
func TestHeldStampedAgainRightBeforeThePaste(t *testing.T) {
	r, now := heldRig(t)
	r.hold(t, "slow checks")
	r.setScreens(t, "_7", idleClaudeScreen, idleClaudeScreen, typedClaude("slow checks"))
	var marked, stamped time.Time
	onTake(t, func() {
		marked = onlyHeld(t, r.heldFile(t)).SendingAt
		*now = now.Add(heldStaleAfter / 2) // slow tmux before the paste
	})
	onStamp(t, func() { stamped = onlyHeld(t, r.heldFile(t)).SendingAt })
	start := *now
	r.tick(t)
	if !marked.Equal(start.UTC()) || !stamped.Equal(start.Add(heldStaleAfter/2).UTC()) {
		t.Errorf("marked %v stamped %v (start %v)", marked, stamped, start)
	}
	if !strings.HasPrefix(r.h.notice, "Sent the held message") {
		t.Errorf("notice %q", r.h.notice)
	}
}

// Another window marked the send interrupted before the paste: the stamp
// finds the mark is not this window's, nothing is typed, and (only this send
// could have been it) the message is held again; it goes once, later.
func TestHeldTakenOverBeforeThePasteIsNotTypedAndHeldAgain(t *testing.T) {
	r, now := heldRig(t)
	r.hold(t, "careful")
	r.setScreens(t, "_7", idleClaudeScreen, idleClaudeScreen, typedClaude("careful"))
	onTake(t, func() { r.markInterrupted(t) })
	r.tick(t)
	onTake(t, func() {})
	if r.pastes() != 0 {
		t.Fatalf("typed %q", r.calls())
	}
	if e := onlyHeld(t, r.heldFile(t)); e.State != workspace.HeldWaiting || e.Why != "" {
		t.Errorf("held %+v", e)
	}
	*now = now.Add(time.Minute)
	r.setScreens(t, "_7", idleClaudeScreen, idleClaudeScreen, typedClaude("careful"))
	r.tick(t)
	if r.pastes() != 1 || len(r.heldFile(t)) != 0 {
		t.Errorf("calls %q", r.calls())
	}
}

// markInterrupted does what a window that took the rig's message for stale
// does.
func (r *answerRig) markInterrupted(t *testing.T) {
	t.Helper()
	if _, err := r.h.ws.ChangeHeld(func(all map[string]workspace.HeldMessage) {
		for k, cur := range all {
			cur.State, cur.Sender, cur.SendingAt, cur.Why = workspace.HeldInBox, "", time.Time{}, heldInterrupted
			all[k] = cur
		}
	}); err != nil {
		t.Fatal(err)
	}
}

// Another window marked the send interrupted during the paste, and the send
// went: the draft is removed and the notice says it was sent after all.
func TestHeldMarkedInterruptedButSentIsSettled(t *testing.T) {
	r, _ := heldRig(t)
	r.hold(t, "went after all")
	r.setScreens(t, "_7", idleClaudeScreen, idleClaudeScreen, typedClaude("went after all"))
	onStamp(t, func() { r.markInterrupted(t) })
	r.tick(t)
	if all := r.heldFile(t); len(all) != 0 {
		t.Errorf("held %+v", all)
	}
	if r.h.notice != "Sent the held message to ag after all (it had been marked as interrupted)" {
		t.Errorf("notice %q", r.h.notice)
	}
}

// Two windows find the same stale mark at once: one makes the draft, and
// says so; the other finds it taken.
func TestHeldStaleMarkTakenByOneWindow(t *testing.T) {
	a, now := heldRig(t)
	b, bnow := heldRig(t)
	b.h.ws = a.h.ws
	b.s.agents.Groups = a.s.agents.Groups
	e := a.putHeld(t, "stale")
	if _, err := a.h.ws.ChangeHeld(func(all map[string]workspace.HeldMessage) {
		cur := all[workspace.HeldKey(e.Project, e.Agent)]
		cur.State, cur.Sender, cur.SendingAt = workspace.HeldSending, "dead", now.Add(-heldStaleAfter-time.Second)
		all[workspace.HeldKey(e.Project, e.Agent)] = cur
	}); err != nil {
		t.Fatal(err)
	}
	*bnow = *now
	var cmds []tea.Cmd
	for _, r := range []*answerRig{a, b} {
		cmd := r.s.handleHeld(r.s.heldTick()().(heldMsg))
		if cmd == nil {
			t.Fatal("no fix")
		}
		cmds = append(cmds, cmd)
	}
	var wg sync.WaitGroup
	results := make([]heldMsg, 2)
	for i, cmd := range cmds {
		wg.Add(1)
		go func() { defer wg.Done(); results[i] = cmd().(heldMsg) }()
	}
	wg.Wait()
	if (results[0].note != "") == (results[1].note != "") {
		t.Errorf("results %+v", results)
	}
	if got := onlyHeld(t, a.heldFile(t)); got.State != workspace.HeldInBox || got.Why != heldInterrupted {
		t.Errorf("held %+v", got)
	}
}

// A "sending" stamp later than now (a hand-edited file, a clock set back)
// counts as stale: it does not stay "being sent" forever.
func TestHeldSendingStampInTheFutureIsStale(t *testing.T) {
	r, now := heldRig(t)
	e := r.putHeld(t, "from the future")
	if _, err := r.h.ws.ChangeHeld(func(all map[string]workspace.HeldMessage) {
		cur := all[workspace.HeldKey(e.Project, e.Agent)]
		cur.State, cur.Sender, cur.SendingAt = workspace.HeldSending, "other", now.Add(time.Hour)
		all[workspace.HeldKey(e.Project, e.Agent)] = cur
	}); err != nil {
		t.Fatal(err)
	}
	r.tick(t)
	if got := onlyHeld(t, r.heldFile(t)); got.State != workspace.HeldInBox || got.Why != heldInterrupted {
		t.Errorf("held %+v", got)
	}
}

// A new hold does not replace a message another window held meanwhile: the
// box opens again on the text and says so, the other message shows under the
// row, and Enter again replaces it.
func TestHeldNewHoldDoesNotSilentlyReplaceAnotherWindows(t *testing.T) {
	r, _ := heldRig(t)
	r.setScreens(t, "_7", workingClaudeScreen)
	cmd, _ := r.key("r")
	r.run(t, cmd)
	if r.s.agents.Answer.Reply.Hold != holdNew {
		t.Fatalf("hold %v", r.s.agents.Answer.Reply.Hold)
	}
	r.typeText("mine")
	other := r.putHeld(t, "theirs") // another window, meanwhile
	cmd, _ = r.key("enter")
	r.runHeld(t, cmd)
	if e := onlyHeld(t, r.heldFile(t)); e.ID != other.ID || e.Text != "theirs" {
		t.Fatalf("held %+v", e)
	}
	if !strings.Contains(r.h.notice, "Another window held a message for ag meanwhile") || !r.s.ReplyOpen() || r.value() != "mine" {
		t.Fatalf("notice %q open %v value %q", r.h.notice, r.s.ReplyOpen(), r.value())
	}
	if head := r.s.ReplyLines(); !strings.Contains(head[1], "Enter replaces it") {
		t.Errorf("header %q", head[:3])
	}
	r.reread(t)
	if line := r.s.HeldLine(r.cursor(t)); !strings.Contains(line, "theirs") {
		t.Errorf("line %q", line)
	}
	cmd, _ = r.key("enter")
	r.runHeld(t, cmd)
	if e := onlyHeld(t, r.heldFile(t)); e.Text != "mine" || e.ID == other.ID {
		t.Errorf("held %+v", e)
	}
}

// Missing from the list, then listed again but not the same agent (another
// process): kept back for good, not held again.
func TestHeldGoneThenBackChangedIsFinal(t *testing.T) {
	r, now := heldRig(t)
	r.hold(t, "for the first run")
	sessions := r.s.agents.Sessions
	r.s.agents.Sessions = nil
	r.tick(t)
	r.s.agents.Polls++
	*now = now.Add(time.Minute)
	r.tick(t)
	if e := onlyHeld(t, r.heldFile(t)); !e.Gone {
		t.Fatalf("held %+v", e)
	}
	sessions[0].PID = 4343 // started again
	r.s.agents.Sessions = sessions
	r.s.agents.Polls++
	*now = now.Add(time.Minute)
	r.tick(t)
	if e := onlyHeld(t, r.heldFile(t)); e.Gone || !strings.Contains(e.Stopped, "restarted") {
		t.Errorf("held %+v", e)
	}
	*now = now.Add(time.Minute)
	r.setScreens(t, "_7", idleClaudeScreen, idleClaudeScreen, typedClaude("for the first run"))
	r.tick(t)
	if r.pastes() != 0 {
		t.Errorf("typed %q", r.calls())
	}
}

// An unsent draft (its paste was tried) never comes back by itself, also
// when its agent went missing and is listed again.
func TestHeldUnsentDraftNeverRevives(t *testing.T) {
	r, now := heldRig(t)
	r.hold(t, "sits there")
	r.setScreens(t, "_7", idleClaudeScreen)
	r.tick(t) // pasted, not shown: an unsent draft
	pastes := r.pastes()
	sessions := r.s.agents.Sessions
	r.s.agents.Sessions = nil
	for i := 0; i < 3; i++ {
		r.s.agents.Polls++
		*now = now.Add(time.Minute)
		r.tick(t)
	}
	r.s.agents.Sessions = sessions
	r.s.agents.Polls++
	*now = now.Add(time.Minute)
	r.setScreens(t, "_7", idleClaudeScreen, idleClaudeScreen, typedClaude("sits there"))
	r.tick(t)
	r.tick(t)
	if e := onlyHeld(t, r.heldFile(t)); e.State != workspace.HeldInBox || e.Stopped != "" {
		t.Errorf("held %+v", e)
	}
	if r.pastes() != pastes {
		t.Errorf("typed again: %q", r.calls())
	}
}

// A message found "sending" for longer than heldStaleAfter: the window that
// took it died mid-send. It becomes an unsent draft that says so, and is not
// sent. One marked a moment ago is left alone.
func TestHeldStaleSendingIsAnUnsentDraft(t *testing.T) {
	r, now := heldRig(t)
	e := r.putHeld(t, "taken by a window that died")
	mark := func(at time.Time) {
		if _, err := r.h.ws.ChangeHeld(func(all map[string]workspace.HeldMessage) {
			cur := all[workspace.HeldKey(e.Project, e.Agent)]
			cur.State, cur.Sender, cur.SendingAt = workspace.HeldSending, "another", at
			all[workspace.HeldKey(e.Project, e.Agent)] = cur
		}); err != nil {
			t.Fatal(err)
		}
	}
	mark(now.Add(-heldStaleAfter / 2))
	r.setScreens(t, "_7", idleClaudeScreen, idleClaudeScreen, typedClaude(e.Text))
	r.tick(t)
	if got := onlyHeld(t, r.heldFile(t)); got.State != workspace.HeldSending || r.pastes() != 0 {
		t.Fatalf("held %+v calls %q", got, r.calls())
	}
	r.reread(t)
	if line := r.s.HeldLine(r.cursor(t)); !strings.Contains(line, "being sent now") {
		t.Errorf("line %q", line)
	}
	mark(now.Add(-heldStaleAfter - time.Second))
	r.tick(t)
	if !strings.Contains(r.h.notice, "Arbor was interrupted while sending") {
		t.Errorf("notice %q", r.h.notice)
	}
	r.assertUnsentDraft(t, now, "Arbor was interrupted while sending this")
}

// A clock that stepped back a moment (a stamp a second in the future) is not
// a dead sender; one far in the future still is.
func TestHeldStaleAllowsASmallClockStepBack(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	if heldStale(now.Add(time.Second), now) {
		t.Error("a stamp one second ahead counts as stale")
	}
	if !heldStale(now.Add(time.Minute), now) {
		t.Error("a stamp a minute ahead does not count as stale")
	}
	if heldStale(now.Add(-heldStaleAfter/2), now) || !heldStale(now.Add(-heldStaleAfter-time.Second), now) {
		t.Error("the age rule changed")
	}
}

// The pane is in copy mode: Enter would go to the mode, so nothing is typed
// and the row says why it waits.
func TestHeldWaitsWhileThePaneIsInCopyMode(t *testing.T) {
	r, _ := heldRig(t)
	r.hold(t, "after copy mode")
	r.setScreens(t, "_7", idleClaudeScreen, idleClaudeScreen, typedClaude("after copy mode"))
	t.Setenv("FAKE_TMUX_INMODE", "1")
	r.tick(t)
	if r.pastes() != 0 {
		t.Fatalf("calls %q", r.calls())
	}
	if line := r.s.HeldLine(r.cursor(t)); !strings.Contains(line, "copy mode (press q there)") {
		t.Errorf("line %q", line)
	}
	if e := onlyHeld(t, r.heldFile(t)); e.State != workspace.HeldWaiting || e.Refused != "" {
		t.Errorf("held %+v", e)
	}
}

// Old held messages dropped by the file's limits are said once.
func TestHeldOldOnesDroppedAreSaid(t *testing.T) {
	r, now := heldRig(t)
	old := workspace.HeldMessage{ID: workspace.NewHeldID(), State: workspace.HeldWaiting, Project: "other", Agent: "gone", Program: "claude", Pane: "%9",
		Text: "from last month", At: now.Add(-30 * 24 * time.Hour).UTC()}
	data, err := json.Marshal(map[string]any{"held": map[string]workspace.HeldMessage{workspace.HeldKey(old.Project, old.Agent): old}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(r.h.ws.HeldPath(), data, 0o600); err != nil {
		t.Fatal(err)
	}
	r.hold(t, "new one")
	if !strings.Contains(r.h.notice, "1 old held message was dropped") {
		t.Errorf("notice %q", r.h.notice)
	}
	if e := onlyHeld(t, r.heldFile(t)); e.Text != "new one" {
		t.Errorf("held %+v", e)
	}
}

// The conversation is read again from the session card just before the
// paste: a /clear the poll has not seen yet stops the message.
func TestHeldConversationReadAgainBeforeThePaste(t *testing.T) {
	r, _ := heldRig(t)
	cards := t.TempDir()
	r.s.SetOutsideOps(cards, nil, nil)
	r.s.agents.Sessions[0].SessionID = "conv-1"
	r.hold(t, "for conv-1")
	card := func(conv string) {
		body := `{"pid":4242,"sessionId":"` + conv + `","procStart":"Mon Dec  7 09:00:00 2026"}`
		if err := os.WriteFile(filepath.Join(cards, "4242.json"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	card("conv-2") // a /clear a moment ago
	r.setScreens(t, "_7", idleClaudeScreen, idleClaudeScreen, typedClaude("for conv-1"))
	r.tick(t)
	if r.pastes() != 0 {
		t.Fatalf("calls %q", r.calls())
	}
	if e := onlyHeld(t, r.heldFile(t)); !strings.Contains(e.Stopped, "another conversation") {
		t.Errorf("held %+v", e)
	}
}

// The card agrees: sent.
func TestHeldConversationSameOnTheCardIsSent(t *testing.T) {
	r, _ := heldRig(t)
	cards := t.TempDir()
	r.s.SetOutsideOps(cards, nil, nil)
	r.s.agents.Sessions[0].SessionID = "conv-1"
	r.hold(t, "for conv-1")
	body := `{"pid":4242,"sessionId":"conv-1","procStart":"Mon Dec  7 09:00:00 2026"}`
	if err := os.WriteFile(filepath.Join(cards, "4242.json"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	r.setScreens(t, "_7", idleClaudeScreen, idleClaudeScreen, typedClaude("for conv-1"))
	r.tick(t)
	if r.pastes() != 1 || !strings.HasPrefix(r.h.notice, "Sent the held message") {
		t.Errorf("notice %q calls %q", r.h.notice, r.calls())
	}
}

// The agent's box holds a draft: nothing is typed, the message stays held,
// it is not tried again while the screen is the same, and is sent once the
// draft is gone.
func TestHeldRefusedStaysUntilTheScreenChanges(t *testing.T) {
	r, now := heldRig(t)
	r.hold(t, "after your draft")
	r.setScreens(t, "_7", typedClaude("my draft"))
	r.tick(t)
	if len(r.typed()) != 0 {
		t.Fatalf("typed %q", r.typed())
	}
	if !strings.Contains(r.h.notice, "waits: the agent's input box holds text") {
		t.Errorf("notice %q", r.h.notice)
	}
	e := onlyHeld(t, r.heldFile(t))
	if e.Refused == "" || e.Text != "after your draft" {
		t.Errorf("held %+v", e)
	}
	*now = now.Add(time.Minute)
	before := len(r.calls())
	r.tick(t)
	for _, c := range r.calls()[before:] {
		if !strings.HasPrefix(c, "capture-pane") && !strings.HasPrefix(c, "list-clients") && !strings.Contains(c, "pane_in_mode") {
			t.Errorf("tried again on the same screen: %q", c)
		}
	}
	*now = now.Add(time.Minute)
	r.setScreens(t, "_7", idleClaudeScreen, idleClaudeScreen, typedClaude("after your draft"))
	r.tick(t)
	if got := r.typed(); len(got) != 2 || got[1] != "send-keys -t %7 Enter" {
		t.Errorf("typed %q", got)
	}
}

// One window tries a message at most once in heldRetryGap.
func TestHeldNotTriedAgainSoon(t *testing.T) {
	r, now := heldRig(t)
	r.hold(t, "x")
	r.setScreens(t, "_7", workingClaudeScreen)
	r.tick(t)
	before := len(r.calls())
	*now = now.Add(heldRetryGap / 2)
	r.tick(t)
	if n := len(r.calls()) - before; n != 0 {
		t.Errorf("tried again after %v: %q", heldRetryGap/2, r.calls()[before:])
	}
}

// Not at a question or a menu: only at the plain input line.
func TestHeldNotSentAtAQuestion(t *testing.T) {
	r, now := heldRig(t)
	r.hold(t, "later")
	for _, screen := range []string{permScreen, trustScreen, workingClaudeScreen} {
		*now = now.Add(time.Minute)
		r.setScreens(t, "_7", screen)
		r.tick(t)
		if len(r.typed()) != 0 {
			t.Fatalf("typed at %q: %q", screen, r.typed())
		}
	}
	if e := onlyHeld(t, r.heldFile(t)); e.Text != "later" || e.Refused != "" {
		t.Errorf("held %+v", e)
	}
	if strings.Contains(r.h.notice, "waits") {
		t.Errorf("a question was taken for a refusal: %q", r.h.notice)
	}
}

// While this window's box changes the held message, it is not sent from
// here; and a change whose message was sent meanwhile (by another window) is
// not held: the text is kept for r.
func TestHeldBeingChangedIsNotSentAndAChangeOfASentOneIsKept(t *testing.T) {
	r, now := heldRig(t)
	r.hold(t, "draft one")
	cmd, _ := r.key("r")
	if cmd != nil {
		r.run(t, cmd)
	}
	r.setScreens(t, "_7", idleClaudeScreen, idleClaudeScreen, typedClaude("draft one"))
	r.tick(t)
	if len(r.typed()) != 0 {
		t.Fatalf("sent while its box was open: %q", r.typed())
	}
	*now = now.Add(time.Minute)
	if _, err := r.h.ws.ChangeHeld(func(all map[string]workspace.HeldMessage) { clear(all) }); err != nil {
		t.Fatal(err)
	}
	r.typeText(" changed")
	r.setScreens(t, "_7", workingClaudeScreen)
	cmd, _ = r.key("enter")
	r.runHeld(t, cmd)
	if all := r.heldFile(t); len(all) != 0 {
		t.Errorf("held %+v", all)
	}
	if !strings.Contains(r.h.notice, "dropped or changed meanwhile") || r.s.agents.Answer.Kept == nil || r.s.agents.Answer.Kept.Text != "draft one changed" {
		t.Errorf("notice %q kept %+v", r.h.notice, r.s.agents.Answer.Kept)
	}
}

// Not while the person's cursor is in the agent's pane, nor when Arbor
// can't tell; the row's line says why it waits.
func TestHeldWaitsWhileYouAreInThePane(t *testing.T) {
	r, now := heldRig(t)
	r.hold(t, "not now")
	r.setScreens(t, "_7", idleClaudeScreen)
	r.s.agents.Answer.Held.active = func(context.Context) (map[string]bool, error) { return map[string]bool{"%7": true}, nil }
	r.tick(t)
	if len(r.typed()) != 0 {
		t.Fatalf("typed %q", r.typed())
	}
	if line := r.s.HeldLine(r.cursor(t)); !strings.Contains(line, "waiting: you are in ") {
		t.Errorf("line %q", line)
	}
	*now = now.Add(time.Minute)
	r.s.agents.Answer.Held.active = func(context.Context) (map[string]bool, error) { return nil, errors.New("no server") }
	r.tick(t)
	if len(r.typed()) != 0 {
		t.Fatalf("typed %q", r.typed())
	}
}

// A message older than a day is not sent; it stays, dim, for r, Enter.
func TestHeldOlderThanADayIsNotSent(t *testing.T) {
	r, now := heldRig(t)
	r.hold(t, "yesterday")
	if _, err := r.h.ws.ChangeHeld(func(all map[string]workspace.HeldMessage) {
		for k, e := range all {
			e.At = e.At.Add(-heldMaxAge - time.Minute)
			all[k] = e
		}
	}); err != nil {
		t.Fatal(err)
	}
	r.setScreens(t, "_7", idleClaudeScreen)
	r.tick(t)
	if len(r.typed()) != 0 {
		t.Fatalf("typed %q", r.typed())
	}
	if held, draft := r.s.HeldOf(r.cursor(t)); !held || !draft {
		t.Errorf("HeldOf = %v, %v", held, draft)
	}
	if !strings.Contains(r.h.notice, "older than a day") {
		t.Errorf("notice %q", r.h.notice)
	}
	// r, Enter holds it again, as of now.
	cmd, _ := r.key("r")
	if cmd != nil {
		r.run(t, cmd)
	}
	if r.value() != "yesterday" {
		t.Fatalf("box %q", r.value())
	}
	r.setScreens(t, "_7", workingClaudeScreen)
	cmd, _ = r.key("enter")
	r.runHeld(t, cmd)
	if e := onlyHeld(t, r.heldFile(t)); !e.At.Equal(now.UTC()) {
		t.Errorf("held at %v, not %v", e.At, now.UTC())
	}
}

// An agent restarted (another process) or in another conversation since the
// message was written: it is not sent, kept as a draft r brings back.
func TestHeldNotSentToAChangedAgent(t *testing.T) {
	for _, change := range []string{"restarted", "conversation"} {
		t.Run(change, func(t *testing.T) {
			r, _ := heldRig(t)
			r.s.agents.Sessions[0].SessionID = "conv-1"
			r.hold(t, "for the old one")
			if change == "restarted" {
				r.s.agents.Sessions[0].PID = 4343
			} else {
				r.s.agents.Sessions[0].SessionID = "conv-2"
			}
			r.setScreens(t, "_7", idleClaudeScreen)
			r.tick(t)
			if len(r.typed()) != 0 {
				t.Fatalf("typed %q", r.typed())
			}
			if !strings.Contains(r.h.notice, "was not sent") || !strings.Contains(r.h.notice, "brings it back") {
				t.Errorf("notice %q", r.h.notice)
			}
			e := onlyHeld(t, r.heldFile(t))
			if e.Stopped == "" {
				t.Errorf("held %+v", e)
			}
			r.tick(t)
			if len(r.typed()) != 0 {
				t.Fatalf("typed %q", r.typed())
			}
			cmd, _ := r.key("r")
			if cmd != nil {
				r.run(t, cmd)
			}
			if r.value() != "for the old one" || r.s.agents.Answer.Reply.Hold != holdEdit {
				t.Fatalf("box %q", r.value())
			}
			r.setScreens(t, "_7", workingClaudeScreen)
			cmd, _ = r.key("enter")
			r.runHeld(t, cmd)
			if e := onlyHeld(t, r.heldFile(t)); e.Stopped != "" || e.PID != r.s.agents.Sessions[0].PID || e.Conversation != r.s.agents.Sessions[0].SessionID {
				t.Errorf("held again %+v", e)
			}
		})
	}
}

// An agent that is gone: kept back, not sent. One poll without it is not
// enough (a slow poll, a tmux hiccup); two in a row are. When the same agent
// is listed again, the message is held again by itself.
func TestHeldNotSentToAGoneAgent(t *testing.T) {
	r, now := heldRig(t)
	r.hold(t, "anyone there")
	sessions := r.s.agents.Sessions
	r.s.agents.Sessions = nil
	r.tick(t)
	if e := onlyHeld(t, r.heldFile(t)); e.Stopped != "" {
		t.Errorf("a draft after one poll: %+v", e)
	}
	r.s.agents.Polls++
	*now = now.Add(time.Minute)
	r.tick(t)
	if e := onlyHeld(t, r.heldFile(t)); e.Stopped != "ag is not listed" || !e.Gone {
		t.Errorf("held %+v", e)
	}
	if !strings.Contains(r.h.notice, "waits: ag is not listed; held until it is back") {
		t.Errorf("notice %q", r.h.notice)
	}
	r.reread(t)
	if held, draft := r.s.HeldOf(Row{TmuxName: "ag", ProjectID: onlyHeld(t, r.heldFile(t)).Project}); !held || !draft {
		t.Errorf("HeldOf = %v, %v", held, draft)
	}
	if len(r.typed()) != 0 {
		t.Fatalf("typed %q", r.typed())
	}
	// Back, the same agent: held again, then sent at rest.
	r.s.agents.Sessions = sessions
	r.s.agents.Polls++
	*now = now.Add(time.Minute)
	r.tick(t)
	if e := onlyHeld(t, r.heldFile(t)); e.Stopped != "" || e.Gone {
		t.Errorf("not held again: %+v", e)
	}
	*now = now.Add(time.Minute)
	r.setScreens(t, "_7", idleClaudeScreen, idleClaudeScreen, typedClaude("anyone there"))
	r.tick(t)
	if r.pastes() != 1 {
		t.Errorf("calls %q", r.calls())
	}
}

// r on an agent with a held message opens it to change, the cursor at its
// end; Enter holds the new text; emptying it, or Ctrl+X, drops it.
func TestHeldEditDropAndClear(t *testing.T) {
	r, _ := heldRig(t)
	r.hold(t, "first")
	cmd, _ := r.key("r")
	if cmd != nil {
		r.run(t, cmd)
	}
	if r.value() != "first" || r.s.agents.Answer.Reply.Hold != holdEdit {
		t.Fatalf("box %q hold %v", r.value(), r.s.agents.Answer.Reply.Hold)
	}
	if head := r.s.ReplyLines(); !strings.Contains(head[1], "Ctrl+X drops it") {
		t.Errorf("header %q", head[:3])
	}
	r.typeText(" and more")
	cmd, _ = r.key("enter")
	r.runHeld(t, cmd)
	if e := onlyHeld(t, r.heldFile(t)); e.Text != "first and more" {
		t.Errorf("held %q", e.Text)
	}
	// Ctrl+X drops it.
	r.key("r")
	cmd, _ = r.s.HandleKey(tea.KeyMsg{Type: tea.KeyCtrlX})
	r.runHeld(t, cmd)
	if all := r.heldFile(t); len(all) != 0 || !strings.HasPrefix(r.h.notice, "Nothing held for ") {
		t.Errorf("held %+v notice %q", all, r.h.notice)
	}
	// Emptied and Enter drops it too.
	r.hold(t, "again")
	r.key("r")
	for range "again" {
		r.s.HandleKey(tea.KeyMsg{Type: tea.KeyBackspace})
	}
	cmd, _ = r.key("enter")
	r.runHeld(t, cmd)
	if all := r.heldFile(t); len(all) != 0 || !strings.HasPrefix(r.h.notice, "Nothing held for ") {
		t.Errorf("held %+v notice %q", all, r.h.notice)
	}
	if len(r.typed()) != 0 {
		t.Errorf("typed %q", r.typed())
	}
}

// Ctrl+X does nothing in a box that holds a new message or sends a reply.
func TestHeldCtrlXOnlyInAHeldMessage(t *testing.T) {
	r, _ := heldRig(t)
	r.setScreens(t, "_7", workingClaudeScreen)
	cmd, _ := r.key("r")
	r.run(t, cmd)
	r.typeText("new")
	if cmd, _ := r.s.HandleKey(tea.KeyMsg{Type: tea.KeyCtrlX}); cmd != nil || !r.s.ReplyOpen() || r.value() != "new" {
		t.Errorf("Ctrl+X in a new hold: open=%v value %q", r.s.ReplyOpen(), r.value())
	}
}

// Two windows on one Arbor home try the same held message at once: one
// types it, the other finds it gone; it is typed once.
func TestHeldTwoWindowsSendItOnce(t *testing.T) {
	a, _ := heldRig(t)
	b, _ := heldRig(t) // its fake tmux log and screens are the ones both use now
	b.h.ws = a.h.ws
	b.s.agents.Groups = a.s.agents.Groups // the same project in both windows
	a.log, a.dir = b.log, b.dir
	a.hold(t, "exactly once")
	b.setScreens(t, "_7", idleClaudeScreen)
	cmds := []tea.Cmd{}
	for _, r := range []*answerRig{a, b} {
		read := r.s.heldTick()()
		cmd := r.s.handleHeld(read.(heldMsg))
		if cmd == nil {
			t.Fatalf("no try; notice %q", r.h.notice)
		}
		cmds = append(cmds, cmd)
	}
	var wg sync.WaitGroup
	results := make([]heldMsg, 2)
	for i, cmd := range cmds {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i] = cmd().(heldMsg)
		}()
	}
	wg.Wait()
	pastes := 0
	for _, c := range b.calls() {
		if strings.Contains(c, "paste-buffer") {
			pastes++
		}
	}
	if pastes != 1 {
		t.Errorf("pasted %d times: %+v", pastes, results)
	}
	typed := 0
	for _, res := range results {
		if res.sent || res.leftInBox {
			typed++
		}
	}
	if typed != 1 {
		t.Errorf("results %+v", results)
	}
}

// A Codex agent: held the same way, sent as one line.
func TestHeldToCodexGoesAsOneLine(t *testing.T) {
	r, _ := heldRig(t)
	codexRun(t, r, 555)
	a := &r.s.agents
	a.Sessions, a.TmuxNames, a.TmuxPanes = nil, map[string]string{}, map[string]string{}
	a.CodexPanes = []CodexPane{{Name: "ag", State: CodexWorking, PaneID: "%7", Path: "/w"}}
	r.selectFirst(t)
	idle := "  gpt\n\n› Ask Codex to do anything\n\n  ? for shortcuts\n"
	r.setScreens(t, "_7", "  gpt\n\n• Working (3s • esc to interrupt)\n› Ask Codex to do anything\n")
	cmd, _ := r.key("r")
	r.run(t, cmd)
	if !r.s.ReplyOpen() || r.s.agents.Answer.Reply.Hold != holdNew || !strings.Contains(r.s.ReplyLines()[2], "Codex gets one line") {
		t.Fatalf("open %v lines %q notice %q", r.s.ReplyOpen(), r.s.ReplyLines(), r.h.notice)
	}
	r.typeText("one")
	r.s.HandleKey(tea.KeyMsg{Type: tea.KeyCtrlJ})
	r.typeText("two")
	cmd, _ = r.key("enter")
	r.runHeld(t, cmd)
	a.CodexPanes[0].State = CodexIdle
	r.setScreens(t, "_7", idle, idle, "  gpt\n\n› one two\n\n  ? for shortcuts\n")
	r.tick(t)
	got := r.typed()
	if len(got) != 2 || !strings.Contains(got[0], " -- one two ; if-shell ") || !strings.Contains(got[0], "paste-buffer -p -d -b ") || got[1] != "send-keys -t %7 Enter" {
		t.Errorf("typed %q", got)
	}
}

// codexRun makes the rig's agent a Codex whose pane's foreground process
// group is *group (the run in the pane, tmuxdesk PaneProcess).
func codexRun(t *testing.T, r *answerRig, group int) *int {
	t.Helper()
	t.Setenv("FAKE_TMUX_PANEINFO", "ag\tcodex\t100\tcodex")
	t.Setenv("FAKE_TMUX_OWN", "100") // the pane's process, for "#{pane_id}\t#{pane_pid}"
	g := group
	r.s.desk.ReadJob = func(_ context.Context, pid int) (tmuxdesk.Job, error) {
		return tmuxdesk.Job{PGID: g, TPGID: g, TTY: "ttys001"}, nil
	}
	return &g
}

// A Codex started again in the same pane (another foreground process group)
// is not sent a message held for the one before: kept back as a draft.
func TestHeldNotSentToACodexStartedAgain(t *testing.T) {
	r, now := heldRig(t)
	group := codexRun(t, r, 555)
	a := &r.s.agents
	a.Sessions, a.TmuxNames, a.TmuxPanes = nil, map[string]string{}, map[string]string{}
	a.CodexPanes = []CodexPane{{Name: "ag", State: CodexWorking, PaneID: "%7", Path: "/w"}}
	r.selectFirst(t)
	r.setScreens(t, "_7", "  gpt\n\n• Working (3s • esc to interrupt)\n› Ask Codex to do anything\n")
	cmd, _ := r.key("r")
	r.run(t, cmd)
	r.typeText("for the first run")
	cmd, _ = r.key("enter")
	r.runHeld(t, cmd)
	if e := onlyHeld(t, r.heldFile(t)); e.Process != "100/555" {
		t.Fatalf("held %+v", e)
	}
	*group = 777 // codex quit and was started again from the pane's shell
	*now = now.Add(time.Minute)
	a.CodexPanes[0].State = CodexIdle
	idle := "  gpt\n\n› Ask Codex to do anything\n\n  ? for shortcuts\n"
	r.setScreens(t, "_7", idle)
	r.tick(t)
	if len(r.typed()) != 0 {
		t.Fatalf("typed %q", r.typed())
	}
	if e := onlyHeld(t, r.heldFile(t)); !strings.Contains(e.Stopped, "restarted") {
		t.Errorf("held %+v notice %q", e, r.h.notice)
	}
}

// A held.json others can change is refused whole: nothing in it is sent.
func TestHeldFileOthersCanChangeIsNotSent(t *testing.T) {
	r, _ := heldRig(t)
	r.hold(t, "trust me")
	if err := chmodHeld(r, 0o666); err != nil {
		t.Fatal(err)
	}
	r.setScreens(t, "_7", idleClaudeScreen, idleClaudeScreen, typedClaude("trust me"))
	r.tick(t)
	if len(r.typed()) != 0 {
		t.Fatalf("typed %q", r.typed())
	}
	if !strings.Contains(r.h.notice, "can be changed by others") {
		t.Errorf("notice %q", r.h.notice)
	}
}

func chmodHeld(r *answerRig, mode os.FileMode) error { return os.Chmod(r.h.ws.HeldPath(), mode) }

// A held.json that is a link is not followed: nothing in it is sent and the
// status line says why.
func TestHeldFileThatIsALinkIsNotSent(t *testing.T) {
	r, _ := heldRig(t)
	r.hold(t, "through a link")
	elsewhere := filepath.Join(t.TempDir(), "held.json")
	if err := os.Rename(r.h.ws.HeldPath(), elsewhere); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(elsewhere, r.h.ws.HeldPath()); err != nil {
		t.Fatal(err)
	}
	r.setScreens(t, "_7", idleClaudeScreen, idleClaudeScreen, typedClaude("through a link"))
	r.tick(t)
	if r.pastes() != 0 {
		t.Fatalf("typed %q", r.calls())
	}
	if !strings.Contains(r.h.notice, "is a link, not a plain file") {
		t.Errorf("notice %q", r.h.notice)
	}
}
