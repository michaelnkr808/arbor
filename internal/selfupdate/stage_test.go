package selfupdate

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/testkit"
)

const stageHelper = "ARBOR_TEST_STAGE_HELPER"

func TestStageHelper(t *testing.T) {
	path := os.Getenv(stageHelper)
	if path == "" {
		t.Skip("run by the tests below")
	}
	r := testkit.NewRelease(t, "0.2.0", []byte(testkit.ReleaseScript("0.2.0")))
	r.Set(func(r *testkit.Release) { r.Hold[testkit.ReleaseArchive()] = true })
	u := &Updater{Install: Detect("0.1.0", Mark, "0.1.0", false, path), Home: t.TempDir(), From: r.Server.URL, Client: r.Server.Client()}
	go func() {
		for len(r.Requests()) < 3 {
			time.Sleep(5 * time.Millisecond)
		}
		os.Stdout.WriteString("downloading\n")
	}()
	_ = u.Update(t.Context(), "0.2.0")
}

func beside(t *testing.T, u *Updater) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Dir(u.Install.Path))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func downloading(t *testing.T, u *Updater) (stage string, kill func()) {
	t.Helper()
	was := beside(t, u)
	cmd := exec.Command(os.Args[0], "-test.run=^TestStageHelper$")
	cmd.Env = append(os.Environ(), stageHelper+"="+u.Install.Path)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	ended := false
	kill = func() {
		if !ended {
			ended = true
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	}
	t.Cleanup(kill)
	for lines := bufio.NewScanner(out); lines.Scan(); {
		if lines.Text() == "downloading" {
			for _, name := range beside(t, u) {
				if !slices.Contains(was, name) {
					return name, kill
				}
			}
			break
		}
	}
	t.Fatal("the other Arbor never got to its download")
	return "", nil
}

func TestTheNextLookClearsWhatAKilledUpdateLeft(t *testing.T) {
	u, _ := newRelease(t, "0.2.0")
	stage, kill := downloading(t, u)
	kill()
	if !slices.Contains(beside(t, u), stage) {
		t.Fatal("the kill left nothing, so this proves nothing")
	}
	if _, err := u.Look(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	onlyTheOldArbor(t, u)
}

func TestALookLeavesTheFolderAnotherArborDownloadsInto(t *testing.T) {
	u, _ := newRelease(t, "0.2.0")
	stage, kill := downloading(t, u)
	if _, err := u.Look(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(beside(t, u), stage) {
		t.Fatal("the folder of a running update is gone")
	}
	kill()
	if _, err := u.Look(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	onlyTheOldArbor(t, u)
}

func TestALookClearsNothingElseBesideArbor(t *testing.T) {
	u, _ := newRelease(t, "0.2.0")
	dir := filepath.Dir(u.Install.Path)
	outside := t.TempDir()
	keep := []string{"arbor", ".arbor-update-", ".arbor-update-notes", ".arbor-update-12x", ".arbor-install.123456", "arbor-update-123", ".arbor-update-1234", ".arbor-update-5678"}
	for _, name := range keep[1:6] {
		if err := os.Mkdir(filepath.Join(dir, name), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, ".arbor-update-1234"), []byte("a file"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, ".arbor-update-5678")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "mine"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, ".arbor-update-999"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := u.Look(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	slices.Sort(keep)
	if got := beside(t, u); !slices.Equal(got, keep) {
		t.Errorf("left %q, want %q", got, keep)
	}
	if _, err := os.Stat(filepath.Join(outside, "mine")); err != nil {
		t.Error(err)
	}
}
