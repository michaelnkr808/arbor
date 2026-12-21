package agentsview

import (
	"time"

	"github.com/michaelnkr808/arbor/internal/machines"
)

// This file is one agent in the public words of docs/reference/list-json.md:
// the "agent" object of `arbor list --json` and of the event hooks' input
// (hooks.go). Both build it here, from the same row facts, so the two can
// never say an agent differently.

// ListAgent is one agent. A fact Arbor does not know is left out, never
// guessed. Within version 1 fields are only ever added.
type ListAgent struct {
	Name        string       `json:"name"`
	Project     *ListProject `json:"project,omitempty"`
	Position    string       `json:"position"`
	Program     string       `json:"program"`
	Model       string       `json:"model,omitempty"`
	State       string       `json:"state"`
	NeedsYou    bool         `json:"needs_you"`
	Folder      string       `json:"folder,omitempty"`
	Origin      string       `json:"origin,omitempty"`
	TmuxSession string       `json:"tmux_session,omitempty"`
	TmuxPane    string       `json:"tmux_pane,omitempty"`
	StartedAt   string       `json:"started_at,omitempty"`
}

// ListProject is the project an agent sits under. Folder is left out for
// Personal, which has none.
type ListProject struct {
	Name   string `json:"name"`
	Folder string `json:"folder,omitempty"`
}

// ListAgent is the row in the public words; false for a row that is not one
// agent (a heading, a note, the Recent group).
func (r HeadlessRow) ListAgent() (ListAgent, bool) {
	l := r.Listing
	if !l.Agent {
		return ListAgent{}, false
	}
	a := ListAgent{
		Name: r.Name, Position: l.Position, Program: l.Program, Model: l.Model,
		State: l.State, NeedsYou: l.NeedsYou, Folder: l.Folder, Origin: l.Origin,
	}
	if r.ProjectID != "" {
		a.Project = &ListProject{Name: r.ProjectName, Folder: l.ProjectFolder}
	}
	if !r.Worker { // a worker has no pane of its own: its lead's pane shows it
		a.TmuxSession = r.TmuxName
		if machines.ValidPane(r.Pane) {
			a.TmuxPane = r.Pane
		}
	}
	if !l.Started.IsZero() {
		a.StartedAt = l.Started.UTC().Format(time.RFC3339)
	}
	return a, true
}
