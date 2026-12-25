package main

import (
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/selfupdate"
)

func asRelease(t *testing.T, v, mark string) {
	t.Helper()
	oldVersion, oldChannel := version, channel
	version, channel = v, mark
	t.Cleanup(func() { version, channel = oldVersion, oldChannel })
	t.Setenv("HOME", t.TempDir())
}

func TestOnlyAPersonsOwnReleaseLooksForNewVersions(t *testing.T) {
	asRelease(t, "0.1.0", selfupdate.Mark)
	for _, c := range []struct {
		what, configDir string
		args            []string
		terminal        bool
		off             string
	}{
		{"plain arbor in a terminal", "", nil, true, ""},
		{"a pipe or a script", "", nil, false, "in a terminal"},
		{"a subcommand", "", []string{"desk"}, true, "in a terminal"},
		{"--config-dir", t.TempDir(), nil, true, "--config-dir"},
	} {
		u := startUpdates(c.configDir, c.args, c.terminal)
		if u == nil || u.Install.Kind != selfupdate.Download {
			t.Errorf("%s: %+v", c.what, u)
			continue
		}
		if (u.Off == "") != (c.off == "") || !strings.Contains(u.Off, c.off) {
			t.Errorf("%s: off because %q, want %q", c.what, u.Off, c.off)
		}
		if u.From != selfupdate.Repository {
			t.Errorf("%s: asks %s", c.what, u.From)
		}
	}
	version = ""
	if u := startUpdates("", nil, true); u != nil {
		t.Errorf("a build from source looks: %+v", u)
	}
}

func TestTheUpdatedNoteIsSaidOnceAndOnlyAfterAnUpdate(t *testing.T) {
	t.Setenv(updatedEnv, "0.1.0")
	from := takeUpdatedEnv()
	if _, left := os.LookupEnv(updatedEnv); from != "0.1.0" || left {
		t.Errorf("read %q, still set %v", from, left)
	}
	if note := updatedNote(from, "0.2.0"); !strings.HasPrefix(note, "Updated to Arbor 0.2.0. ") || !strings.Contains(note, "other Arbor windows") || !strings.Contains(note, "another computer") {
		t.Errorf("note %q", note)
	}
	for _, c := range [][2]string{{"", "0.2.0"}, {"0.2.0", "0.2.0"}, {"x", "0.2.0"}, {"0.1.0", "dev"}} {
		if note := updatedNote(c[0], c[1]); note != "" {
			t.Errorf("from %q to %q: %q", c[0], c[1], note)
		}
	}
}

func TestTheReleaseDownloadsCarryTheUpdateMark(t *testing.T) {
	script, err := os.ReadFile(filepath.Join("..", "..", "scripts", "release-check.sh"))
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(script), "-X main.channel="+selfupdate.Mark+"\" -o \"$to/arbor\""); n != 1 {
		t.Errorf("%d builds carry the mark, want the one that makes the downloads", n)
	}
}

func TestABuildFromACloneIsToldFromGoInstall(t *testing.T) {
	proxy := &debug.BuildInfo{Settings: []debug.BuildSetting{{Key: "-compiler", Value: "gc"}, {Key: "GOOS", Value: "linux"}}}
	clone := &debug.BuildInfo{Settings: append(proxy.Settings[:2:2], debug.BuildSetting{Key: "vcs", Value: "git"}, debug.BuildSetting{Key: "vcs.revision", Value: "abc"})}
	if builtInClone(proxy) || !builtInClone(clone) {
		t.Errorf("go install from the proxy: %v, a clone: %v", builtInClone(proxy), builtInClone(clone))
	}
}
