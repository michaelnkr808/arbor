package claudecode

import (
	"os"
	"testing"
)

// The real table lists this test's own process (on Linux too: ps -A, not
// the BSD -ax that leaves out session leaders under procps).
func TestProcessCommandsListsThisProcess(t *testing.T) {
	text, err := psTable()
	if err != nil {
		t.Skip("no ps here:", err)
	}
	mine := ""
	for _, p := range parsePSTable(text) {
		if p.pid == os.Getpid() {
			mine = p.command
		}
	}
	if mine == "" {
		t.Fatalf("pid %d not in the table", os.Getpid())
	}
	commands, err := ProcessCommands()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, c := range commands {
		found = found || c == mine
	}
	if !found {
		t.Fatalf("%q not listed", mine)
	}
}
