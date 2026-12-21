package modellist

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/michaelnkr808/arbor/internal/keys"
)

const (
	shellPath    = "/bin/sh"
	maxNamesRead = 64 << 10
	namesScript  = `out=$("$1" -u -S "$2" show-environment -g -s) || exit 1
printf '%s\n' "$out" | sed -n 's/^\([A-Za-z_][A-Za-z0-9_]*\)=".*/\1/p'`
	importScript = `t=$1 s=$2 n=$3
shift 3
while [ "$n" -gt 0 ]; do
	v=$("$t" -u -S "$s" show-environment -g -s "$1") && eval "$v"
	n=$((n - 1))
	shift
done
exec "$@"`
)

// tmuxServer is the tmux server Arbor starts its agents on: the tmux program
// and the server's socket.
type tmuxServer struct{ tmux, socket string }

// agentServer is the tmux server Arbor runs in, named by its TMUX variable:
// Arbor starts its agents there, and a new agent's pane gets that server's
// environment, not Arbor's. ok is false outside tmux.
func agentServer() (tmuxServer, bool) {
	socket, _, _ := strings.Cut(os.Getenv("TMUX"), ",")
	if !filepath.IsAbs(socket) {
		return tmuxServer{}, false
	}
	bin, err := exec.LookPath("tmux")
	if err != nil {
		return tmuxServer{}, false
	}
	if bin, err = filepath.Abs(bin); err != nil {
		return tmuxServer{}, false
	}
	return tmuxServer{tmux: bin, socket: socket}, true
}

// keyName is true for a variable a start that keeps the person's keys
// (programs.Launch.KeepsKeys) hands on as a key: every name Arbor removes
// from another program's start and every name ending in a secret suffix,
// never an ARBOR_ name or a session variable of another agent.
func keyName(name string) bool {
	return !strings.HasPrefix(name, "ARBOR_") && !keys.ChildStripped(name) && (slices.Contains(keys.AllKeyVariables(), name) || isSecretName(name))
}

// serverKeyNames are the names of the key variables (keyName) set in the
// environment of the tmux server agents start on. tmux prints that
// environment to a shell of Arbor's, which hands Arbor the names only: in
// tmux's quoted form a line that starts a variable is its name, = and a
// quote, and a quote inside a value is always escaped, so no part of a value
// can pass for a name. ok is false when Arbor is outside tmux, tmux can't
// be read, or its answer names no variable at all (not the form expected).
func serverKeyNames(ctx context.Context) (srv tmuxServer, names []string, ok bool) {
	srv, ok = agentServer()
	if !ok {
		return tmuxServer{}, nil, false
	}
	out, err := runCommand(ctx, shellPath, []string{"-c", namesScript, "arbor-keys", srv.tmux, srv.socket},
		[]string{"PATH=" + defaultPath, "LC_ALL=C"}, maxNamesRead)
	all := strings.Fields(out)
	if err != nil || len(all) == 0 {
		return tmuxServer{}, nil, false
	}
	for _, n := range all {
		if keyName(n) && !slices.Contains(names, n) {
			names = append(names, n)
		}
	}
	return srv, names, true
}

// withoutKeys is env without its key variables (keyName).
func withoutKeys(env []string) []string {
	out := []string{}
	for _, kv := range env {
		if name, _, _ := strings.Cut(kv, "="); !keyName(name) {
			out = append(out, kv)
		}
	}
	return out
}

// withServerKeys is the program and words that run path with args after a
// shell sets each of names to its value in srv's environment (or unsets it
// when the server removes it), in the child itself: the values go from tmux
// to the program and never through Arbor.
func withServerKeys(srv tmuxServer, names []string, path string, args []string) (string, []string) {
	words := []string{"-c", importScript, "arbor-keys", srv.tmux, srv.socket, strconv.Itoa(len(names))}
	words = append(words, names...)
	words = append(words, path)
	return shellPath, append(words, args...)
}
