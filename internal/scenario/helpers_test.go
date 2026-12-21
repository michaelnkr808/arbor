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

var nameLine = regexp.MustCompile(`Name: (\S+)`)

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
	for start := time.Now(); ; {
		command(d, pane, cmd)
		var s string
		d.Wait(fmt.Sprintf("%q after :%s", want, cmd), Timeout, func() bool {
			s = d.Screen(pane)
			return strings.Contains(s, want) || strings.Contains(s, busyNote) || strings.Contains(s, bgNote)
		})
		if strings.Contains(s, want) {
			return
		}
		if time.Since(start) > Timeout {
			d.T.Fatalf(":%s kept saying the agent works\n%s", cmd, d.Dump())
		}
		time.Sleep(time.Second)
	}
}

// selectRow moves the list cursor onto the agent name's row. It first waits
// for the row to be drawn (Arbor lists a process only once its poll has
// seen it, seconds after it started on a busy machine), then presses j or k
// toward it, one key at a time, each time waiting until the cursor row itself
// has moved (a key that must move the cursor is waited for as long as any
// other wait: a busy Arbor draws late). A change of the bottom line is no
// answer to the key: a question closing late changes it too, and a second key
// pressed on that change overshoots the row. It presses nothing while a y/n
// question is open. A failure lists every look at the list.
func selectRow(d *Desk, pane, name string) {
	d.T.Helper()
	start := time.Now()
	var trace []string
	note := func(what, s string) {
		trace = append(trace, fmt.Sprintf("%6dms %s %s", time.Since(start).Milliseconds(), what, listRows(s)))
	}
	fail := func(why string) {
		d.T.Helper()
		d.T.Fatalf("could not put the cursor on %s (%s); seen:\n%s\n%s", name, why, strings.Join(trace, "\n"), d.Dump())
	}
	for press := 0; ; press++ {
		var s string
		deadline := time.Now().Add(Timeout)
		for {
			s = d.Screen(pane)
			if rowOf(s, name) != "" && !questionOpen(s) || !time.Now().Before(deadline) {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		note("look", s)
		if strings.Contains(rowOf(s, name), "▎") {
			return
		}
		key := towardRow(s, name)
		switch {
		case rowOf(s, name) == "":
			fail("its row is not on the list")
		case questionOpen(s):
			fail("a question stayed open: " + bottomLine(s))
		case press == 40:
			fail("40 presses did not reach it")
		}
		before := cursorIndex(s)
		d.Keys(pane, key)
		deadline = time.Now().Add(Timeout)
		for time.Now().Before(deadline) && cursorIndex(d.Screen(pane)) == before {
			time.Sleep(20 * time.Millisecond)
		}
		note("after "+key, d.Screen(pane))
	}
}

func cursorIndex(s string) int {
	for i, l := range strings.Split(s, "\n") {
		left, _, _ := strings.Cut(l, "││")
		if !strings.HasPrefix(strings.TrimSpace(left), "╭") && strings.Contains(left, "▎") {
			return i
		}
	}
	return -1
}

func questionOpen(s string) bool {
	b := bottomLine(s)
	return strings.Contains(b, "y/n") || strings.Contains(b, "n cancels")
}

func towardRow(s, name string) string {
	cursor, best := -1, -1
	var rows []int
	for i, l := range strings.Split(s, "\n") {
		left, _, _ := strings.Cut(l, "││")
		if strings.HasPrefix(strings.TrimSpace(left), "╭") {
			continue
		}
		if strings.Contains(left, "▎") {
			cursor = i
		}
		if strings.Contains(left, " "+name+" ") {
			rows = append(rows, i)
		}
	}
	if cursor < 0 {
		return "j"
	}
	for _, r := range rows {
		if best < 0 || abs(r-cursor) < abs(best-cursor) {
			best = r
		}
	}
	if best > cursor {
		return "j"
	}
	return "k"
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// listRows is the list side of an Arbor screen, its non-empty rows joined by " / ".
func listRows(s string) string {
	var rows []string
	for _, l := range strings.Split(s, "\n") {
		left, _, ok := strings.Cut(l, "││")
		if !ok {
			continue
		}
		if r := strings.Join(strings.Fields(strings.Trim(strings.TrimSpace(left), "│")), " "); r != "" {
			rows = append(rows, r)
		}
	}
	return strings.Join(rows, " / ")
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

const notTaken = "That key was not taken:"

const readTheRefusal = 400 * time.Millisecond

func answerAlone(d *Desk, pane, key, what string, ok func(string) bool) string {
	d.T.Helper()
	d.Keys(pane, key)
	if s := d.WaitScreen(pane, what+" after "+key, func(s string) bool { return ok(s) || strings.Contains(s, notTaken) }); ok(s) {
		return s
	}
	time.Sleep(readTheRefusal)
	return d.Press(pane, key, what+" (pressed again, alone)", ok)
}

// notMapped is Arbor's word for an agent whose pane its poll has not matched
// yet (for a moment right after a start or a restart).
const notMapped = "can't tell which pane"

// waitRefusals are the bottom-line refusals of a key pressed in the moment
// right after a change (an agent still starting, a list still catching up),
// each of which is over once the list catches up: agentsview StartingWords
// and replyNotYet, app rowBehind and rowChanged, and the list-changed
// refusal of a key pressed right after the cursor moved on its own
// (agentsview CursorJumped).
var waitRefusals = []string{"did nothing; try again in a moment", "did nothing; the list updates by itself in a moment", "has not caught up yet, so", "so r did nothing", "The list changed; look again", "r did nothing", "Esc to go on"}

// leaveRDidNothing ends the "r did nothing" state after a refused r, as the
// bottom line tells the owner: Esc, then a moment (keys right behind the Esc
// are ignored too). In that state every other key is ignored.
func leaveRDidNothing(d *Desk, pane string) {
	d.T.Helper()
	inState := func(s string) bool { // the line can wrap: its end is "to go on"
		b := bottomLine(s)
		return strings.Contains(b, "r did nothing") || strings.HasSuffix(b, "to go on")
	}
	if !inState(d.Screen(pane)) {
		return
	}
	d.Keys(pane, "Escape")
	d.WaitScreen(pane, "the end of r did nothing", func(s string) bool { return !inState(s) })
	time.Sleep(700 * time.Millisecond)
}

// isWaitRefusal reports whether bottom line b is one of waitRefusals.
func isWaitRefusal(b string) bool {
	for _, w := range waitRefusals {
		if strings.Contains(b, w) {
			return true
		}
	}
	return false
}

// sameRefusalAgain is how long the bottom line must stay the very refusal it
// showed before a key for that to count as the key's own answer: a key that
// acted changes the bottom line (a question, a box, a notice) well within it.
const sameRefusalAgain = 1500 * time.Millisecond

// bottomLine is the bottom line of an Arbor screen.
func bottomLine(s string) string {
	lines := strings.Split(strings.TrimRight(s, "\n "), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

// saysWait reports whether screen s says to press the key again: the pane
// is not matched yet (notMapped), or the bottom line changed since the key
// was pressed (before) to one of waitRefusals. A refusal left from an
// earlier step is not an answer to this key (pressing again on it could
// undo a first w or Enter), unless the key was pressed on that same refusal
// and the line stayed it for sameRefusalAgain (waited, since the press): the
// key was refused the same way again.
func saysWait(s, before string, waited time.Duration) bool {
	if strings.Contains(s, notMapped) {
		return true
	}
	b := bottomLine(s)
	if b == before {
		return isWaitRefusal(b) && waited >= sameRefusalAgain
	}
	return isWaitRefusal(b)
}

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
	for start := time.Now(); ; {
		selectRow(d, pane, name)
		before := bottomLine(d.Screen(pane))
		d.Keys(pane, key)
		pressed := time.Now()
		var s string
		deadline := pressed.Add(Timeout)
		for time.Now().Before(deadline) {
			if s = look(); ok(s) {
				return s
			}
			if saysWait(s, before, time.Since(pressed)) && time.Since(start) < Timeout {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		if !saysWait(s, before, time.Since(pressed)) || time.Since(start) > Timeout {
			d.T.Fatalf("pressed %q, waiting for %s; seen:\n%s\n%s", key, what, strings.Join(seen, "\n"), d.Dump())
		}
		time.Sleep(time.Second)
		if s = look(); ok(s) {
			return s // the last press did it after all
		}
		leaveRDidNothing(d, pane)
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

func openCommandLine(d *Desk, pane string) {
	d.T.Helper()
	d.Press(pane, "c", "the start picker", func(s string) bool { return strings.Contains(s, "Start an agent") })
	d.Press(pane, "j", "the More line", func(s string) bool { return strings.Contains(s, "More") })
	d.Keys(pane, "Enter")
	s := d.WaitText(pane, "Command", "claude")
	steps := -1
	for _, l := range strings.Split(s, "\n") {
		switch {
		case strings.Contains(l, "Identity: "):
			steps = 1
		case steps > 0 && strings.Contains(l, "Command"):
			for i := 0; i <= steps; i++ {
				d.Keys(pane, "j")
			}
			return
		case steps > 0 && strings.TrimSpace(strings.Trim(l, "│ ")) != "":
			steps++
		}
	}
	d.T.Fatalf("no Identity and Command lines in the picker:\n%s", s)
}
