package main

import (
	"os"
	"time"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/app"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

type savedTree struct {
	at   time.Time
	size int64
	tree agentsview.ProjectTree
}

type savedTrees struct {
	ws   *workspace.Workspace
	kept map[string]savedTree
}

func (s *savedTrees) read(p workspace.Project) (agentsview.ProjectTree, error) {
	t, err := app.OpenTree(s.ws.SessionPath(p.ID))
	return agentsview.ProjectTree{ID: p.ID, Name: p.Name, Tree: t}, err
}

func (s *savedTrees) all() []agentsview.ProjectTree {
	projects, err := s.ws.ListProjects()
	now, trees := map[string]savedTree{}, []agentsview.ProjectTree{}
	if err != nil {
		for _, k := range s.kept {
			trees = append(trees, k.tree)
		}
		return trees
	}
	for _, p := range projects {
		info, err := os.Stat(s.ws.SessionPath(p.ID))
		if err != nil {
			continue
		}
		k, had := s.kept[p.ID]
		if !had || !k.at.Equal(info.ModTime()) || k.size != info.Size() {
			if t, err := s.read(p); err == nil {
				k, had = savedTree{at: info.ModTime(), size: info.Size(), tree: t}, true
			}
		}
		if had {
			now[p.ID] = k
			trees = append(trees, k.tree)
		}
	}
	s.kept = now
	return trees
}
