package agentops

import (
	"errors"
	"fmt"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/llm"
	"github.com/michaelnkr808/arbor/internal/llm/codexp"
	"github.com/michaelnkr808/arbor/internal/llm/headless"
	"github.com/michaelnkr808/arbor/internal/llm/opencodep"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// This file is how the agent actions pick the model that writes a summary (an
// agent fold's, a shipped pull request's) and the key that starts a fold.

// ErrClaudeMissing is the plain-words problem when Claude Code is selected
// but the claude program is not installed.
var ErrClaudeMissing = errors.New("Claude Code isn't installed (the claude program was not found on PATH). " +
	"Install it, or switch to Codex on the Settings page (Backends).")

// ErrCodexMissing is the same for Codex.
var ErrCodexMissing = errors.New("Codex isn't installed (the codex program was not found on PATH). " +
	"Install it, or switch to Claude Code on the Settings page (Backends).")

var ErrOpenCodeMissing = errors.New("OpenCode isn't installed (the opencode program was not found on PATH). " +
	"Install it, or choose another program for this identity.")

// ProviderFor is activeProvider with an optional model name. A provider is
// built for one model, so asking for a different model for one request (a
// node's own model) means building a provider for it. An empty name
// means the model in the settings.
func (m *State) ProviderFor(modelName string) (llm.Provider, error) {
	id := m.host.SelectedProvider()
	model := modelName
	if model == "" {
		model = m.host.EffectiveModel()
	}
	return m.buildProvider(id, model, m.host.ProviderEffort(id))
}

// buildProvider makes the provider for one provider id, model and effort. An
// empty model means that provider has none set. The error text is fit for the
// status bar. providerFor uses it for the selected provider; providerForRole
// for the provider a role names.
func (m *State) buildProvider(id, model, effort string) (llm.Provider, error) {
	name := keys.DisplayName(id)
	openCode := id == programs.IDOpenCode
	if openCode {
		name = programs.ByID(id).Name
	}
	if model == "" && !openCode {
		return nil, fmt.Errorf("No %s model set; set one on the Settings page (Backends)", name)
	}
	p, err := m.Factory(id, model, effort)
	if errors.Is(err, headless.ErrNotInstalled) {
		return nil, ErrClaudeMissing
	}
	if errors.Is(err, codexp.ErrNotInstalled) {
		return nil, ErrCodexMissing
	}
	if errors.Is(err, opencodep.ErrNotInstalled) {
		return nil, ErrOpenCodeMissing
	}
	if err != nil {
		return nil, fmt.Errorf("Could not start %s: %v", name, err)
	}
	return p, nil
}

// StartFold begins folding the agent node under the tree cursor (key u).
func (m *State) StartFold() tea.Cmd {
	node := m.host.CursorNode()
	if node.Type == tree.NodeAgent {
		return m.startAgentFold(node) // an agent branch or worktree agent (agentfold.go)
	}
	m.host.SetNotice("Only an agent can be folded")
	return nil
}
