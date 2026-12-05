package agentsview

import (
	"os"
	"path/filepath"

	"github.com/michaelnkr808/arbor/internal/claudecode"
)

// backgroundCommandsOf reads the background commands under a Claude process
// (a var so tests can stand in).
var backgroundCommandsOf = claudecode.BackgroundCommands

// ownProgram is the file name of the program running this Arbor (a var so
// tests can stand in), "" when it can't be told.
var ownProgram = func() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return filepath.Base(exe)
}()

// BackgroundCommands lists the short names of the commands still running in
// the background under the Claude process pid (a dev server, a long build).
// They would die with the agent. The reason is "" when it could be read and
// "can't check" when it could not; then the names mean nothing.
//
// Arbor's own program is left out: Claude Code runs the owner's status line
// command as a child of the agent, and that command can be this Arbor's own
// executable (its statusline subcommand, cmd/arbor/statusline.go). It ends in a
// moment and nothing of the owner's dies with it, so it must not keep :close,
// p or :restart from stopping the agent. Only a command whose program file
// name is exactly the one running this Arbor is left out.
func (m *State) BackgroundCommands(pid int) ([]string, string) {
	names, err := backgroundCommandsOf(pid)
	if err != nil {
		return nil, "can't check"
	}
	var kept []string
	for _, n := range names {
		if ownProgram != "" && n == ownProgram {
			continue
		}
		kept = append(kept, n)
	}
	return kept, ""
}
