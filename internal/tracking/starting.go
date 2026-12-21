package tracking

import (
	"strings"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// StartingRecord is the record a key on a "starting" row goes to: the row of
// an agent Arbor started ("tmux:" and its tmux session) that no poll has
// listed yet. Until a listing binds the record (rule row 5), the record is
// known by that very key (its LiveKey; for an agent followed by its row key,
// by its program's row key of that tmux name), and it is the only record that can
// be: tmux names are unique on this computer. A record that does not stand
// for a running agent (paused, stopped by a restart, ended by you, ended,
// folded, adopted) is never taken. nil when no record, or more than one, is
// known by the key. This is a match by key, on purpose (agent-tracking.md,
// "Matched by something other than the process"): the row has no process to
// bind by yet.
func StartingRecord(nodes map[string]*tree.Node, key string) *tree.Node {
	if key == "" {
		return nil
	}
	var hit *tree.Node
	for _, n := range nodes {
		if !n.Type.IsAgent() || n.Outside || !startingKeyOf(n, key) || n.Paused || n.StoppedByRestart || n.EndedByYou ||
			n.Status == tree.StatusKilled || n.Status == tree.StatusFolded {
			continue
		}
		if hit != nil {
			return nil
		}
		hit = n
	}
	return hit
}

// startingKeyOf reports whether record n is known by the starting row key
// ("tmux:<name>"): by that very key, or, for an agent followed by its row
// key (a Codex agent, started again under name), by its program's row key
// of that name, which its start gave it before any poll lists it.
func startingKeyOf(n *tree.Node, key string) bool {
	if n.LiveKey == key {
		return true
	}
	if BindsByProcess(n) {
		return false
	}
	name, ok := strings.CutPrefix(key, "tmux:")
	return ok && name != "" && n.LiveKey == programs.ByRuntime(n.AgentRuntime).RowKey(name)
}

func StartClaimKey(n *tree.Node, project string) string {
	if n.ResumeID != "" {
		return n.ResumeID
	}
	return "record:" + project + ":" + n.ID
}

func StartingKeyStays(o, f *tree.Node) bool {
	return o.LiveKey == "tmux:"+o.Process.TmuxSession && f.Process.TmuxSession == o.Process.TmuxSession &&
		f.Process.TmuxPane == o.Process.TmuxPane && claudeOf(o).Same(claudeOf(f))
}
