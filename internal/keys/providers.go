// Package keys keeps API keys away from Arbor. Arbor's own small jobs (the
// summaries, a review, the usage refresh) run only on the owner's
// subscriptions, Claude Code and Codex, and every program Arbor starts loses
// the API key variables first (env.go, child.go), so a stray key can never
// move the bill to an API account. The package also holds the settings file
// (settings.go), which never contains a key.
package keys

// Provider is one subscription Arbor's own jobs can run on.
type Provider struct {
	ID   string // short stable name, as saved in settings.json
	Name string // what the user sees
}

// Provider IDs. They are also the backend names a role uses.
const (
	ClaudeCode = "claudecode"
	Codex      = "codex"
)

// Providers lists every provider, in the order the Settings page shows them.
func Providers() []Provider {
	return []Provider{
		{ID: ClaudeCode, Name: "Claude Code (your subscription)"},
		{ID: Codex, Name: "Codex (your ChatGPT subscription)"},
	}
}

// Known reports whether id is one of the providers.
func Known(id string) bool {
	for _, p := range Providers() {
		if p.ID == id {
			return true
		}
	}
	return false
}

// DisplayName returns the user-facing name for a provider ID (the ID itself
// if it is unknown).
func DisplayName(id string) string {
	for _, p := range Providers() {
		if p.ID == id {
			return p.Name
		}
	}
	return id
}

// defaultModels maps provider ID to the model used when the user has not
// typed one.
var defaultModels = map[string]string{
	// Claude Code takes a short alias; "sonnet" always means the current one.
	ClaudeCode: "sonnet",
	// The cheapest model the Codex catalog lists ("fast and affordable"); it
	// answered every check on a ChatGPT plan. Same as codexp.DefaultModel.
	Codex: "gpt-6-luna",
}

// DefaultModel returns the default model for a provider ("" if none).
func DefaultModel(id string) string { return defaultModels[id] }
