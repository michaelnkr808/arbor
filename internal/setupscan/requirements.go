package setupscan

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
)

// requirements checks what Arbor needs: tmux, claude, git and gh (optional).
func requirements(sys System) []Requirement {
	darwin := runtime.GOOS == "darwin"
	pick := func(mac, other string) string {
		if darwin {
			return mac
		}
		return other
	}
	claude := program(sys, "claude", []string{"--version"}, false, "Claude Code itself",
		"install Claude Code (https://docs.anthropic.com/en/docs/claude-code/setup), then run claude once to log in")
	if others := otherAgentPrograms(sys); claude.Status == Missing && len(others) > 0 {
		claude.Optional = true
		claude.Detail = "not found; Arbor still starts " + strings.Join(others, ", ") + " agents, which it found"
	}
	tmux := program(sys, "tmux", []string{"-V"}, false, "Arbor runs inside tmux and shows agents beside itself with it",
		HowToInstallTmux(runtime.GOOS, os.Geteuid() == 0, sys.LookPath).Hint)
	if tmux.Status == Ready && TmuxTooOld(tmux.Detail) {
		tmux.Status = Broken
		tmux.Detail += ", older than Arbor needs (" + TmuxNeeds + " or later)"
		tmux.Fix = "update tmux to " + TmuxNeeds + " or later"
	}
	out := []Requirement{
		tmux,
		claude,
		program(sys, "git", []string{"--version"}, false, "each agent gets its own worktree",
			pick("xcode-select --install", "install git with your package manager (for example: sudo apt install git)")),
		// gh is only looked up: running it, even gh --version, makes it write
		// a device id under ~/.local/state.
		program(sys, "gh", nil, true, "only for opening pull requests",
			pick("brew install gh", "see https://cli.github.com")),
	}
	return out
}

func otherAgentPrograms(sys System) []string {
	var found []string
	for _, k := range programs.All() {
		if k.IsClaudeCode() {
			continue
		}
		if _, err := sys.LookPath(k.Program); err == nil {
			found = append(found, k.Name)
		}
	}
	return found
}

// program checks one program: found on PATH, and runs args (a --version
// that writes nothing; tmux -V, git --version and claude --version leave no
// file behind). No args: it is only looked up.
func program(sys System, name string, args []string, optional bool, why, fix string) Requirement {
	req := Requirement{Name: name, Optional: optional}
	path, err := sys.LookPath(name)
	if err != nil {
		req.Status, req.Detail, req.Fix = Missing, "not found ("+why+")", fix
		return req
	}
	if len(args) == 0 {
		req.Status, req.Detail = Ready, "found at "+Tilde(path, sys.UserHome)
		return req
	}
	out, err := sys.Run(path, args...)
	if err != nil {
		said := firstLine(out)
		if said == "" {
			said = err.Error()
		}
		req.Status = Broken
		req.Detail = "found at " + path + ", but " + name + " " + strings.Join(args, " ") + " failed: " + said
		req.Fix = "run " + name + " " + strings.Join(args, " ") + " in a terminal to see what is wrong"
		return req
	}
	req.Status, req.Detail = Ready, firstLine(out)
	if req.Detail == "" {
		req.Detail = path
	}
	return req
}

// firstLine is the first non-empty line of out, cleaned and kept short.
func firstLine(out string) string {
	for _, l := range strings.Split(out, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			return common.CleanLine(l, 100)
		}
	}
	return ""
}

// shellPath writes a path for a command line: as ~/... when that needs no
// quotes, else the whole path in single quotes (a ~ in quotes is not
// expanded).
func shellPath(path, home string) string {
	t := Tilde(path, home)
	plain := true
	for _, c := range t {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("_./~+-", c)) {
			plain = false
			break
		}
	}
	if plain {
		return t
	}
	return "'" + strings.ReplaceAll(path, "'", `'\''`) + "'"
}

// Tilde writes a path under home as ~/..., for reading.
func Tilde(path, home string) string {
	if home == "" || path == "" {
		return path
	}
	home = strings.TrimSuffix(home, string(filepath.Separator))
	switch {
	case path == home:
		return "~"
	case strings.HasPrefix(path, home+string(filepath.Separator)):
		return "~" + path[len(home):]
	}
	return path
}
