package settingsview

import (
	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// State is everything the Settings page keeps: the saved settings, which of
// the two subscriptions is ready, and the page's own cursor and text boxes.
// The shell holds one.
//
// The idea in plain words: Arbor's own small jobs (the summaries, a review,
// the usage refresh) run on one of the owner's subscriptions, Claude Code or
// Codex. Nothing here takes or stores an API key.
type State struct {
	Settings     keys.Settings
	SettingsPath string
	Ready        map[string]bool   // the provider's program is there (and, for Codex, logged in)
	NotReady     map[string]string // why a provider is not ready, in a few words

	// Codex's check starts a program, so it runs in the background. Until its
	// answer arrives (CodexKnown false) Codex counts as "checking…".
	CodexWanted bool         // a check should be started by the next CodexCheckCmd
	CodexKnown  bool         // an answer has arrived
	CodexWhy    string       // the answer: "" means ready
	page        settingsPage // the Settings page's cursor and text box (page.go)
	rules       workspace.Rules
	onPath      map[string]bool
	inFile      string
}

// New makes the Settings state from the settings already loaded from
// settingsPath.
func New(h Host, settings keys.Settings, settingsPath string) *State {
	s := &State{Settings: settings, SettingsPath: settingsPath, inFile: fileForm(settings)}
	s.RefreshReady()
	s.refreshRules()
	// Codex is judged when its check answers (HandleCodexStatus), not here.
	if s.Settings.Provider == keys.Codex {
		s.CodexWanted = true
	}
	return s
}

// NotReadyFor says why a provider is not ready ("" when ready).
func (s *State) NotReadyFor(id string) string {
	if id != keys.Codex {
		return common.NotReadyText(id)
	}
	if !s.CodexKnown {
		return "checking…"
	}
	return s.CodexWhy
}

// CodexStatusMsg carries the answer of the background Codex check.
type CodexStatusMsg struct{ Why string }

// CodexCheckCmd starts the background Codex login check if one is wanted (at
// startup with Codex selected, on opening Settings, on a switch of provider).
// It returns nil otherwise, so a user who never touches Codex never starts a
// codex process. The check runs as a Cmd, off the Update loop.
//
// The shell calls it after every key and every message, so it also starts
// the MCP tab's background read of Claude Code's files when the tab asked
// for one (mcp.go).
func (s *State) CodexCheckCmd() tea.Cmd {
	mcp := s.mcpReadCmd()
	if !s.CodexWanted {
		return mcp
	}
	s.CodexWanted = false
	codex := func() tea.Msg { return CodexStatusMsg{Why: common.CodexStatus()} }
	if mcp == nil {
		return codex
	}
	return tea.Batch(codex, mcp)
}

// HandleCodexStatus records the answer of the Codex check. When Codex is the
// selected provider and is not ready, the status bar says so (ReadyNotice).
func (s *State) HandleCodexStatus(msg CodexStatusMsg) {
	s.CodexKnown, s.CodexWhy = true, msg.Why
	s.RefreshReady()
}

// RefreshReady asks each provider whether it is ready: for Claude Code "the
// claude program is on PATH", for Codex "codex is on PATH and logged in" (the
// last answer of the background check).
func (s *State) RefreshReady() {
	ready := map[string]bool{}
	notReady := map[string]string{}
	for _, p := range keys.Providers() {
		why := s.NotReadyFor(p.ID)
		ready[p.ID] = why == ""
		notReady[p.ID] = why
	}
	s.Ready, s.NotReady = ready, notReady
}

// ShortName is the plain name used in notices: "Claude Code" or "Codex".
func ShortName(providerID string) string {
	switch providerID {
	case keys.ClaudeCode:
		return "Claude Code"
	case keys.Codex:
		return "Codex"
	}
	return keys.DisplayName(providerID)
}

// EffectiveModel is the model to use now: the selected provider's saved or
// default model.
func (s *State) EffectiveModel() string { return s.Settings.Model(s.Settings.Provider) }

// ReadyNotice is the status bar reminder when the selected provider is not
// ready (claude not on PATH, Codex not logged in), or "" when it is.
func (s *State) ReadyNotice() string {
	provider := s.Settings.Provider
	if s.Ready[provider] {
		return ""
	}
	return ShortName(provider) + " is not ready (" + s.NotReady[provider] + ")"
}

// ---- the switch: s on Home and on the Settings page ----

func (s *State) askReadiness() {
	if !s.CodexKnown {
		s.CodexWanted = true
	}
}

// ToggleProvider is s: move Arbor's own jobs to the other subscription, when
// it is ready. On success it saves the choice so the next start keeps it.
func (s *State) ToggleProvider(h Host) {
	// Codex is only checked when something asks. Ask now, so the next s can
	// use it if it turns out to be logged in.
	s.askReadiness()
	s.RefreshReady()
	target := s.otherProvider()
	if !s.Ready[target] {
		h.Notice(ShortName(target) + " is not ready (" + s.NotReady[target] + "), so I can't switch")
		return
	}
	next, err := keys.UpdateSettings(s.SettingsPath, s.Settings, func(st *keys.Settings) { st.Provider = target })
	if err != nil {
		h.Notice("Could not save the settings, so the provider stays: " + err.Error())
		return
	}
	s.take(h, next)
	h.Notice("Now using " + keys.DisplayName(target)) // the name already says "your subscription"
}

// otherProvider is the subscription that is not selected.
func (s *State) otherProvider() string {
	if s.Settings.Provider == keys.Codex {
		return keys.ClaudeCode
	}
	return keys.Codex
}
