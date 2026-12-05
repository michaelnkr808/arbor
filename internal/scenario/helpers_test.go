package scenario

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"
)

// onHome reports whether the screen is Home. Home's look changes, so this
// only looks for its one stable word: the row that opens the agents list.
func onHome(s string) bool {
	return strings.Contains(strings.ToLower(s), "agents") && !onList(s)
}

// onList reports whether the screen is the list (its title line).
func onList(s string) bool { return strings.Contains(s, "╭ arbor ·") }

// open makes a desk, starts Arbor on it and goes from Home to the list.
func open(t *testing.T) (*Desk, string) {
	t.Helper()
	t.Parallel()
	d := New(t, bins)
	pane := d.StartArbor("main")
	toList(d, pane)
	return d, pane
}

// toList waits for Arbor to draw in pane and, when it opened on Home, presses
// Enter once, the instant Home is drawn, and waits for the list. (Arbor opens
// on Home the first time; reopened, it opens on the list.)
func toList(d *Desk, pane string) {
	d.T.Helper()
	if s := d.WaitScreen(pane, "Home or the list", func(s string) bool { return onHome(s) || onList(s) }); onList(s) {
		return
	}
	d.Keys(pane, "Enter")
	d.WaitScreen(pane, "the list after Enter on Home", onList)
}

var nameLine = regexp.MustCompile(`Name \([^)]*\): (\S+)`)

// startAgent starts an agent from the list with c and the suggested choices,
// waits until it runs and its row is on the list, and returns its name.
func startAgent(d *Desk, pane string) string {
	d.T.Helper()
	before := len(d.Agents())
	d.Press(pane, "c", "the start picker", func(s string) bool { return strings.Contains(s, "Start an agent") })
	s := d.Press(pane, "Enter", "the name question", func(s string) bool { return nameLine.MatchString(s) })
	name := nameLine.FindStringSubmatch(s)[1]
	d.Keys(pane, "Enter")
	d.Wait("agent "+name+" to run", Timeout, func() bool { return len(d.Agents()) > before && d.HasSession(name) })
	waitRow(d, pane, name, "idle")
	return name
}

// agentIn is the stand-in running in the pane of session name, if any.
func agentIn(d *Desk, session string) (Agent, Pane, bool) {
	for _, p := range d.Panes() {
		if p.Session != session {
			continue
		}
		for _, a := range d.Agents() {
			if a.PID == p.PID || childOf(a.PID, p.PID) {
				return a, p, true
			}
		}
	}
	return Agent{}, Pane{}, false
}

// rowOf is the list line of the agent name ("" when it has none). An agent
// that needs you has two rows (one under "needs you" too): the one with the
// cursor is returned when the cursor is on either.
func rowOf(screen, name string) string {
	row := ""
	for _, l := range strings.Split(screen, "\n") {
		left, _, _ := strings.Cut(l, "││")
		if strings.HasPrefix(strings.TrimSpace(left), "╭") || !strings.Contains(left, " "+name+" ") {
			continue // the title line names the agent the right side shows
		}
		if strings.Contains(left, "▎") {
			return left
		}
		row = left
	}
	return row
}

// command types a palette command (":close") in Arbor's pane.
func command(d *Desk, pane, cmd string) {
	d.T.Helper()
	d.Press(pane, ":", "the palette", func(s string) bool { return paletteShows(s, "") })
	d.Type(pane, cmd)
	d.WaitScreen(pane, "the palette to show :"+cmd, func(s string) bool { return paletteShows(s, cmd) })
	d.Keys(pane, "Enter")
}

// paletteShows reports whether the bottom line is the palette (":" and the
// typed text, then its cursor block) holding text.
func paletteShows(s, text string) bool {
	lines := strings.Split(strings.TrimRight(s, "\n "), "\n")
	return strings.TrimSpace(lines[len(lines)-1]) == ":"+text+"█"
}

// busyNote is what Arbor says when an agent it was asked to stop is working,
// and bgNote when it has not yet read the agent's processes (right after the
// agent was started again by hand).
const (
	busyNote = "working right now"
	bgNote   = "can't check its background commands"
)

// commandUntil runs a palette command until Arbor shows want. Arbor refuses
// to stop an agent it last saw working; its next poll sees it idle, so the
// command is given again then, as the owner would.
func commandUntil(d *Desk, pane, cmd, want string) {
	d.T.Helper()
	for try := 0; ; try++ {
		command(d, pane, cmd)
		var s string
		d.Wait(fmt.Sprintf("%q after :%s", want, cmd), Timeout, func() bool {
			s = d.Screen(pane)
			return strings.Contains(s, want) || strings.Contains(s, busyNote) || strings.Contains(s, bgNote)
		})
		if strings.Contains(s, want) {
			return
		}
		if try == 10 {
			d.T.Fatalf(":%s kept saying the agent works\n%s", cmd, d.Dump())
		}
		time.Sleep(time.Second)
	}
}

// selectRow moves the list cursor onto the agent name's row (j and k).
func selectRow(d *Desk, pane, name string) {
	d.T.Helper()
	for try := 0; try < 12; try++ {
		s := d.Screen(pane)
		if strings.Contains(rowOf(s, name), "▎") {
			return
		}
		key := "j"
		if try >= 6 {
			key = "k"
		}
		before := bottomAndCursor(s)
		d.Keys(pane, key)
		// The cursor row moves (or, at the end of the list, nothing does).
		for end := time.Now().Add(time.Second); time.Now().Before(end) && bottomAndCursor(d.Screen(pane)) == before; {
			time.Sleep(20 * time.Millisecond)
		}
	}
	d.T.Fatalf("could not put the cursor on %s\n%s", name, d.Dump())
}

