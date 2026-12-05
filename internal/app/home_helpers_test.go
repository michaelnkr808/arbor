package app

import (
	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/codexusage"
)

// The Codex usage read lives in internal/codexusage. These small helpers
// answer the whole-Model tests through that package.

type codexUsageMsg = codexusage.CodexUsageMsg

const (
	codexUsageEvery   = codexusage.CodexUsageEvery
	codexUsageBackoff = codexusage.CodexUsageBackoff
)

// codexUsageCmd is the Codex read Home asks for when one is due.
func (m *Model) codexUsageCmd() tea.Cmd { return m.codexUse.Cmd(m.homeHost()) }

// handleCodexUsage records the answer of a Codex read.
func (m *Model) handleCodexUsage(msg codexUsageMsg) { m.codexUse.Handle(msg) }
