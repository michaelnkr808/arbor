//go:build arbor_bgprint

package claudecode

import (
	"fmt"
	"os"
	"strconv"
	"testing"
)

// TestPrintBackgroundCommands prints, for the Claude process whose pid is in
// ARBOR_BG_PID, what BackgroundCommands answers with the real ps, then one
// more look of its own: every direct child in a group of its own with its
// age, its verdict (counted, own watcher, gone on the second reading, or young
// and not read again because an older one answered) and its command line. Built only with the arbor_bgprint tag.
func TestPrintBackgroundCommands(t *testing.T) {
	pid, err := strconv.Atoi(os.Getenv("ARBOR_BG_PID"))
	if err != nil || pid <= 1 {
		t.Fatal("set ARBOR_BG_PID to the pid of a running claude")
	}
	names, err := BackgroundCommands(pid)
	if err != nil {
		fmt.Printf("answer: can't tell (%v)\n", err)
	} else {
		fmt.Printf("answer: %d background command(s) %q\n", len(names), names)
	}
	look, err := lookTwice(pid)
	if err != nil {
		fmt.Printf("look: can't tell (%v)\n", err)
		return
	}
	counted := map[int]bool{}
	for _, c := range look.counted() {
		counted[c.pid] = true
	}
	fmt.Printf("look: %d child(ren) in a group of their own, read again: %v\n", len(look.first), look.readAgain)
	for _, c := range look.first {
		verdict := "counted"
		switch {
		case c.watcher:
			verdict = "own watcher"
		case counted[c.pid]:
		case look.readAgain:
			verdict = "gone on the second reading"
		default:
			verdict = "young, not read again: an older one answered"
		}
		age := "age unknown"
		if c.age >= 0 {
			age = "age " + c.age.String()
		}
		fmt.Printf("child %d %s (%s, %s): %s\n", c.pid, c.name, age, verdict, c.command)
	}
}
