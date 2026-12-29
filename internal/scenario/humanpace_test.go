package scenario

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// humanGap and slowGap are the times between two keys typed by hand in
// these tests: the tester's 70 ms a key, and a slow typist's 400 ms (the
// tester's rerun found a reply typed at 300 to 500 ms a key outlasting the
// drop's old 5 s cap).
const (
	humanGap = 70 * time.Millisecond
	slowGap  = 400 * time.Millisecond
	thinkGap = 5 * time.Second // a pause to think in the middle of a reply
)

// typeByHand presses each character of text in pane, one send-keys each,
// gap apart.
func typeByHand(d *Desk, pane, text string, gap time.Duration) {
	d.T.Helper()
	for _, r := range text {
		k := string(r)
		if k == " " {
			k = "Space"
		}
		d.Keys(pane, k)
		time.Sleep(gap)
	}
}

// The tester's steps: the moment "Resumed NAME" shows, r
// and a reply typed by hand, then Enter. r missed 3 of 15
// times (the agent was still starting) and the reply ran as list keys: the c
// of "check it" opened the start picker and stopped at the name question.
// Fifteen times here, every other reply typed slowly (slowGap), with the
// stand-in's list held from showing the resumed
// process until the keys are typed (HideFromList), so r always lands on the
// row still starting and is refused: the reply is dropped every time, the
// bottom line says so, and no list key runs, no picker or question opens.
// On d261e2bc this fails on the first try (the c of "check it" opens the
// start picker).
func TestAReplyTypedByHandRightAfterAResumeNeverRunsOnTheList(t *testing.T) {
	d, pane := open(t)
	name, _ := ready(d, pane)
	ready(d, pane) // a second agent, so the list is never empty while name's new process is not listed yet
	dropped := 0
	for try := 1; try <= 15; try++ {
		text, gap := "check it", humanGap
		if try%2 == 0 {
			text, gap = "ready to go then here", slowGap // about 8 s of typing: longer than the old cap
		}
		rest := ""
		if try%3 == 0 { // a person stops to think mid-reply, longer than 3 s; the rest has d y in it
			text, rest = "please wait", " and nobody else"
		}
		pause(d, pane, name)
		selectRow(d, pane, name)
		d.HideFromList(name) // the list has not caught up with the resumed process: its row is "starting"
		d.Keys(pane, "w")
		d.WaitText(pane, "Resumed "+name)
		d.Keys(pane, "r") // the moment it shows
		time.Sleep(gap)
		typeByHand(d, pane, text, gap)
		if rest != "" {
			time.Sleep(thinkGap)
			typeByHand(d, pane, rest, gap)
		}
		d.Keys(pane, "Enter")
		var s, b string
		d.Wait("the bottom line after the reply "+text, Timeout, func() bool {
			s = d.Screen(pane)
			b = bottomLine(s)
			return strings.Contains(s, "Name the agent") || strings.Contains(b, "y/n") || !strings.HasSuffix(b, "to go on")
		})
		switch {
		case strings.Contains(s, "Name the agent") || strings.Contains(b, "y/n"):
			t.Fatalf("try %d: the reply %q ran on the list: %q\n%s", try, text, b, d.Dump())
		case strings.Contains(b, "keys typed after it were dropped"):
			dropped++
			time.Sleep(time.Second) // the owner reads why before the next key (one within typing pace would be dropped too)
		default:
			t.Fatalf("try %d: r right after the resume, on the row still starting, was not refused with the keys behind it dropped: %q (list then: %s)\n%s", try, b, listRows(s), d.Dump())
		}
		d.ShowInList()
		var ok bool
		d.Wait(name+" to run", Timeout, func() bool { _, _, ok = agentIn(d, name); return ok })
		d.Wait(name+" idle on the list", Timeout, func() bool { return rowSaysAfterMark(listRows(d.Screen(pane)), name, "idle") })
		if row := rowOf(d.Screen(pane), name); strings.Contains(row, "paused") {
			t.Fatalf("try %d: the keys paused %s\n%s", try, name, d.Dump())
		}
		if recs := recordsNamed(t, d, name); len(recs) != 1 || strings.HasPrefix(recs[0], "killed") {
			t.Fatalf("try %d: records of %s: %q, want the one it had, running", try, name, recs)
		}
	}
	t.Logf("%d of 15 replies typed by hand right after a resume were dropped with a word", dropped)
}

// The tester's must-fix 2 on PR #192: with two agents of a project paused and
// the third resumed a moment ago (its row still "starting"), w on the
// heading must offer to bring the two back, as main does, never "Pause 1
// agent" with nobody it can pause. Then :restart on the heading right after
// the bring-back asks about the project's agents.
func TestWOnTheHeadingBesideAStartingAgentBringsBackThenRestarts(t *testing.T) {
	d, one := open(t)
	a, _ := ready(d, one)
	b, _ := ready(d, one)
	c, _ := ready(d, one)
	team := []string{a, b, c}
	project := filepath.Base(d.Project)
	headingPane(d, one, project, team, "Will pause:", "Pause 3 agents of "+project)
	d.Keys(one, "y")
	d.WaitText(one, "Paused 3 of 3 agents of "+project)
	slowPolls(t, d) // the second window's list stays behind a resume for seconds
	two := d.StartArbor("second")
	toList(d, two)
	for _, n := range team {
		waitRow(d, two, n, "paused")
	}
	for try := 1; ; try++ {
		selectRow(d, two, c)
		d.Keys(two, "w")
		d.WaitText(two, "Resumed "+c)
		selectHeading(d, two, project, team...)
		starting := strings.Contains(rowOf(d.Screen(two), c), "starting")
		d.Keys(two, "w")
		s := d.WaitScreen(two, "w's answer on the heading", func(s string) bool {
			return strings.Contains(s, "Will bring back:") || strings.Contains(s, "Will pause:") || strings.Contains(bottomLine(s), project)
		})
		if strings.Contains(s, "Will bring back:") {
			if !strings.Contains(s, "Bring back 2 agents of "+project) {
				t.Fatalf("w on the heading: want the bring-back of %s and %s\n%s", a, b, s)
			}
			break
		}
		if starting || !strings.Contains(s, "Pause 1 agent of "+project) {
			t.Fatalf("w on the heading beside a starting %s did not offer the bring-back (starting %v)\n%s", c, starting, d.Dump())
		}
		// The list caught up before the key: c runs, so pausing it is right.
		// Pause it and try again.
		if try == 3 {
			t.Fatalf("the list caught up with the resume before the key three times\n%s", d.Dump())
		}
		d.Keys(two, "y")
		d.WaitText(two, "Paused 1 of 1 agent")
	}
	d.Keys(two, "y")
	d.WaitText(two, "Brought back 2 of ")
	for _, n := range team { // (the bottom line names the skipped one: read the list's rows only)
		d.Wait(n+" idle on the second window's list", Timeout, func() bool { return rowSaysAfterMark(listRows(d.Screen(two)), n, "idle") })
	}
	selectHeading(d, two, project, team...)
	commandUntil(d, two, "restart", "of "+project+"? y/n")
	confirm(d, two, "of "+project+"? y/n")
	d.WaitText(two, "Restarted")
	for _, n := range team {
		waitRow(d, two, n, "idle")
	}
	noCopies(d, team...)
}
