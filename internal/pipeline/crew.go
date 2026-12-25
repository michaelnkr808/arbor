package pipeline

import (
	"strings"
	"time"
)

type Need struct {
	Key       string
	ProjectID string
	Name      string
	Line      string
	Asked     Ask
	When      time.Time
	AgentKey  string
	RequestID string
}

type Member struct {
	Agent Agent
	Role  string
	Own   bool
}

const (
	ElsewhereID   = "\x00elsewhere"
	ElsewhereName = "other computers"
)

func NeedItemID(key string) string { return "need\x00" + key }

func WithNeeds(boards []Board, needs []Need, agents []Agent) []Board {
	byKey := map[string]Agent{}
	for _, a := range agents {
		byKey[a.Key] = a
	}
	out := append([]Board(nil), boards...)
	at := map[string]int{}
	for i, b := range out {
		at[b.Project.ID] = i
	}
	var elsewhere []Item
	for _, n := range needs {
		n := n
		it := Item{ID: NeedItemID(n.Key), ProjectID: n.ProjectID, Block: NeedsYou, Need: &n, LastMove: n.When}
		if n.AgentKey != "" {
			a, ok := byKey[n.AgentKey]
			if !ok {
				a = Agent{Key: n.AgentKey, ProjectID: n.ProjectID, Name: n.Name, Role: "agent"}
			}
			a.State = StateNeedsYou
			it.Agents = []Agent{a}
		}
		i, ok := at[n.ProjectID]
		if !ok || n.ProjectID == "" {
			it.ProjectID = ElsewhereID
			elsewhere = append(elsewhere, it)
			continue
		}
		if showsNeed(out[i], n.AgentKey) {
			continue
		}
		out[i] = withNeed(out[i], it)
	}
	if len(elsewhere) > 0 {
		b := Board{Project: Project{ID: ElsewhereID, Name: ElsewhereName}, Elsewhere: true, Agents: len(elsewhere),
			Flow: &FlowInfo{Read: true, Waiting: len(elsewhere)}}
		b.Blocks = []BlockItems{{Block: needsBlock(), Items: elsewhere}}
		out = append(out, b)
	}
	return out
}

func showsNeed(b Board, key string) bool {
	if key == "" {
		return false
	}
	for _, bl := range b.Blocks {
		if bl.Block.ID != NeedsYou {
			continue
		}
		for _, it := range bl.Items {
			for _, a := range it.Agents {
				if a.Key == key {
					return true
				}
			}
		}
	}
	return false
}

func withNeed(b Board, it Item) Board {
	blocks := make([]BlockItems, len(b.Blocks))
	copy(blocks, b.Blocks)
	placed := false
	for i, bl := range blocks {
		if bl.Block.ID == NeedsYou {
			blocks[i].Items = append(append([]Item(nil), bl.Items...), it)
			placed = true
		}
	}
	if !placed {
		blocks = append(blocks, BlockItems{Block: needsBlock(), Items: []Item{it}})
	}
	b.Blocks = blocks
	if b.Flow != nil {
		fi := *b.Flow
		fi.Waiting++
		b.Flow = &fi
	}
	return b
}

func needsBlock() Block {
	for _, bl := range FlowSteps().Blocks {
		if bl.ID == NeedsYou {
			return bl
		}
	}
	return Block{ID: NeedsYou, Place: Side}
}

func CrewOf(b Board, f Facts) map[string][]Member {
	byKey := map[string]Agent{}
	leads := map[string]Agent{}
	for _, a := range f.Agents {
		byKey[a.Key] = a
		if _, ok := leads[a.ProjectID]; a.Role == "lead" && !ok {
			leads[a.ProjectID] = a
		}
	}
	out := map[string][]Member{}
	for _, it := range b.Items() {
		if _, ok := out[it.ID]; ok {
			continue
		}
		var crew []Member
		has := map[string]bool{}
		add := func(a Agent, role string) {
			if a.Key == "" || has[a.Key] {
				return
			}
			has[a.Key] = true
			crew = append(crew, Member{Agent: a, Role: role})
		}
		for _, a := range it.Agents {
			add(a, roleOf(a))
		}
		for i := range crew {
			crew[i].Own = true
		}
		if it.Need == nil {
			for _, h := range f.Helpers {
				a, ok := byKey[h.Key]
				if !ok || h.ProjectID != it.ProjectID || !helps(h, it) {
					continue
				}
				role := "reviewer"
				if h.Test {
					role = "tester"
				}
				add(a, role)
			}
		}
		lead := false
		for _, m := range append([]Member(nil), crew...) {
			if l, ok := byKey[m.Agent.LeadKey]; ok && m.Agent.LeadKey != "" {
				add(l, "lead")
				lead = true
			}
		}
		if l, ok := leads[it.ProjectID]; ok && !lead && it.Need == nil && len(crew) > 0 {
			add(l, "lead")
		}
		out[it.ID] = crew
	}
	return out
}

func Chosen(crew []Member, key string) int {
	if len(crew) == 0 {
		return -1
	}
	for i, m := range crew {
		if key != "" && m.Agent.Key == key {
			return i
		}
	}
	for i, m := range crew {
		if m.Own && m.Agent.State == StateNeedsYou {
			return i
		}
	}
	for i, m := range crew {
		if m.Own {
			return i
		}
	}
	return 0
}

func roleOf(a Agent) string {
	switch a.Role {
	case "lead", "worker":
		return a.Role
	}
	return "agent"
}

func helps(h HelperFact, it Item) bool {
	if it.PR != nil {
		return hasInt(h.PRs, it.PR.Number)
	}
	if it.Branch == "" {
		return false
	}
	for _, w := range strings.Fields(h.Task) {
		if strings.Trim(w, ".,;:()'\x22") == it.Branch {
			return true
		}
	}
	return false
}
