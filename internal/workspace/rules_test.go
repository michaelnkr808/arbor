package workspace

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func readRulesWithin(t *testing.T, home string) Rules {
	t.Helper()
	done := make(chan Rules, 1)
	go func() { done <- ReadRulesIn(home) }()
	select {
	case r := <-done:
		return r
	case <-time.After(5 * time.Second):
		t.Fatal("reading rules.md did not return")
	}
	return Rules{}
}

func releaseFIFO(t *testing.T, path string) {
	t.Cleanup(func() {
		if f, err := os.OpenFile(path, os.O_WRONLY|syscall.O_NONBLOCK, 0); err == nil {
			f.Close()
		}
	})
}

func TestRulesThatAreNotAPlainFileAreLeftOutAtOnce(t *testing.T) {
	cases := map[string]struct {
		setup func(t *testing.T, home string)
		left  string
	}{
		"a named pipe": {func(t *testing.T, home string) {
			path := RulesPathIn(home)
			if err := syscall.Mkfifo(path, 0o600); err != nil {
				t.Fatal(err)
			}
			releaseFIFO(t, path)
		}, "rules.md is a named pipe, not a file, so it was left out"},
		"a link inside the home to a named pipe": {func(t *testing.T, home string) {
			pipe := filepath.Join(home, "notes", "pipe")
			if err := os.MkdirAll(filepath.Dir(pipe), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := syscall.Mkfifo(pipe, 0o600); err != nil {
				t.Fatal(err)
			}
			releaseFIFO(t, pipe)
			if err := os.Symlink(pipe, RulesPathIn(home)); err != nil {
				t.Fatal(err)
			}
		}, "rules.md is a named pipe, not a file, so it was left out"},
		"a folder": {func(t *testing.T, home string) {
			if err := os.Mkdir(RulesPathIn(home), 0o700); err != nil {
				t.Fatal(err)
			}
		}, "rules.md is a folder, not a file, so it was left out"},
		"a link to a device": {func(t *testing.T, home string) {
			if err := os.Symlink("/dev/zero", RulesPathIn(home)); err != nil {
				t.Fatal(err)
			}
		}, "rules.md links outside Arbor's home, so it was left out"},
		"a link to nothing": {func(t *testing.T, home string) {
			if err := os.Symlink(filepath.Join(home, "gone.md"), RulesPathIn(home)); err != nil {
				t.Fatal(err)
			}
		}, "rules.md can't be read, so it was left out"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			c.setup(t, home)
			if got := readRulesWithin(t, home); got != (Rules{Left: c.left}) {
				t.Errorf("got %+v, want %q", got, c.left)
			}
		})
	}
}

func TestRulesTextIsCleanedOnce(t *testing.T) {
	for name, c := range map[string]struct{ in, want string }{
		"a byte order mark alone":      {"\xef\xbb\xbf\n", ""},
		"a byte order mark before":     {"\xef\xbb\xbfNo comments.\n", "No comments."},
		"lone carriage returns":        {"One.\rTwo.\r\nThree.", "One.\nTwo.\nThree."},
		"the heading written in it":    {RulesHeading + "\nNo comments.\n", "No comments."},
		"the heading and nothing else": {"  " + RulesHeading + "  \n\n", ""},
	} {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			if err := os.WriteFile(RulesPathIn(home), []byte(c.in), 0o600); err != nil {
				t.Fatal(err)
			}
			if got := readRulesWithin(t, home); got != (Rules{Text: c.want}) {
				t.Errorf("got %+v, want text %q", got, c.want)
			}
		})
	}
}
