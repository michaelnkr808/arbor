package agentsview

import (
	"strings"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/sqlread"
	"github.com/michaelnkr808/arbor/internal/tokens"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func (m *State) openCodeSessions() (named map[string]string, held map[string][]string) {
	out := map[string]string{}
	held = map[string][]string{}
	clash := map[string]bool{}
	for _, p := range m.host.ProjectTrees() {
		for _, n := range p.Tree.State().Nodes {
			name := n.Process.TmuxSession
			if n.Type != tree.NodeAgent || !programs.ByRuntime(n.AgentRuntime).IsOpenCode() {
				continue
			}
			for _, id := range append([]string{n.ResumeID}, n.PrevResumeIDs...) {
				if id != "" {
					held[id] = append(held[id], name)
				}
			}
			if name == "" || n.ResumeID == "" || n.EndedByYou || n.Status == tree.StatusKilled || n.Status == tree.StatusFolded || n.Paused || n.StoppedByRestart {
				continue
			}
			clash[name] = clash[name] || out[name] != "" && out[name] != n.ResumeID
			out[name] = n.ResumeID
		}
	}
	for name := range clash {
		if clash[name] {
			delete(out, name)
		}
	}
	return out, held
}

func (m *State) openCodeLeft() map[string][]string {
	left := map[string][]string{}
	for _, p := range m.host.ProjectTrees() {
		for _, n := range p.Tree.State().Nodes {
			if name := n.Process.TmuxSession; name != "" && len(n.LeftResumeIDs) > 0 {
				left[name] = append(left[name], n.LeftResumeIDs...)
			}
		}
	}
	return left
}

func markOpenCodeFailed(cache *tokens.Cache, db string, panes []CodexPane, sessions map[string]string, alone []programTarget) {
	var at []int
	var agents []tokens.OpenCodeAgent
	for i, p := range panes {
		if !p.Failed {
			continue
		}
		panes[i].Failed = false
		agent := tokens.OpenCodeAgent{Session: sessions[p.Name]}
		key := programs.ByID(programs.IDOpenCode).RowKey(p.Name)
		for _, t := range alone {
			if t.OpenCode && t.Key == key {
				agent = tokens.OpenCodeAgent{Dir: t.Dir, Since: t.Since, Session: t.Session, Shared: t.Shared, Taken: t.Taken, Title: t.Title}
			}
		}
		if agent.Session == "" && agent.Dir == "" {
			continue
		}
		at, agents = append(at, i), append(agents, agent)
	}
	if len(agents) == 0 {
		return
	}
	stamp := sqlread.Stamp(db)
	if stamp != "" {
		parts := []string{stamp}
		for _, a := range agents {
			parts = append(parts, a.Session, a.Dir, a.Since.UTC().Format(time.RFC3339Nano), strings.Join(a.Taken, " "), a.Title)
		}
		stamp = strings.Join(parts, "\x00")
	}
	failed := cache.Stored(db, stamp, func() map[int]tokens.Figure { return tokens.ReadOpenCodeFailed(db, agents) })
	for n, i := range at {
		_, panes[i].Failed = failed[n]
	}
}
