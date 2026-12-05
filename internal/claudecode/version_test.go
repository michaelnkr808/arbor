package claudecode

import (
	"os"
	"path/filepath"
	"testing"
)

// writeScript makes a tiny claude stand-in that runs the given shell body.
func writeScript(t *testing.T, body string) *Client {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "claude")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	c := New()
	c.Bin = bin
	return c
}

func TestVersionIsTheFirstWord(t *testing.T) {
	c := writeScript(t, `[ "$1" = "--version" ] && echo "2.1.322 (Claude Code)"`)
	got, err := c.Version(bg)
	if err != nil || got != "2.1.322" {
		t.Errorf("Version = %q, %v; want 2.1.322", got, err)
	}
}

func TestVersionFailureIsAnError(t *testing.T) {
	c := writeScript(t, `echo broken >&2; exit 3`)
	if got, err := c.Version(bg); err == nil || got != "" {
		t.Errorf("Version = %q, %v; want an error", got, err)
	}
}

func TestVersionThatIsNotANumberIsLeftOut(t *testing.T) {
	c := writeScript(t, `echo "error: something broke"`)
	if got, err := c.Version(bg); err != nil || got != "" {
		t.Errorf("Version = %q, %v; want empty", got, err)
	}
}

func TestVersionWithNoOutputIsEmpty(t *testing.T) {
	c := writeScript(t, `exit 0`)
	if got, err := c.Version(bg); err != nil || got != "" {
		t.Errorf("Version = %q, %v; want empty", got, err)
	}
}
