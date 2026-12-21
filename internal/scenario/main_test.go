package scenario

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// bins are the programs every scenario runs, built once by TestMain.
var bins Bins

const binsEnv = "ARBOR_SCENARIO_BINS"

// TestMain builds Arbor and the stand-in claude once for all scenarios. A
// machine without tmux skips the whole suite and says so, except on CI
// (CI set), where a missing tmux fails it.
func TestMain(m *testing.M) {
	if spec := os.Getenv(WatchdogEnv); spec != "" {
		os.Exit(RunWatchdog(spec))
	}
	repo, err := filepath.Abs("../..")
	if err != nil {
		panic(err)
	}
	if _, err := exec.LookPath("tmux"); err != nil && os.Getenv("CI") == "" {
		fmt.Fprintln(os.Stderr, "scenario suite skipped: tmux is not installed")
		os.Exit(0)
	}
	var b Bins
	done := func() {}
	if dir := os.Getenv(binsEnv); dir != "" {
		b, err = BinsIn(dir)
	} else {
		b, done, err = Build(repo)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "scenario suite not run:", err)
		os.Exit(1)
	}
	bins = b
	flag.Parse()
	var limit time.Duration
	if f := flag.Lookup("test.timeout"); f != nil {
		limit, _ = f.Value.(flag.Getter).Get().(time.Duration)
	}
	machine, err := LookAtMachine(b.Tmux())
	if err != nil {
		fmt.Fprintln(os.Stderr, "scenario suite not run: could not measure the machine:", err)
		done()
		os.Exit(1)
	}
	SetBudget(machine.Factor(BudgetLimit(limit)))
	fmt.Fprintf(os.Stderr, "scenario waits x%.2f: ps of %d processes took %s, a tmux round trip %s, load %.1f on %d cores; a wait lasts up to %s\n",
		budgetFactor, machine.Processes, machine.PS.Round(time.Millisecond), machine.Tmux.Round(100*time.Microsecond), machine.Load, machine.Cores, Timeout.Round(time.Second))
	code := m.Run()
	done()
	os.Exit(code)
}
