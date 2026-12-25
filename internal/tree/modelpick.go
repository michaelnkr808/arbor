package tree

import "slices"

const maxModelPicks = 20

type ModelPick struct {
	Conv     string `json:"conv"`
	Model    string `json:"model,omitempty"`
	From     string `json:"from,omitempty"`
	Seen     string `json:"seen,omitempty"`
	Ran      string `json:"ran,omitempty"`
	Set      string `json:"set,omitempty"`
	SetAt    int64  `json:"set_at,omitempty"`
	Switched bool   `json:"switched,omitempty"`
	LeftAt   int64  `json:"left_at,omitempty"`
}

func (n *Node) KeepModelPick(leftAt int64) {
	if n.ModelConv == "" {
		return
	}
	n.DropModelPick(n.ModelConv)
	n.ModelPicks = append(n.ModelPicks, ModelPick{Conv: n.ModelConv, Model: n.AgentModel, From: n.ModelFrom, Seen: n.ModelSeen, Ran: n.ModelRan,
		Set: n.ModelSet, SetAt: max(n.ModelSetAt, n.Process.ProcAt), Switched: n.ModelSwitched, LeftAt: leftAt})
	n.ModelPicks = n.ModelPicks[max(0, len(n.ModelPicks)-maxModelPicks):]
}

func (n *Node) DropModelPick(conv string) {
	n.ModelPicks = slices.DeleteFunc(n.ModelPicks, func(p ModelPick) bool { return p.Conv == conv })
}

func (n *Node) ModelPickOf(conv string) (ModelPick, bool) {
	for _, p := range n.ModelPicks {
		if p.Conv == conv {
			return p, true
		}
	}
	return ModelPick{}, false
}
