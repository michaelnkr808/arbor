package scenario

import (
	"encoding/pem"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/testkit"
)

func releaseBuild(t *testing.T, version string) string {
	t.Helper()
	out := filepath.Join(t.TempDir(), "arbor")
	cmd := exec.Command("go", "build", "-trimpath", "-buildvcs=false", "-tags", "arbor_scenario", "-ldflags", "-s -w -X main.version="+version+" -X main.channel=download", "-o", out, "./cmd/arbor")
	cmd.Dir, cmd.Env = "../..", append(os.Environ(), "CGO_ENABLED=0")
	if said, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, said)
	}
	return out
}

func releaseDesk(t *testing.T) (*Desk, string, *testkit.Release) {
	t.Helper()
	next, err := os.ReadFile(releaseBuild(t, "0.2.0"))
	if err != nil {
		t.Fatal(err)
	}
	r := testkit.NewRelease(t, "0.2.0", next)
	mine := bins
	mine.Dir = filepath.Dir(releaseBuild(t, "0.1.0"))
	for _, name := range []string{"claude", "osascript", "notify-send"} {
		if err := os.Symlink(filepath.Join(bins.Dir, name), filepath.Join(mine.Dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	d := New(t, mine)
	cert := filepath.Join(d.Root, "cert.pem")
	if err := os.WriteFile(cert, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: r.Server.Certificate().Raw}), 0o600); err != nil {
		t.Fatal(err)
	}
	d.env = append(d.env, "ARBOR_SCENARIO_UPDATE_FROM="+r.Server.URL, "ARBOR_SCENARIO_UPDATE_CERT="+cert)
	return d, filepath.Join(mine.Dir, "arbor"), r
}

const updateOffer = "Arbor 0.2.0 is out. y update, n skip"

func installedVersion(t *testing.T, d *Desk, arbor string) string {
	t.Helper()
	cmd := exec.Command(arbor, "--version")
	cmd.Env = d.env
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(out))
}

func noUpdateLeftovers(t *testing.T, arbor string) {
	t.Helper()
	left, err := filepath.Glob(filepath.Join(filepath.Dir(arbor), ".arbor-update-*"))
	if err != nil || len(left) != 0 {
		t.Errorf("left beside arbor: %v, %v", left, err)
	}
}

func TestArborUpdatesItselfAndReopensInItsPane(t *testing.T) {
	t.Parallel()
	d, arbor, _ := releaseDesk(t)
	pane := d.StartArbor("main")
	d.WaitText(pane, updateOffer)
	toList(d, pane)
	name := startAgent(d, pane)
	pid := d.Tmux("display-message", "-p", "-t", pane, "#{pane_pid}")
	d.Press(pane, "~", "Home with the offer", func(s string) bool { return strings.Contains(s, updateOffer) })
	time.Sleep(time.Second)
	d.Keys(pane, "y")
	d.WaitText(pane, "Updated to Arbor 0.2.0. Quit and reopen other Arbor windows")
	if now := d.Tmux("display-message", "-p", "-t", pane, "#{pane_pid}"); now != pid {
		t.Errorf("Arbor's process was %s and is %s", pid, now)
	}
	if got := installedVersion(t, d, arbor); got != "arbor 0.2.0" {
		t.Errorf("installed: %q", got)
	}
	noUpdateLeftovers(t, arbor)
	if runtime.GOOS == "darwin" {
		if said, err := exec.Command("/usr/bin/codesign", "--verify", "--strict", "--verbose=2", arbor).CombinedOutput(); err != nil {
			t.Errorf("the signature after the swap: %v\n%s", err, said)
		}
	}
	if s := d.Screen(pane); strings.Contains(s, "is out") {
		t.Errorf("the new Arbor offers itself:\n%s", s)
	}
	toList(d, pane)
	waitRow(d, pane, name, "idle")
	d.Keys(pane, "q")
	d.Wait("Arbor to quit", Timeout, func() bool { return d.Screen(pane) == "" || !strings.Contains(d.Screen(pane), "arbor ·") })
}

func TestCtrlCDuringTheUpdateKeepsArborOpenAndOld(t *testing.T) {
	t.Parallel()
	d, arbor, r := releaseDesk(t)
	r.Set(func(r *testkit.Release) { r.Hold[testkit.ReleaseArchive()] = true })
	pane := d.StartArbor("main")
	d.WaitText(pane, updateOffer)
	time.Sleep(time.Second)
	d.Press(pane, "y", "the download", func(s string) bool { return strings.Contains(s, "Getting Arbor 0.2.0. Ctrl+C stops it") })
	d.Press(pane, "C-c", "the stop", func(s string) bool {
		return strings.Contains(s, "Stopped. Arbor 0.1.0 stays as it was") && strings.Contains(s, updateOffer)
	})
	if got := installedVersion(t, d, arbor); got != "arbor 0.1.0" {
		t.Errorf("installed: %q", got)
	}
	noUpdateLeftovers(t, arbor)
	time.Sleep(time.Second)
	d.Press(pane, "n", "the skip", func(s string) bool { return strings.Contains(s, "Arbor 0.2.0 is skipped; :update brings it back") })
	d.Press(pane, ":", "the command line", func(s string) bool { return strings.Contains(s, ":█") })
	d.Type(pane, "update")
	d.Press(pane, "Enter", "the offer again", func(s string) bool { return strings.Contains(s, updateOffer) })
}
