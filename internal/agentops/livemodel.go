package agentops

import (
	"slices"
	"strings"

	"github.com/michaelnkr808/arbor/internal/modellist"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func followed(n *tree.Node, e AgentEntry) bool {
	return n.Type == tree.NodeAgent && !n.Outside && !e.Outside && !e.Worker && n.Process.TmuxSession != "" && n.Process.ProcAt > 0
}

func readsLive(n *tree.Node, e AgentEntry) bool {
	return followed(n, e) && e.LiveModel != "" && e.LiveModelAt.UnixMilli() > n.Process.ProcAt
}

func onUnnamedModel(model, from string) bool {
	return model == "" && (from == tree.ModelUnnamed || from == tree.ModelDefault)
}

func followShown(n *tree.Node, e AgentEntry) bool {
	if n.Type != tree.NodeAgent || n.Outside || e.Outside || e.ShownModel == "" || e.ShownPID != n.Process.TmuxPID || n.ModelShown == e.ShownModel {
		return false
	}
	if n.ModelSeen == "" {
		n.ModelSeen = e.ShownModel
	}
	n.ModelShown = e.ShownModel
	return true
}

func saidModel(l tracking.Left, n *tree.Node) tracking.Left {
	if n != nil {
		l.Model, n.ModelWas = n.ModelWas, ""
	}
	return l
}

func takeSet(n *tree.Node, e AgentEntry) bool {
	at := e.SwitchedAt.UnixMilli()
	if !e.TellsSwitch || n.ModelFrom == "" || at <= max(n.Process.ProcAt, n.ModelSetAt) {
		return false
	}
	short := modellist.ShortName(programs.ByRuntime(n.AgentRuntime), e.SwitchedTo)
	n.ModelSet, n.ModelSetAt, n.ModelRan = short, at, ""
	if short == "" || short == "opusplan" && onUnnamedModel(n.AgentModel, n.ModelFrom) {
		return true
	}
	if !modellist.PickKept(short, n.AgentModel) {
		n.AgentModel = short
	}
	n.ModelFrom, n.ModelSwitched = tree.ModelPicked, true
	return true
}

func ownDefaults(was, now string) bool {
	return modellist.ShortCovers("opusplan", was) && modellist.ShortCovers("opusplan", now)
}

func fallsBack(was, now string) bool {
	return modellist.ShortCovers("opus", was) && modellist.ShortCovers("sonnet", now)
}

func followModel(n *tree.Node, e AgentEntry) bool {
	if followShown(n, e) {
		return true
	}
	if !followed(n, e) {
		return false
	}
	changed := takeSet(n, e)
	if !readsLive(n, e) || e.LiveModelAt.UnixMilli() < n.ModelSetAt {
		return changed
	}
	live, unnamed := e.LiveModel, onUnnamedModel(n.AgentModel, n.ModelFrom)
	told := modellist.ShortCovers(n.ModelSet, live)
	if n.ModelSet != "" && !told {
		n.ModelSet, changed = "", true
	}
	if told && n.ModelSwitched && n.AgentModel == n.ModelSet && n.ModelSet != "opusplan" {
		n.AgentModel, changed = live, true
	}
	unsure := e.TellsSwitch && !told && n.ModelFrom != ""
	same := n.AgentModel == "" || sameModel(programs.ByRuntime(n.AgentRuntime), n.AgentModel, live)
	if unnamed {
		same = n.ModelSeen == "" || n.ModelSeen == live || e.TellsSwitch && ownDefaults(n.ModelSeen, live)
	}
	ran := ""
	if !same && unsure || same && !told && live == n.ModelRan && live == n.AgentModel {
		ran = live
	}
	if ran != n.ModelRan {
		n.ModelRan, changed = ran, true
	}
	switch {
	case !same && !(unsure && fallsBack(n.AgentModel, live)):
		n.AgentModel, n.ModelFrom, n.ModelSwitched, changed = live, tree.ModelPicked, true, true
	case same && unnamed && n.ModelSeen == "":
		n.ModelSeen, changed = live, true
	}
	return changed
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
