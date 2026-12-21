package machines

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const mainArborActOutput = `flag provided but not defined: -act
Usage of /usr/local/bin/arbor:
  -config-dir string
    	Arbor's home folder: settings and all saved data (default: your user config folder, under arbor)
  -no-tmux
    	do not start inside tmux (the live view, which shows agents beside Arbor, needs tmux)
  -session string
    	save this session to an explicit file instead of the project's own
  -version
    	print the version and exit
`

func TestAnOlderArborIsKnownBehindItsWholeFlagUsage(t *testing.T) {
	out := filepath.Join(t.TempDir(), "old-out")
	if err := os.WriteFile(out, []byte(mainArborActOutput), 0o644); err != nil {
		t.Fatal(err)
	}
	if lines := strings.Count(strings.TrimSpace(mainArborActOutput), "\n") + 1; lines <= stderrLines {
		t.Fatalf("the old output has only %d lines", lines)
	}
	s := newActStandin(t, "cat '"+out+"' >&2\nexit 2")
	_, err := s.run(t, goodReply())
	if err == nil || !strings.Contains(err.Error(), "update Arbor there") {
		t.Fatalf("an older Arbor gave %v", err)
	}
	s = newActStandin(t, "printf 'flag provided but not d' >&2\nsleep 0.2\nprintf 'efined: -act\\n' >&2\nexit 2")
	if _, err = s.run(t, goodReply()); err == nil || !strings.Contains(err.Error(), "update Arbor there") {
		t.Fatalf("the words split across two writes gave %v", err)
	}
	s = newActStandin(t, "echo 'flag provided but not defined: -act' >&2\nexit 1")
	if _, err = s.run(t, goodReply()); err != nil && strings.Contains(err.Error(), "update Arbor there") {
		t.Fatalf("a status that is not 2 was taken for an older Arbor: %v", err)
	}
}
