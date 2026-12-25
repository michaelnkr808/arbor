package setupscan

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func standInPath(t *testing.T, names ...string) func(string) (string, error) {
	t.Helper()
	dir := t.TempDir()
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\nexit 97\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir)
	return exec.LookPath
}

func TestHowToInstallTmuxOnEachSystem(t *testing.T) {
	for _, c := range []struct {
		name, goos string
		root       bool
		there      []string
		command    string
		hint       string
	}{
		{"mac with homebrew", "darwin", false, []string{"brew", "sudo"}, "brew install tmux", ""},
		{"mac without homebrew", "darwin", false, []string{"sudo"}, "", "install Homebrew from https://brew.sh, then run: brew install tmux"},
		{"mac with a linux manager", "darwin", false, []string{"apt", "sudo"}, "", "install Homebrew from https://brew.sh, then run: brew install tmux"},
		{"apt", "linux", false, []string{"apt", "sudo"}, "sudo apt install tmux", ""},
		{"apt as root", "linux", true, []string{"apt", "sudo"}, "apt install tmux", ""},
		{"apt without sudo", "linux", false, []string{"apt"}, "", "as root, run: apt install tmux"},
		{"dnf", "linux", false, []string{"dnf", "sudo"}, "sudo dnf install tmux", ""},
		{"dnf as root", "linux", true, []string{"dnf"}, "dnf install tmux", ""},
		{"pacman", "linux", false, []string{"pacman", "sudo"}, "sudo pacman -S tmux", ""},
		{"pacman as root", "linux", true, []string{"pacman"}, "pacman -S tmux", ""},
		{"zypper", "linux", false, []string{"zypper", "sudo"}, "sudo zypper install tmux", ""},
		{"zypper as root", "linux", true, []string{"zypper"}, "zypper install tmux", ""},
		{"apk", "linux", false, []string{"apk", "sudo"}, "sudo apk add --update-cache tmux", ""},
		{"apk as root", "linux", true, []string{"apk"}, "apk add --update-cache tmux", ""},
		{"linux with none of them", "linux", false, []string{"sudo"}, "", "install tmux with your system's package manager"},
		{"another system", "freebsd", false, []string{"apt", "brew", "sudo"}, "", "install tmux with your system's package manager"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := HowToInstallTmux(c.goos, c.root, standInPath(t, c.there...))
			if strings.Join(got.Command, " ") != c.command {
				t.Errorf("command %q, want %q", got.Command, c.command)
			}
			want := c.hint
			if want == "" {
				want = c.command
			}
			if got.Hint != want {
				t.Errorf("hint %q, want %q", got.Hint, want)
			}
		})
	}
}

func TestTheInstallListIsNotChangedByItsReader(t *testing.T) {
	look := standInPath(t, "apt")
	HowToInstallTmux("linux", true, look).Command[0] = "changed"
	if got := HowToInstallTmux("linux", true, look).Command; !slices.Equal(got, []string{"apt", "install", "tmux"}) {
		t.Errorf("%q", got)
	}
}

func TestTheChecklistNamesTheSameTmuxCommand(t *testing.T) {
	for _, have := range [][]string{{"brew", "apt", "sudo"}, {"apt"}, nil} {
		w := newWorld(t)
		w.have["tmux"] = false
		for _, name := range have {
			w.have[name] = true
		}
		sys := w.sys()
		want := HowToInstallTmux(runtime.GOOS, os.Geteuid() == 0, sys.LookPath).Hint
		for _, q := range Scan(sys).Requirements {
			if q.Name == "tmux" && (q.Status != Missing || q.Fix != want) {
				t.Errorf("with %q: %+v, want the fix %q", have, q, want)
			}
		}
	}
}

func TestTmuxTooOld(t *testing.T) {
	for said, want := range map[string]bool{
		"tmux 1.8": true, "tmux 2.9a\n": true, "tmux 3.0a": true, "tmux 3.1c": true,
		"tmux 3.2": false, "tmux 3.2a": false, "tmux 3.2-rc3": false, "tmux 3.6b\n": false, "tmux 3.10": false, "tmux 4.0": false,
		"tmux next-3.1": true, "tmux next-3.7": false, "tmux master": false, "tmux openbsd-7.4": false, "": false, "nonsense 1.0": false,
	} {
		if got := TmuxTooOld(said); got != want {
			t.Errorf("%q: too old %v, want %v", said, got, want)
		}
	}
}

func TestTheChecklistSaysATmuxIsTooOld(t *testing.T) {
	for said, status := range map[string]Status{"tmux 3.1c": Broken, "tmux 3.2a": Ready} {
		w := newWorld(t)
		sys := w.sys()
		run := sys.Run
		sys.Run = func(bin string, args ...string) (string, error) {
			if filepath.Base(bin) == "tmux" {
				return said + "\n", nil
			}
			return run(bin, args...)
		}
		for _, q := range Scan(sys).Requirements {
			if q.Name != "tmux" {
				continue
			}
			if q.Status != status || !strings.HasPrefix(q.Detail, said) {
				t.Errorf("%s: %+v", said, q)
			}
			if tooOld := status == Broken; strings.Contains(q.Detail, "3.2 or later") != tooOld || strings.Contains(q.Fix, "update tmux") != tooOld {
				t.Errorf("%s: %+v", said, q)
			}
		}
	}
}
