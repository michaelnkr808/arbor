package agentops

import (
	"errors"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/llm"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// This file lets the summary job choose its own backend through a role.
//
// The idea in plain words: when you fold an agent, Arbor can write the
// summary with a different (cheaper) model than its usual one. The Fold role
// says which backend (Claude Code or Codex), model and effort to use. With no
// such role, or when its backend is not ready, the job uses the current
// provider, and the status bar says so when a role was there but could not be
// used.

// The names of the roles these two jobs look for.
const (
	roleFoldName = "Fold"
)

// ErrNoRole means there is no role to use for a job: no role of that name,
// or a backend that cannot run headless turns. The job then simply
// uses the current provider, with no notice.
var ErrNoRole = errors.New("no identity for this job")

// ProviderForRole builds the provider for the role called name, from the
// role's backend, model and effort. A model or effort the role leaves out
// comes from that provider's own settings.
//
// It returns errNoRole when there is nothing to use, and any other error
// (fit for the status bar) when there is a role but it can't be used now: its
// backend is one Arbor no longer supports, it is not a headless role, or its
// backend is not ready (not installed, not logged in).
func (m *State) ProviderForRole(name string) (llm.Provider, error) {
	roles, _, err := m.host.Workspace().LoadRoles()
	if err != nil {
		return nil, ErrNoRole
	}
	role, ok := workspace.FindRole(roles, name)
	short := common.CleanLine(role.Name, 18)
	if !ok || !workspace.CanDo(role.Backend, workspace.RoleHeadless) {
		return nil, ErrNoRole
	}
	if role.Kind != workspace.RoleHeadless {
		return nil, errors.New("The " + short + " identity is a " + string(role.Kind) + " identity, not a headless one")
	}
	// A role's backend is named like the provider that runs it.
	id := role.Backend
	if why := m.host.BackendNotReady(id); why != "" {
		return nil, errors.New("The " + short + " identity's backend " + common.BackendName(id) + " isn't ready (" + why + ")")
	}
	model := role.Model
	if model == "" {
		model = m.host.ProviderModel(id)
	}
	effort := role.Effort
	if effort == "" {
		effort = m.host.ProviderEffort(id)
	}
	return m.buildProvider(id, model, effort)
}

// providerForJob is the provider for a small job (a fold, a worker): the
// provider of the role called roleName when that can be used, else whatever
// current builds. When a role exists but can't be used, the status bar says
// so and that the current provider is used instead.
func (m *State) providerForJob(roleName string, current func() (llm.Provider, error)) (llm.Provider, error) {
	p, err := m.ProviderForRole(roleName)
	switch {
	case err == nil:
		return p, nil
	case errors.Is(err, ErrNoRole):
		return current()
	}
	m.host.SetNotice(err.Error() + "; using your current provider")
	return current()
}

// foldProvider is the provider for folding a node: the Fold role's, else the
// node's own provider.
func (m *State) foldProvider(nodeProvider func() (llm.Provider, error)) (llm.Provider, error) {
	return m.providerForJob(roleFoldName, nodeProvider)
}
