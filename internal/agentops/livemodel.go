package agentops

import (
	"slices"
	"strings"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func followsLive(n *tree.Node, e AgentEntry, recorded string) bool {
	if n.Type != tree.NodeAgent || n.Outside || e.Outside || e.Worker || n.Process.TmuxSession == "" || n.Process.ProcAt <= 0 {
		return false
	}
	if recorded == "" || e.LiveModel == "" || e.LiveModelAt.UnixMilli() <= n.Process.ProcAt {
		return false
	}
	return !sameModel(programs.ByRuntime(n.AgentRuntime), recorded, e.LiveModel)
}

func followModel(n *tree.Node, e AgentEntry) bool {
	if !followsLive(n, e, n.AgentModel) {
		return false
	}
	n.AgentModel = e.LiveModel
	return true
}

func sameModel(k programs.Kind, recorded, live string) bool {
	if recorded == live {
		return true
	}
	if k.IsOpenCode() {
		base, _, _ := strings.Cut(recorded, "#")
		return base == live
	}
	if !k.IsClaudeCode() {
		return false
	}
	short := strings.ToLower(strings.TrimSuffix(recorded, "[1m]"))
	live = strings.ToLower(live)
	families := []string{short}
	switch {
	case short == "opusplan":
		families = []string{"opus", "sonnet"}
	case !slices.Contains(k.Launch().Models.Fixed, short):
		return short == live
	}
	for _, f := range families {
		if strings.HasPrefix(live, "claude-"+f+"-") || strings.HasPrefix(live, f+"-") {
			return true
		}
	}
	return false
}
