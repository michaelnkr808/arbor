package claudecode

import (
	"errors"
	"reflect"
	"testing"
)

// A table shaped like the real one, in no particular pid order (real ps output
// is not sorted). Claude is 100 (group 100). 101 is a helper in Claude's group
// with a child of its own. 110 is a shell wrapper in its own group whose child
// is sleep. 120 is an own-group child with no child. 200 is another Claude
// with its own background command (210), which is not counted.
const bgTable = `  300    50   300 vim notes.txt
  211   210   210 make
  210   200   210 /bin/zsh -c eval 'make'
  200    50   200 claude --resume def
  120   100   120 /usr/local/bin/npm run dev
  111   110   110 sleep 300
  110   100   110 /bin/zsh -c source ~/.claude/shell-snapshots/snapshot-1.sh && eval 'sleep 300'
  102   101   100 node /opt/mcp-helper.js
  101   100   100 node /opt/mcp-server.js
  100    50   100 claude --resume abc
    1     0     1 /sbin/launchd
`

func TestBackgroundCommandsFindsOwnGroupChildrenOnly(t *testing.T) {
	got, err := backgroundCommandsIn(bgTable, 100)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"sleep", "npm"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	got, err = backgroundCommandsIn(bgTable, 200)
	if err != nil || !reflect.DeepEqual(got, []string{"make"}) {
		t.Errorf("other claude: %v %v", got, err)
	}
}

func TestBackgroundCommandsNoneWhenOnlyHelpers(t *testing.T) {
	got, err := backgroundCommandsIn("  100 50 100 claude\n  101 100 100 node x.js\n", 100)
	if err != nil || len(got) != 0 {
		t.Errorf("got %v %v", got, err)
	}
}

func TestBackgroundCommandsCantTellWhenThePidIsMissingOrPSFails(t *testing.T) {
	if _, err := backgroundCommandsIn(bgTable, 999); err == nil {
		t.Error("a pid not in the table gave no error")
	}
	old := psTable
	defer func() { psTable = old }()
	psTable = func() (string, error) { return "", errors.New("boom") }
	if _, err := BackgroundCommands(100); err == nil {
		t.Error("a ps failure gave no error")
	}
	psTable = func() (string, error) { return bgTable, nil }
	if got, err := BackgroundCommands(100); err != nil || len(got) != 2 {
		t.Errorf("through psTable: %v %v", got, err)
	}
	if _, err := BackgroundCommands(0); err == nil {
		t.Error("pid 0 gave no error")
	}
}

// Claude is listed first but has a middle pid; the process with the smallest
// pid (listed second) has a different group. A pointer to Claude's line taken
// before sorting would land on that other process after the sort, and the
// helper in Claude's group (300) would then be counted.
func TestBackgroundCommandsWithAnUnsortedTable(t *testing.T) {
	table := `  500    50   500 claude
  100     1   100 /usr/sbin/cron
  300   500   500 uv run mcp
  700   500   700 /bin/zsh -c eval 'sleep 1'
  701   700   700 sleep 1
`
	got, err := backgroundCommandsIn(table, 500)
	if err != nil || !reflect.DeepEqual(got, []string{"sleep"}) {
		t.Errorf("got %v %v", got, err)
	}
}

func TestBackgroundCommandsCantTellWhenPSFailsWithOutput(t *testing.T) {
	old := psTable
	defer func() { psTable = old }()
	psTable = func() (string, error) { return bgTable, errors.New("exit status 1") }
	if got, err := BackgroundCommands(100); err == nil {
		t.Errorf("a failed ps with partial output was believed: %v", got)
	}
}
