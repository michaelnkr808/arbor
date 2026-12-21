package scenario

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Keys that reach Arbor in one burst (the owner works over ssh from a second
// laptop, where a laggy link delivers several keys at once) act as the same
// keys pressed one by one. A user found "j j Enter" on Home opening the
// wrong place: the burst came to Arbor as ONE key "jj", which nothing knew.

// On Home, j j Enter in one burst opens the third place (Projects), not the
// first (the list).
func TestBurstOnHome(t *testing.T) {
	t.Parallel()
	d := New(t, bins)
	pane := d.StartArbor("main")
	d.WaitScreen(pane, "Home", onHome)
	d.Burst(pane, "j", "j", "Enter")
	d.WaitScreen(pane, "the Projects page after j j Enter in one burst", func(s string) bool {
		return strings.Contains(s, "› Projects") && !onList(s)
	})
}

// On the list, a palette word typed in one burst with its Enter runs, and
// j k j Enter in one burst shows the agent one row down.
func TestBurstOnTheList(t *testing.T) {
	d, pane := open(t)
	d.Burst(pane, ":", "guide", "Enter")
	d.WaitScreen(pane, "the Guide after :guide Enter in one burst", func(s string) bool {
		return strings.Contains(s, "› Guide") && !onList(s)
	})
	d.Keys(pane, "Escape")
	d.WaitScreen(pane, "the list after Esc", onList)

	a, b := startAgent(d, pane), startAgent(d, pane)
	upper, lower := a, b
	if s := d.WaitScreen(pane, "both rows", func(s string) bool { return rowOf(s, a) != "" && rowOf(s, b) != "" }); strings.Index(s, " "+b+" ") < strings.Index(s, " "+a+" ") {
		upper, lower = b, a
	}
	want, _, ok := agentIn(d, lower)
	if !ok {
		t.Fatalf("no agent runs in %s\n%s", lower, d.Dump())
	}
	selectRow(d, pane, upper)
	d.Burst(pane, "j", "k", "j", "Enter")
	d.Wait("an agent beside Arbor after j k j Enter in one burst", Timeout, func() bool {
		_, _, ok := agentShownBeside(d, pane)
		return ok
	})
	if shown, _, _ := agentShownBeside(d, pane); shown.PID != want.PID {
		t.Errorf("j k j Enter in one burst on %s showed process %d, want the next row's %s (%d)\n%s", upper, shown.PID, lower, want.PID, d.Dump())
	}
}

// Regression: a reply typed right behind r in one burst ran on
// the list while r looked at the agent's screen (u folded a worktree agent, s
// wrote a setting). Now it goes into the reply box.
func TestBurstReplyBehindR(t *testing.T) {
	d, pane := open(t)
	name := startAgent(d, pane) // in a worktree of its own
	for _, text := range []string{"update it", "say hello"} {
		for start := time.Now(); ; {
			selectRow(d, pane, name)
			d.Burst(pane, "r", text)
			s := d.WaitScreen(pane, "the reply box with "+text+", or the keys dropped", func(s string) bool {
				return strings.Contains(s, "> "+text) || strings.Contains(s, "not taken")
			})
			if strings.Contains(s, "Folding") || strings.Contains(s, "y/n") {
				t.Fatalf("a key of the reply %q ran on the list:\n%s", text, s)
			}
			if strings.Contains(s, "> "+text) {
				break
			}
			// The box did not open and the text was dropped. Only Arbor still
			// seeing the agent at work (its last poll) is worth another try.
			if !strings.Contains(s, "It's working") || time.Since(start) > Timeout {
				t.Fatalf("the reply box did not open for %q:\n%s\n%s", text, s, d.Dump())
			}
			leaveRDidNothing(d, pane) // that r did nothing: Esc ends its state before the next try
			time.Sleep(time.Second)
		}
		d.Keys(pane, "Enter")
		// An agent still at work on the first reply gets the second held,
		// and sent once it is at rest (agentsview/held.go).
		d.WaitScreen(pane, "the reply sent, or held and then sent", func(s string) bool {
			return strings.Contains(s, "Replied to "+name) || strings.Contains(s, "Sent the held message to "+name)
		})
		waitRow(d, pane, name, "idle")
	}
	// Both arrive whole, once each, in the order they were written.
	waitMessage(d, "say hello")
	if msgs := userMessages(d); len(msgs) != 2 || msgs[0] != "update it" || msgs[1] != "say hello" {
		t.Errorf("messages %q", msgs)
	}
	if data, err := os.ReadFile(filepath.Join(d.ArborHome, "settings.json")); err == nil && strings.Contains(string(data), "hide_summaries") {
		t.Errorf("a key of the reply changed a setting:\n%s", data)
	}
}

// Regression: words pasted on the list without bracketed-paste
// markers come as short bursts split by spaces. The whole read is refused; on
// the first try each word ran as keys (an agent shown, the start picker, a
// setting written).
func TestBurstPasteOfWordsOnTheList(t *testing.T) {
	d, pane := open(t)
	startAgent(d, pane)
	d.Burst(pane, "please update the docs and say yes")
	s := d.WaitText(pane, "none was taken")
	if strings.Contains(s, "Start an agent") || len(d.WindowPanes(pane)) != 1 {
		t.Errorf("a key of the paste ran:\n%s", s)
	}
	if data, err := os.ReadFile(filepath.Join(d.ArborHome, "settings.json")); err == nil && strings.Contains(string(data), "hide_summaries") {
		t.Errorf("a key of the paste changed a setting:\n%s", data)
	}
}

// A paste whose first word is one letter ("u please merge it") came as "u",
// a space and the rest: the u ran as a key and folded the agent before the
// rest was refused (the known gap). Now the whole read is refused.
func TestBurstPasteStartingWithALetter(t *testing.T) {
	d, pane := open(t)
	name := startAgent(d, pane) // in a worktree of its own: u folds it
	selectRow(d, pane, name)
	d.Burst(pane, "u please merge it")
	s := d.WaitText(pane, "none was taken")
	if strings.Contains(s, "Folding") || strings.Contains(s, "Fold ") {
		t.Errorf("u of the paste ran as a key:\n%s", s)
	}
	time.Sleep(500 * time.Millisecond)
	if s := d.Screen(pane); strings.Contains(s, "Folding") || strings.Contains(s, "y/n") {
		t.Errorf("u of the paste ran as a key:\n%s", s)
	}
}

// A ":" typed right after the y of a pause opens the command line; it once
// was eaten by the pausing pane (fixed on main before this test; kept so it
// stays fixed).
func TestColonRightAfterThePausesY(t *testing.T) {
	d, pane := open(t)
	name, _ := ready(d, pane)
	act(d, pane, name, "w", "the pause question", func(s string) bool { return strings.Contains(s, "Pause "+name+"?") })
	time.Sleep(800 * time.Millisecond) // read the question
	d.Keys(pane, "y")
	d.Keys(pane, ":")
	d.WaitScreen(pane, "the command line after y then :", func(s string) bool { return paletteShows(s, "") })
	waitRow(d, pane, name, "paused")
}

func TestColonInTheSameReadAsThePausesYIsRefusedOutLoud(t *testing.T) {
	d, pane := open(t)
	name, _ := ready(d, pane)
	act(d, pane, name, "w", "the pause question", func(s string) bool { return strings.Contains(s, "Pause "+name+"?") })
	time.Sleep(800 * time.Millisecond)
	d.Burst(pane, "y", ":")
	d.WaitText(pane, "none was taken")
	if s := d.Screen(pane); !strings.Contains(s, "Pause "+name+"?") || paletteShows(s, "") {
		t.Fatalf("y and : in one read did more than refuse:\n%s", s)
	}
	time.Sleep(time.Second)
	if s := d.Screen(pane); !strings.Contains(s, "none was taken") {
		t.Fatalf("the refusal went away by itself:\n%s", s)
	}
}
