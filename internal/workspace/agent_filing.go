package workspace

import (
	"errors"
	"path/filepath"
	"time"
)

// An agent normally sits under the project whose folder it works in. "File
// under a project" (the m key) lets the owner say "this agent belongs to that
// project" for an agent that works somewhere else. The choice is stored by
// tmux session name in <home>/agent_projects.json, one file for every project,
// the same way notes are (agent_notes.go): a tmux session name is already
// unique on the machine, and it does not change when the agent runs /clear.
// Unlike a note, a filing is dropped when its agent is gone (see
// ForgetAgentFilings), so a later session that reuses the name starts out
// under its own folder's project.

// AgentFiling is one saved choice: the project an agent was filed under and
// when.
type AgentFiling struct {
	ProjectID string    `json:"project"`
	At        time.Time `json:"at"`
}

func (w *Workspace) agentFilingPath() string {
	return filepath.Join(w.home, "agent_projects.json")
}

// AgentFilings returns every filing, keyed by tmux session name. A missing
// file is an empty map.
func (w *Workspace) AgentFilings() (map[string]AgentFiling, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.loadAgentFilings()
}

// SetAgentFiling files an agent under a project. An empty agent or project is
// ignored.
func (w *Workspace) SetAgentFiling(agent, projectID string) error {
	if agent == "" || projectID == "" {
		return nil
	}
	lock, err := w.lockHomeFile(agentFilingLock, errFilingBusy)
	if err != nil {
		return err
	}
	defer lock.Release()
	w.mu.Lock()
	defer w.mu.Unlock()
	all, err := w.loadAgentFilings()
	if err != nil {
		return err
	}
	all[agent] = AgentFiling{ProjectID: projectID, At: w.now()}
	return writeJSON(w.agentFilingPath(), all)
}

// ClearAgentFiling takes an agent back to the automatic place. An agent with
// no filing is left alone and nothing is written.
func (w *Workspace) ClearAgentFiling(agent string) error {
	return w.ForgetAgentFilings(func(name string, _ AgentFiling) bool { return name == agent })
}

// ForgetAgentFilings removes every filing the function says yes to and saves
// the file only when something was removed. The poll uses it to drop the
// filings of agents that are gone and of projects that were removed. It looks
// first without the file lock, so a poll that drops nothing never waits for
// it; a change reads the file again under the lock. When another window holds
// the lock, nothing is dropped this time and no error is returned: the next
// poll tries again.
func (w *Workspace) ForgetAgentFilings(drop func(agent string, f AgentFiling) bool) error {
	w.mu.Lock()
	all, err := w.loadAgentFilings()
	w.mu.Unlock()
	if err != nil {
		return err
	}
	drops := false
	for name, f := range all {
		if drop(name, f) {
			drops = true
			break
		}
	}
	if !drops {
		return nil
	}
	lock, err := w.lockHomeFile(agentFilingLock, errFilingBusy)
	if errors.Is(err, errFilingBusy) {
		return nil
	}
	if err != nil {
		return err
	}
	defer lock.Release()
	w.mu.Lock()
	defer w.mu.Unlock()
	if all, err = w.loadAgentFilings(); err != nil {
		return err
	}
	removed := false
	for name, f := range all {
		if drop(name, f) {
			delete(all, name)
			removed = true
		}
	}
	if !removed {
		return nil
	}
	return writeJSON(w.agentFilingPath(), all)
}

// agent_projects.json is shared by every Arbor window: each change of it holds
// this file lock in Arbor's home (see projectsLock).
const agentFilingLock = "agent_projects.lock"

var errFilingBusy = errors.New("another Arbor window is busy with agent_projects.json; try again")

// loadAgentFilings reads agent_projects.json. The caller holds w.mu.
func (w *Workspace) loadAgentFilings() (map[string]AgentFiling, error) {
	all := map[string]AgentFiling{}
	if _, err := readJSON(w.agentFilingPath(), &all); err != nil {
		return map[string]AgentFiling{}, err
	}
	if all == nil {
		all = map[string]AgentFiling{} // a file holding "null"
	}
	return all, nil
}
