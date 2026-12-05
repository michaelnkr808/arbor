// Package codexusage is the Codex usage read for the one screen's usage figure.
// It follows the pattern of the other view packages: the package owns its state
// and behaviour and asks the shell for the few things it needs through the Host
// interface below.
package codexusage

import (
	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
)

// CodexLogin is what the shell knows about the Codex login check.
type CodexLogin struct {
	Known  bool   // the check has answered
	Why    string // why Codex is not usable, "" when it is
	Chosen bool   // Codex is the chosen provider (its check runs at start-up)
}

// Host is what the Codex usage read needs from the shell, and nothing more.
type Host interface {
	// CodexLogin is the state of the Codex login check; AskCodexCheck notes
	// that the usage read wants it and returns the command that runs it.
	CodexLogin() CodexLogin
	AskCodexCheck() tea.Cmd
	// CurrentView is the view that is showing.
	CurrentView() common.ViewKind
}
