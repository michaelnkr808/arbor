package machines

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestActTellsAConnectionThatWasNeverMade(t *testing.T) {
	for _, c := range []struct {
		name, body string
		never      bool
	}{
		{"refused", "echo 'ssh: connect to host studio.local port 22: Connection refused' >&2\nexit 255", true},
		{"timed out", "echo 'ssh: connect to host studio.local port 22: Operation timed out' >&2\nexit 255", true},
		{"unknown name", "echo 'ssh: Could not resolve hostname studio.local: nodename nor servname provided, or not known' >&2\nexit 255", true},
		{"lost on the way", "echo 'client_loop: send disconnect: Broken pipe' >&2\nexit 255", false},
		{"closed by the other side", "echo 'Connection to studio.local closed by remote host.' >&2\nexit 255", false},
		{"no words", "exit 255", false},
		{"no answer", "exit 0", false},
		{"the other side's own ssh failed", "echo 'ssh: connect to host elsewhere port 22: Connection refused' >&2\nexit 1", false},
		{"the other side's own ssh failed and then the line was lost", "echo 'ssh: connect to host elsewhere port 22: Connection refused' >&2\necho 'client_loop: send disconnect: Broken pipe' >&2\nexit 255", false},
		{"the other side had begun to answer", "echo hello\necho 'ssh: connect to host elsewhere port 22: Connection refused' >&2\nexit 255", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, err := newActStandin(t, c.body).run(t, goodReply())
			var ae *ActError
			if !errors.As(err, &ae) || ae.Phase != Unreachable || ae.NeverConnected != c.never {
				t.Fatalf("got %v (%+v), want never connected %v", err, ae, c.never)
			}
		})
	}
	s := newActStandin(t, "exit 0")
	s.ssh = filepath.Join(t.TempDir(), "ssh")
	_, err := s.run(t, goodReply())
	var ae *ActError
	if !errors.As(err, &ae) || ae.Phase != Unreachable || !ae.NeverConnected {
		t.Fatalf("an ssh that did not start: %v (%+v)", err, ae)
	}
}