// waitRow waits until the row of name contains every one of words.
func waitRow(d *Desk, pane, name string, words ...string) string {
	d.T.Helper()
	var row string
	d.Wait(fmt.Sprintf("the row of %s to say %q", name, words), Timeout, func() bool {
		row = rowOf(d.Screen(pane), name)
		if row == "" {
			return false
		}
		for _, w := range words {
			if !strings.Contains(row, w) {
				return false
			}
		}
		return true
	})
	return row
}

// tellAgent types a message straight into the agent's own pane, as if the
// owner typed it there.
func tellAgent(d *Desk, session, text string) {
	d.T.Helper()
	_, p, ok := agentIn(d, session)
	if !ok {
		d.T.Fatalf("no agent runs in session %s\n%s", session, d.Dump())
	}
	d.Type(p.ID, text)
	d.Keys(p.ID, "Enter")
}

// reply sends text to the agent on the cursor's row with r, and waits for its
// answer in the agent's pane.
func reply(d *Desk, pane, name, text string) {
	d.T.Helper()
	selectRow(d, pane, name)
	act(d, pane, name, "r", "the reply box", func(s string) bool { return strings.Contains(s, "Reply to "+name) })
	d.Type(pane, text) // the instant the box is drawn
	d.WaitText(pane, "> "+text)
	d.Keys(pane, "Enter")
	d.Wait("the agent's answer to "+text, Timeout, func() bool {
		_, p, ok := agentIn(d, name)
		if !ok {
			_, p, ok = agentShownBeside(d, pane)
		}
		return ok && strings.Contains(d.Screen(p.ID), "ok: "+text)
	})
	// Arbor has seen the answer (its row quotes it) and the agent idle.
	d.WaitText(pane, "ok: "+text)
	waitRow(d, pane, name, "idle")
}

// agentShownBeside is the stand-in shown beside the Arbor of pane (in the
// same window), if any.
func agentShownBeside(d *Desk, arbor string) (Agent, Pane, bool) {
	var window string
	for _, p := range d.Panes() {
		if p.ID == arbor {
			window = p.Window
		}
	}
	for _, p := range d.Panes() {
		if p.Window != window || p.ID == arbor {
			continue
		}
		for _, a := range d.Agents() {
			if a.PID == p.PID {
				return a, p, true
			}
		}
	}
	return Agent{}, Pane{}, false
}

// confirm answers Arbor's y/n question with y once it is asked.
func confirm(d *Desk, pane, question string) {
	d.T.Helper()
	d.WaitText(pane, question)
	d.Keys(pane, "y") // once, the instant the question is drawn
	d.WaitScreen(pane, "y to answer "+question, func(s string) bool { return !strings.Contains(s, question) })
}

// notMapped is Arbor's word for an agent whose pane its poll has not matched
// yet (for a moment right after a start or a restart).
const notMapped = "can't tell which pane"

// act puts the cursor on the agent name, presses key and waits for ok. While
// Arbor still says it can't tell the agent's pane (its poll has not caught
// up), the key is pressed again, as the owner would. A failure lists every
// bottom line and cursor row seen meanwhile.
func act(d *Desk, pane, name, key, what string, ok func(string) bool) string {
	d.T.Helper()
	var seen []string
	look := func() string {
		s := d.Screen(pane)
		if k := bottomAndCursor(s); len(seen) == 0 || seen[len(seen)-1] != k {
			seen = append(seen, k)
		}
		return s
	}
	for try := 0; ; try++ {
		selectRow(d, pane, name)
		d.Keys(pane, key)
		var s string
		deadline := time.Now().Add(Timeout)
		for time.Now().Before(deadline) {
			if s = look(); ok(s) {
				return s
			}
			if strings.Contains(s, notMapped) && try < 20 {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		if !strings.Contains(s, notMapped) || try >= 20 {
			d.T.Fatalf("pressed %q, waiting for %s; seen:\n%s\n%s", key, what, strings.Join(seen, "\n"), d.Dump())
		}
		time.Sleep(time.Second)
		if s = look(); ok(s) {
			return s // the last press did it after all
		}
	}
}

// bottomAndCursor is the bottom line of an Arbor screen and the list row the
// cursor is on.
func bottomAndCursor(s string) string {
	lines := strings.Split(s, "\n")
	cur := ""
	for _, l := range lines {
		if left, _, _ := strings.Cut(l, "││"); strings.Contains(left, "▎") {
			cur = strings.TrimSpace(left)
		}
	}
	return strings.TrimSpace(lines[len(lines)-1]) + " | " + cur
}

// show puts the agent name beside Arbor with Enter on its row.
func show(d *Desk, pane, name string) Agent {
	d.T.Helper()
	selectRow(d, pane, name)
	var shown Agent
	act(d, pane, name, "Enter", name+" beside Arbor", func(string) bool {
		a, _, ok := agentShownBeside(d, pane)
		shown = a
		return ok && len(d.WindowPanes(pane)) == 2
	})
	return shown
}
