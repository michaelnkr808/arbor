package tracking

import (
	"time"

	"github.com/michaelnkr808/arbor/internal/tree"
)

func NoteGone(n *tree.Node) { n.Process.GoneOn = n.Process.ProcServer }

func ForgetGone(n *tree.Node) bool {
	was := n.Process.GoneOn != "" || n.EndUnseen
	n.Process.GoneOn, n.EndUnseen = "", false
	return was
}

func NoteGreeted(n *tree.Node, at time.Time) { n.Process.GreetedAt = at.UnixMilli() }

func GreetedAt(n *tree.Node) time.Time {
	if n.Process.GreetedAt <= 0 {
		return time.Time{}
	}
	return time.UnixMilli(n.Process.GreetedAt)
}

func SeenGone(n *tree.Node) bool {
	return n.Process.GoneOn != "" && n.Process.GoneOn == n.Process.ProcServer
}

func StartedAgainSince(n *tree.Node, t time.Time) bool {
	p := n.Process
	return !t.IsZero() && p.Since > 0 && p.ProcAt > p.Since && p.ProcAt > t.UnixMilli()
}

func WasIn(n *tree.Node, session string, at time.Time) bool {
	return n.Type == tree.NodeAgent && session != "" && n.Process.TmuxSession == session && n.Process.Since > 0 && at.UnixMilli() >= n.Process.Since
}
