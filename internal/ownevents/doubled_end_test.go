package ownevents

import (
	"os"
	"strings"
	"testing"
)

func TestAnEndWrittenTwiceIsOneEnd(t *testing.T) {
	end := row(2, reporterPID, Failed, mine)
	l, err := Parse([]byte(row(0, reporterPID, Begin) + end + end + row(3, reporterPID, Started, mine) + row(4, reporterPID, Finished, mine)))
	if err != nil {
		t.Fatal(err)
	}
	if ends := l.Ends(mine); len(ends) != 2 || !ends[0].Failed || ends[1].Failed {
		t.Errorf("ends %+v, want one failed and one finished", ends)
	}
}

func TestTheReporterWritesNoLineTwiceWhenItShortensItsFile(t *testing.T) {
	node := nodeProgram(t)
	for _, turns := range []int{500, 900} {
		var events []sent
		for range turns {
			events = append(events, turn("started", mine), turn("succeeded", mine))
		}
		data, err := os.ReadFile(runReporter(t, node, events))
		if err != nil {
			t.Fatal(err)
		}
		lines, seen := strings.SplitAfter(strings.TrimSpace(string(data)), "\n"), map[string]bool{}
		if len(lines) >= 2*turns {
			t.Fatalf("%d turns: the file was never shortened", turns)
		}
		for _, l := range lines {
			if seen[l] {
				t.Errorf("%d turns: written twice: %s", turns, l)
			}
			seen[l] = true
		}
	}
}
