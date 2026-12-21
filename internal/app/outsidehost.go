package app

import (
	"errors"
	"sync"

	"github.com/michaelnkr808/arbor/internal/agentops"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/llm"
	"github.com/michaelnkr808/arbor/internal/review"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// unattendedReview is what a review nobody watches needs from this window
// (the outside check's reviews and the autopilot's pull request reviews): the
// workspace, the provider factory, the review deps and the user's home. It
// reads only what never changes while Arbor runs, plus the Claude Code model
// setting, copied on the UI thread (outsideSync) before each use.
type unattendedReview struct {
	ws      *workspace.Workspace
	factory agentops.ProviderFactory
	deps    review.Deps
	home    string

	mu    sync.Mutex
	model string
}

// newUnattendedReview makes the one of this window.
func (m *Model) newUnattendedReview() *unattendedReview {
	return &unattendedReview{ws: m.ws, factory: m.tv.Factory, deps: m.reviewDeps, home: m.userHome}
}

func (q *unattendedReview) setModel(model string) {
	q.mu.Lock()
	q.model = model
	q.mu.Unlock()
}

// unattendedHost is the review's Host for a review nobody watches: nothing is
// drawn and no notice is shown.
type unattendedHost struct{ q *unattendedReview }

func (h unattendedHost) Notice(string)                   {}
func (h unattendedHost) LogEvent(string) error           { return nil }
func (h unattendedHost) Workspace() *workspace.Workspace { return h.q.ws }
func (h unattendedHost) PaneSize() (int, int)            { return 80, 24 }
func (h unattendedHost) Spinner() string                 { return "" }
func (h unattendedHost) UserHome() string                { return h.q.home }
func (h unattendedHost) EditorSetting() string           { return "" }
func (h unattendedHost) NextID() int                     { return 1 }
func (h unattendedHost) Deps() review.Deps               { return h.q.deps }
func (h unattendedHost) ClaudeMissing() error            { return errClaudeMissing }
func (h unattendedHost) CodexMissing() error             { return errCodexMissing }

func (h unattendedHost) ModelSetting(provider string) string {
	if provider != keys.ClaudeCode {
		return ""
	}
	h.q.mu.Lock()
	defer h.q.mu.Unlock()
	return h.q.model
}

func (h unattendedHost) CodexModels() []string   { return nil }
func (h unattendedHost) ClaimCodexModels() bool  { return false }
func (h unattendedHost) SetCodexModels([]string) {}
func (h unattendedHost) ReleaseCodexModels()     {}

func (h unattendedHost) NewProvider(provider, model, effort string) (llm.Provider, error) {
	if h.q.factory == nil {
		return nil, errors.New("no provider can be built here")
	}
	return h.q.factory(provider, model, effort)
}
