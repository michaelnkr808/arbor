package agycli

import (
	"context"
	"path/filepath"
	"strings"

	"github.com/michaelnkr808/arbor/internal/openfiles"
)

// ProgramName is the name of Antigravity's own process (agy is a script
// that runs it).
const ProgramName = "antigravity"

// Proc is one running Antigravity process: its id, its parent's, the folder
// it works in and the files it holds open.
type Proc = openfiles.Proc

// Processes lists the running Antigravity processes of this user, read
// from /proc on Linux and with lsof elsewhere, within a few seconds. An
// error means the list could not be read: nothing may be learned from it.
func Processes(ctx context.Context) ([]Proc, error) { return openfiles.Of(ctx, ProgramName, named) }

func named(name string) bool { return name == ProgramName }

func parseLsof(out []byte) []Proc { return openfiles.FromLsof(out, named) }

func procProcesses(root string) ([]Proc, error) { return openfiles.FromProc(root, named) }

// agentConversations are the conversations whose files in agy (Antigravity's
// own folder) the agent's own Antigravity process holds open: the process
// of its tmux pane (pid pane), or a child of it (agy's script may run it
// without replacing itself). ok is false when no such process runs, or when
// another Antigravity process works in folder dir: then the folder's list
// can't be the agent's alone.
func agentConversations(procs []Proc, agy, dir string, pane int) (ids []string, ok bool) {
	if pane <= 1 {
		return nil, false
	}
	convs := filepath.Join(agy, "conversations")
	realConvs, _ := filepath.EvalSymlinks(convs)
	real, _ := filepath.EvalSymlinks(dir)
	own := false
	for _, p := range procs {
		if p.PID != pane && p.PPID != pane {
			if c := filepath.Clean(p.Cwd); p.Cwd != "" && (c == filepath.Clean(dir) || c == real) {
				return nil, false
			}
			continue
		}
		own = true
		for _, f := range p.Open {
			parent, base := filepath.Dir(f), filepath.Base(f)
			id, isDB := strings.CutSuffix(base, ".db")
			if !isDB || !IDShaped(id) || parent != convs && parent != realConvs {
				continue
			}
			ids = append(ids, id)
		}
	}
	return ids, own
}

func OpenIn(procs []Proc, agy, dir string, pane int) (ids []string, ok bool) {
	return agentConversations(procs, agy, dir, pane)
}
