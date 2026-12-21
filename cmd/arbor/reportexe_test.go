package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// brewLayout is a stand-in for a Homebrew install: the program in a
// versioned folder and a link to it in bin, as an upgrade leaves them.
func brewLayout(t *testing.T) (cellar, link string) {
	t.Helper()
	root := t.TempDir()
	cellar = filepath.Join(root, "Cellar", "arbor", "1.2.3", "bin", "arbor")
	link = filepath.Join(root, "bin", "arbor")
	for _, dir := range []string{filepath.Dir(cellar), filepath.Dir(link)} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(cellar, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join("..", "Cellar", "arbor", "1.2.3", "bin", "arbor"), link); err != nil {
		t.Fatal(err)
	}
	return cellar, link
}

func TestTheReportNamesTheLinkOnPathNotTheVersionedFile(t *testing.T) {
	cellar, link := brewLayout(t)
	t.Setenv("PATH", filepath.Dir(link)+string(os.PathListSeparator)+"/usr/bin:/bin")
	if got := reportExePath(cellar, exec.LookPath, "arbor"); got != link {
		t.Errorf("named %q, want the link %q", got, link)
	}
}

func TestTheReportNamesThePathArborWasStartedBy(t *testing.T) {
	cellar, link := brewLayout(t)
	none := func(string) (string, error) { return "", errors.New("not on PATH") }
	if got := reportExePath(cellar, none, link); got != link {
		t.Errorf("named %q, want %q", got, link)
	}
}

func TestTheReportKeepsTheRunningPathWhenNoOtherIsTheSameFile(t *testing.T) {
	cellar, _ := brewLayout(t)
	other := filepath.Join(t.TempDir(), "arbor")
	if err := os.WriteFile(other, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	onPath := func(string) (string, error) { return other, nil }
	for what, c := range map[string]struct {
		look      func(string) (string, error)
		startedAs string
	}{
		"another arbor on PATH":     {onPath, "arbor"},
		"started by another arbor":  {func(string) (string, error) { return "", exec.ErrNotFound }, other},
		"started by a bare name":    {func(string) (string, error) { return "", exec.ErrNotFound }, "arbor"},
		"a PATH entry that is gone": {func(string) (string, error) { return filepath.Join(t.TempDir(), "gone"), nil }, "arbor"},
	} {
		if got := reportExePath(cellar, c.look, c.startedAs); got != cellar {
			t.Errorf("%s: named %q, want %q", what, got, cellar)
		}
	}
}
