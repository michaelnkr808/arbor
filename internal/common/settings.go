package common

import (
	"os"
	"os/exec"
	"strings"

	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// BackendName is the name drawn for a backend.
func BackendName(id string) string {
	switch id {
	case workspace.BackendClaudeCode:
		return "Claude Code"
	case workspace.BackendCodex:
		return "Codex"
	case workspace.BackendGrok:
		return "Grok Build"
	case workspace.BackendAntigravity:
		return "Antigravity"
	case workspace.BackendMuse:
		return "Muse Code"
	case workspace.BackendOpenCode:
		return "OpenCode"
	case "":
		return "any program"
	}
	return keys.DisplayName(id)
}

// ShortBackend is the backend's name cut down for the narrow list.
func ShortBackend(backend string) string {
	switch backend {
	case workspace.BackendClaudeCode:
		return "claude"
	case "":
		return workspace.BackendAny
	}
	return backend
}

// RoleDetail is the faint note after a role's name in the picker.
func RoleDetail(r workspace.Role) string {
	parts := []string{ShortBackend(r.Backend)}
	if r.Model != "" {
		parts = append(parts, "model "+r.Model)
	}
	switch {
	case r.Backend != "" && !workspace.CanDo(r.Backend, workspace.RoleAgent):
		parts = append(parts, "backend can't do this")
	}
	return CleanLine(strings.Join(parts, ", "), 60)
}

// ReadHead returns up to limit bytes from the start of a file, or "" if it
// can't be read.
func ReadHead(path string, limit int) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	buf := make([]byte, limit)
	n, _ := f.Read(buf)
	return string(buf[:n])
}

// EditorCommand builds the command that opens path in the user's editor. The
// editor is, in this order: the "editor" setting from the Settings page, then
// $VISUAL, then $EDITOR, then nvim if it is on the PATH, then vi. The first
// three may carry arguments, like "code -w".
func EditorCommand(setting, path string) *exec.Cmd {
	fields := strings.Fields(setting)
	if len(fields) == 0 {
		fields = strings.Fields(os.Getenv("VISUAL"))
	}
	if len(fields) == 0 {
		fields = strings.Fields(os.Getenv("EDITOR"))
	}
	if len(fields) == 0 {
		fields = []string{"vi"}
		if _, err := exec.LookPath("nvim"); err == nil {
			fields = []string{"nvim"}
		}
	}
	cmd := exec.Command(fields[0], append(fields[1:], path)...)
	cmd.Env = keys.Environ(nil) // the editor never sees an AI key
	return cmd
}
