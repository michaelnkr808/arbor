package scenario

import (
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/testkit"
)

func TestTheNextLookClearsWhatAnArborKilledInADownloadLeft(t *testing.T) {
	t.Parallel()
	d, arbor, r := releaseDesk(t)
	r.Set(func(r *testkit.Release) { r.Hold[testkit.ReleaseArchive()] = true })
	pane := d.StartArbor("main")
	d.WaitText(pane, updateOffer)
	time.Sleep(time.Second)
	d.Press(pane, "y", "the download", func(s string) bool { return strings.Contains(s, "Getting Arbor 0.2.0. Ctrl+C stops it") })
	left := func() int {
		found, err := filepath.Glob(filepath.Join(filepath.Dir(arbor), ".arbor-update-*", "*.tar.gz"))
		if err != nil {
			t.Fatal(err)
		}
		return len(found)
	}
	d.Wait("the download's folder", Timeout, func() bool { return left() == 1 })
	pid, err := strconv.Atoi(d.Tmux("display-message", "-p", "-t", pane, "#{pane_pid}"))
	if err != nil || pid < 2 {
		t.Fatalf("Arbor's process: %d, %v", pid, err)
	}
	if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	d.Wait("Arbor to be gone", Timeout, func() bool { return !d.HasSession("main") })
	if left() != 1 {
		t.Fatal("the kill left nothing, so this proves nothing")
	}
	pane = d.StartArbor("main")
	d.WaitText(pane, updateOffer)
	d.Press(pane, ":", "the command line", func(s string) bool { return strings.Contains(s, ":█") })
	d.Type(pane, "update")
	d.Keys(pane, "Enter")
	d.Wait("the old folder to go", Timeout, func() bool { return left() == 0 })
	noUpdateLeftovers(t, arbor)
}
