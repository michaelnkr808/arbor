package scenario

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The moments right after something changed an agent (it ended, was paused,
// closed or started again): a key acts on the row the owner saw, or says to
// wait a moment, and the cursor stays in sight.

// cursorLine is the list line that carries the cursor mark, "" for none.
func cursorLine(s string) string {
	for _, l := range strings.Split(s, "\n") {
		if left, _, _ := strings.Cut(l, "││"); strings.Contains(left, "▎") {
			return strings.TrimSpace(left)
		}
	}
	return ""
}

// The agent under the cursor ends (its pane is taken over by a
// shell), its record ends and goes to Recent, and the owner starts the same
// conversation again by hand. No row showed the cursor mark until a key was
// pressed. The cursor follows the ended agent to Recent.
func TestTheCursorFollowsAnEndedAgentToRecent(t *testing.T) {
	d, pane := open(t)
	name, old := ready(d, pane)
	selectRow(d, pane, name)
	_, p, _ := agentIn(d, name)
	d.Tmux("respawn-pane", "-k", "-t", p.ID, "exec bash --norc --noprofile -i")
	d.Wait("the agent to end", Timeout, func() bool { _, _, ok := agentIn(d, name); return !ok })
	waitRecordEnded(t, d, name)
	d.WaitScreen(p.ID, "the shell's prompt", func(s string) bool { return strings.Contains(s, "$") })
	d.Type(p.ID, "claude --resume "+old.SessionID+" --name "+name)
	d.Keys(p.ID, "Enter")
	waitSameConversation(d, name, old)
	s := d.WaitScreen(pane, "Recent on the list", func(s string) bool { return strings.Contains(s, "recent") })
	var line string
	d.Wait("a row with the cursor mark", Budget(5*time.Second), func() bool {
		s = d.Screen(pane)
		line = cursorLine(s)
		return line != ""
	})
	if !strings.Contains(line, "recent") {
		t.Errorf("the cursor is on %q, want Recent's heading\n%s", line, s)
	}
}

// The tester's must-fix 2 on the #192 rerun: in a second window nobody has
// touched, the agent on the start row ends (/exit, typed in its pane). The
// cursor jumped to the live neighbour and w, d, r and :close acted on it at
// once ("Delete NAME? y/n"). The start row follows its agent as a moved
// cursor does: while the list no longer has the agent's row but its record
// has not ended yet, no row is selected and the keys say so; then the cursor
// goes to Recent. No key ever names the neighbour. On 86370195 this fails.
func TestTheStartRowOfAnUntouchedWindowFollowsItsEndedAgent(t *testing.T) {
	d, one := open(t)
	a, _ := ready(d, one)
	b, _ := ready(d, one)
	two := d.StartArbor("second")
	toList(d, two)
	waitRow(d, two, a, "idle")
	waitRow(d, two, b, "idle")
	var start, other string
	d.Wait("the start row's mark in window two", Timeout, func() bool {
		switch line := cursorLine(d.Screen(two)); {
		case strings.Contains(line, a):
			start, other = a, b
		case strings.Contains(line, b):
			start, other = b, a
		}
		return start != ""
	})
	_, p, _ := agentIn(d, start)
	d.Type(p.ID, "/exit")
	d.Keys(p.ID, "Enter")
	d.Wait(start+" to end", Timeout, func() bool { _, _, ok := agentIn(d, start); return !ok })
	keys := []struct{ press, acted string }{
		{"w", "Pause " + other}, {"d", "Delete " + other}, {"r", "Reply to " + other}, {":close", "Close " + other},
	}
	deadline := time.Now().Add(Timeout)
	for round := 0; ; round++ {
		s := d.Screen(two)
		if line := cursorLine(s); strings.Contains(line, other) {
			t.Fatalf("round %d: the cursor jumped to the neighbour %s: %q\n%s", round, other, line, d.Dump())
		}
		k := keys[round%len(keys)]
		if k.press == ":close" {
			d.Keys(two, ":")
			d.Type(two, "close")
			d.Keys(two, "Enter")
		} else {
			d.Keys(two, k.press)
		}
		time.Sleep(400 * time.Millisecond)
		if s := d.Screen(two); strings.Contains(s, k.acted) {
			t.Fatalf("round %d: %s acted on the neighbour %s\n%s", round, k.press, other, d.Dump())
		}
		d.Keys(two, "Escape")
		time.Sleep(200 * time.Millisecond)
		if line := cursorLine(d.Screen(two)); strings.Contains(line, "recent") && round >= len(keys) {
			break // followed to Recent, after each key was tried at least once
		}
		if time.Now().After(deadline) {
			t.Fatalf("the cursor never reached Recent\n%s", d.Dump())
		}
	}
	waitRecordEnded(t, d, start)
}

// Two windows: w in window two on an agent window one has just
// paused, before window two's next poll, said "Arbor has no record of that
// agent". It says window two's list has not caught up yet, and pauses
// nothing else. Polls
// are 10 s apart here, so window two is behind for a while after the pause;
// when it caught up anyway (a poll landed between), the agent is resumed and
// the pause made again.
func TestWInASecondWindowRightAfterAPauseSaysToWait(t *testing.T) {
	d, one := open(t)
	name, _ := ready(d, one)
	slowPolls(t, d)
	two := d.StartArbor("second")
	toList(d, two)
	waitRow(d, two, name, "idle")
	for try := 1; ; try++ {
		selectRow(d, one, name)
		selectRow(d, two, name)
		d.Keys(one, "w")
		confirm(d, one, "Pause "+name+"?")
		d.WaitText(one, "Paused "+name)
		if row := rowOf(d.Screen(two), name); strings.Contains(row, "idle") {
			break // window two is behind: the case to test
		}
		if try == 5 {
			t.Fatalf("window two caught up with the pause before the key five times\n%s", d.Dump())
		}
		selectRow(d, one, name)
		d.Keys(one, "w")
		d.WaitText(one, "Resumed "+name)
		waitRow(d, one, name, "idle")
		waitRow(d, two, name, "idle")
	}
	d.Keys(two, "w") // once, before window two's next poll
	s := d.WaitScreen(two, "w's answer", func(s string) bool {
		b := bottomAndCursor(s)
		return strings.Contains(b, "moment") || strings.Contains(b, "caught up") || strings.Contains(b, "no record") || strings.Contains(b, "Resum") || strings.Contains(b, "Pause ")
	})
	if b := bottomAndCursor(s); !strings.Contains(b, "has not caught up yet, so w did nothing") {
		t.Errorf("w in window two right after the pause in window one: %q, want a word that its list has not caught up yet\n%s", b, s)
	}
}

// slowPolls sets the Agents poll to its longest (10 s) for the Arbor
// windows started from now on.
func slowPolls(t *testing.T, d *Desk) {
	t.Helper()
	path := filepath.Join(d.ArborHome, "settings.json")
	settings := map[string]any{}
	if data, err := os.ReadFile(path); err == nil {
		if err := json.Unmarshal(data, &settings); err != nil {
			t.Fatal(err)
		}
	}
	settings["poll_seconds"] = 10
	data, err := json.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

// Keys that reach Arbor in one read (one tmux
// send-keys call) behind r, d, w or :close never change an agent on their
// own: r and a reply, d y, w y, :close and Enter, on an agent's row and on
// its row right after a resume.
func TestKeysInOneReadChangeNoAgent(t *testing.T) {
	d, pane := open(t)
	name, _ := ready(d, pane)
	same := func(what string, before Agent) {
		t.Helper()
		time.Sleep(1500 * time.Millisecond)
		if s := d.Screen(pane); strings.Contains(s, "Reply to") || strings.Contains(bottomLine(s), "y/n") {
			d.Keys(pane, "Escape") // the reply box or the question the keys opened
		}
		a, _, ok := agentIn(d, name)
		if !ok || a.PID != before.PID {
			t.Fatalf("%s changed %s (was pid %d, now %+v, running %v)\n%s", what, name, before.PID, a, ok, d.Dump())
		}
		if row := rowOf(d.Screen(pane), name); strings.Contains(row, "paused") {
			t.Fatalf("%s paused %s\n%s", what, name, d.Dump())
		}
	}
	for _, keys := range [][]string{{"rready"}, {"dy"}, {"wy"}, {":close", "Enter"}} {
		before, _, _ := agentIn(d, name)
		selectRow(d, pane, name)
		d.Burst(pane, keys...)
		same(strings.Join(keys, " "), before)
	}
	pause(d, pane, name)
	selectRow(d, pane, name)
	d.Keys(pane, "w")
	d.WaitText(pane, "Resumed "+name)
	d.Burst(pane, "rready") // the instant the resume is done
	d.Burst(pane, "dy")
	var now Agent
	d.Wait(name+" to run again", Timeout, func() bool {
		var ok bool
		now, _, ok = agentIn(d, name)
		return ok
	})
	same("keys right after the resume", now)
	if recs := recordsNamed(t, d, name); len(recs) != 1 || strings.HasPrefix(recs[0], "killed") {
		t.Errorf("records of %s after the keys: %q, want the one it had, running", name, recs)
	}
}
