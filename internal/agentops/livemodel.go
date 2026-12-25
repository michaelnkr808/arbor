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

func followUnsent(n *tree.Node, e AgentEntry) (changed, sent bool) {
	if n.Type != tree.NodeAgent || n.Outside || e.Outside || !e.ShownUnsent || e.ShownPID != n.Process.TmuxPID || n.ModelShown == e.ShownModel {
		return false, false
	}
	sent = e.ShownModel == ""
	n.ModelShown = e.ShownModel
	return true, sent
}

func followShown(n *tree.Node, e AgentEntry) bool {
	if e.ShownUnsent {
		return false
	}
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
	return at > max(n.Process.ProcAt, n.ModelSetAt) && takeSwitch(n, e)
}

func takeSwitch(n *tree.Node, e AgentEntry) bool {
	at := e.SwitchedAt.UnixMilli()
	if !e.TellsSwitch || n.ModelFrom == "" {
		return false
	}
	short := modellist.ShortName(programs.ByRuntime(n.AgentRuntime), e.SwitchedTo)
	n.ModelSet, n.ModelSetAt, n.ModelRan = short, at, ""
	if modellist.SaysDefault(e.SwitchedTo) {
		n.AgentModel, n.ModelFrom, n.ModelSeen, n.ModelSwitched = "", tree.ModelDefault, "", true
		return true
	}
	if short == "" || short == "opusplan" && onUnnamedModel(n.AgentModel, n.ModelFrom) {
		return true
	}
	if !modellist.PickKept(short, n.AgentModel) || short != "opusplan" && !modellist.NamesModel(programs.ByRuntime(n.AgentRuntime), e.SwitchedTo, n.AgentModel) {
		n.AgentModel = short
	}
	n.ModelFrom, n.ModelSwitched = tree.ModelPicked, true
	return true
}

func followOpened(n *tree.Node, e AgentEntry) (moved, opened bool) {
	read := e.LiveReadAt.UnixMilli()
	if e.LiveReadAt.IsZero() || read <= n.Process.ProcAt {
		return false, false
	}
	if n.ModelConv == "" {
		first := n.ResumeID
		if first == "" {
			first = e.LiveConv
		}
		if first == "" {
			return false, false
		}
		n.ModelConv, n.ModelConvAt, moved = first, read, true
	}
	if e.LiveConv == "" || e.LiveConv == n.ModelConv || e.LiveConvBegan.IsZero() {
		return moved, false
	}
	if had, ok := n.ModelPickOf(e.LiveConv); ok {
		n.KeepModelPick(read)
		n.ModelConv, n.ModelConvAt = e.LiveConv, read
		backTo(n, e, had)
		return true, false
	}
	older := e.LiveConvBegan.UnixMilli() < max(n.Process.ProcAt, n.ModelSetAt, n.ModelConvAt)
	if older && e.LiveModel == "" && e.SwitchedTo == "" {
		return moved, false
	}
	n.KeepModelPick(read)
	n.ModelConv, n.ModelConvAt = e.LiveConv, read
	if older {
		takeOpened(n, e)
	}
	return true, older
}

func backTo(n *tree.Node, e AgentEntry, had tree.ModelPick) {
	n.DropModelPick(had.Conv)
	if said := max(e.LiveModelAt.UnixMilli(), e.SwitchedAt.UnixMilli()); said > had.LeftAt && said <= n.Process.ProcAt {
		takeOpened(n, e)
		return
	}
	n.AgentModel, n.ModelFrom, n.ModelSeen, n.ModelRan = had.Model, had.From, had.Seen, had.Ran
	n.ModelSet, n.ModelSetAt = had.Set, had.SetAt
	n.ModelSwitched = had.Switched || e.StartedHere && (had.Model != e.StartedModel || had.From != e.StartedFrom)
	if e.SwitchedAt.UnixMilli() > had.SetAt {
		takeSwitch(n, e)
	}
}

func takeOpened(n *tree.Node, e AgentEntry) {
	k := programs.ByRuntime(n.AgentRuntime)
	n.ModelSetAt = max(n.ModelSetAt, e.SwitchedAt.UnixMilli())
	n.ModelSet, n.ModelRan = "", ""
	short := modellist.ShortName(k, e.SwitchedTo)
	if short == "opusplan" && (e.LiveModel == "" || modellist.ShortCovers(short, e.LiveModel)) {
		n.AgentModel, n.ModelFrom, n.ModelSet, n.ModelSwitched = short, tree.ModelPicked, short, true
		return
	}
	if e.SwitchedAt.After(e.LiveModelAt) && !modellist.NamesModel(k, e.SwitchedTo, e.LiveModel) {
		switch {
		case modellist.SaysDefault(e.SwitchedTo):
			n.AgentModel, n.ModelFrom, n.ModelSeen, n.ModelSwitched = "", tree.ModelDefault, "", true
			return
		case short != "":
			n.AgentModel, n.ModelFrom, n.ModelSet, n.ModelSwitched = short, tree.ModelPicked, short, true
			return
		}
	}
	if e.LiveModel == "" {
		return
	}
	same := sameModel(k, n.AgentModel, e.LiveModel) && !(e.TellsSwitch && n.ModelSwitched)
	if onUnnamedModel(n.AgentModel, n.ModelFrom) {
		same = n.ModelSeen == e.LiveModel
	}
	if !same {
		n.AgentModel, n.ModelFrom, n.ModelSwitched = e.LiveModel, tree.ModelPicked, true
	}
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
	picked, sent := followUnsent(n, e)
	if !followed(n, e) {
		return picked
	}
	moved, opened := followOpened(n, e)
	if opened {
		return true
	}
	changed := takeSet(n, e) || picked || moved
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
		same = n.ModelSeen == "" && !sent || n.ModelSeen == live || e.TellsSwitch && ownDefaults(n.ModelSeen, live)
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
