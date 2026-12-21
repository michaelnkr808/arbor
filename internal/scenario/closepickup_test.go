package scenario

import (
	"os"
	"strings"
	"testing"
)

func flatScreen(d *Desk, pane string) string {
	return strings.Join(strings.Fields(d.Screen(pane)), " ")
}

func TestACloseCutByAQuitIsToldOnceAndPickedUpWithoutASecondClose(t *testing.T) {
	d, pane := open(t)
	name, old := ready(d, pane)
	selectRow(d, pane, name)
	closeAgent(d, pane, name)
	d.WaitText(pane, "Typed /close into "+name)
	d.Keys(pane, "q")
	d.WaitText(pane, "Quit anyway? y/n")
	d.Keys(pane, "y")
	d.Wait("Arbor to quit", Timeout, func() bool { return !d.HasSession("main") })
	d.Wait("/close to finish in "+name, Timeout, func() bool {
		data, _ := os.ReadFile(transcriptOf(d, old))
		return strings.Contains(string(data), "Memory: saved")
	})
	waitIdle := func(p string) { waitRow(d, p, name, "idle") }

	one := d.StartArbor("main")
	two := d.StartArbor("second")
	toList(d, one)
	toList(d, two)
	waitIdle(one)
	waitIdle(two)
	want := "The close of " + name + " was cut short when Arbor quit: its /close finished. :close " + name + " picks it up"
	told := ""
	d.Wait("a window to tell of the cut close", Timeout, func() bool {
		for _, p := range []string{one, two} {
			if strings.Contains(flatScreen(d, p), want) {
				told = p
				return true
			}
		}
		return false
	})
	other := one
	if told == one {
		other = two
	}

	commandUntil(d, told, "close "+name, "Close "+name+"?")
	if s := flatScreen(d, told); !strings.Contains(s, "without typing /close again") {
		t.Fatalf("the question is not the pick-up's:\n%s", d.Screen(told))
	}
	confirm(d, told, "Close "+name+"?")
	waitNewConversation(d, name, old)
	d.WaitText(told, "Closed "+name)
	if data, _ := os.ReadFile(transcriptOf(d, old)); strings.Count(string(data), `"content":"/close"`) != 1 {
		t.Errorf("/close was not typed exactly once into the old conversation:\n%s", data)
	}
	d.Wait("the finished pick-up to leave nothing to tell", Timeout, func() bool {
		_, err := os.Stat(d.ArborHome + "/close-journal.json")
		return os.IsNotExist(err)
	})
	if strings.Contains(flatScreen(d, other), "cut short") {
		t.Errorf("both windows told of the cut close:\n%s", d.Screen(other))
	}
	if n := strings.Count(d.dayLog(200), "was cut short when Arbor quit"); n != 1 {
		t.Errorf("the day log tells of the cut close %d times, want once:\n%s", n, d.dayLog(40))
	}
	noCopies(d, name)
}
