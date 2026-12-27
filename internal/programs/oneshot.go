package programs

import (
	"path/filepath"
	"strings"
)

type invocation struct {
	jobs       []string
	jobFlags   []string
	valueFlags []string
	plainFlags []string
	forkFlags  []string
}

var codexInvocation = invocation{
	jobs: []string{
		"exec", "e", "review", "login", "logout", "mcp", "mcp-server", "plugin", "app-server", "remote-control",
		"app", "completion", "update", "doctor", "sandbox", "debug", "apply", "a", "queue", "archive", "delete",
		"unarchive", "migrate-rollouts", "migrate-nfs-db", "exec-server", "features", "help",
	},
	jobFlags: []string{"-h", "--help", "-V", "--version"},
	valueFlags: []string{
		"-c", "--config", "--enable", "--disable", "--remote", "--remote-auth-token-env", "-m", "--model", "--local-provider", "-p", "--profile", "-s", "--sandbox", "-C", "--cd", "--add-dir",
		"-a", "--ask-for-approval", "--env",
	},
	plainFlags: []string{
		"--strict-config", "--oss", "--approve-for-me", "--dangerously-bypass-approvals-and-sandbox",
		"--dangerously-bypass-hook-trust", "--worktree", "--search", "--no-alt-screen", "--no-daemon",
		"--yolo", "--cloud", "--all", "--include-non-interactive",
	},
}

var openCodeInvocation = invocation{
	jobs: []string{
		"upgrade", "update", "uninstall", "acp", "api", "debug", "auth", "mcp", "plugin", "models", "stats", "run",
		"session", "service", "reload", "machine", "pair", "serve", "export", "import", "github", "web", "agent",
		"completion", "pr",
	},
	jobFlags:   []string{"-h", "--help", "-v", "--version", "--completions"},
	valueFlags: []string{"--server", "-s", "--session", "-p", "--prompt", "--log-level"},
	plainFlags: []string{"--standalone", "--auto", "-c", "--continue", "--print-logs"},
}

var grokInvocation = invocation{
	jobs: []string{
		"about", "agent", "agent-host", "ah", "automations", "bedrock", "clone", "cloud", "completions", "doctor", "du",
		"disk-usage", "env", "export", "generate-rule", "rule", "help", "inspect", "leader", "login", "logout", "mcp",
		"memory", "models", "persist", "plugin", "sessions", "setup", "team", "trace", "update", "usage", "version", "v",
		"whoami", "worker", "worktree", "wrap",
	},
	jobFlags: []string{"-h", "--help", "-v", "--version", "-p", "--single", "--prompt-file", "--prompt-json"},
	valueFlags: []string{
		"--add-dir", "--agent", "--agents", "--allow", "--allowedTools", "--allowed-tools", "--cwd", "--debug-file", "--deny",
		"--disallowedTools", "--disallowed-tools", "--json-schema", "--leader-socket", "-m", "--model", "--max-turns",
		"--output-format", "--permission-mode", "--reasoning-effort", "--effort", "--rules", "-s", "--session-id", "--sandbox",
		"--system-prompt", "--system-prompt-file", "--system-prompt-override", "--tools", "--worktree-ref", "--ref",
	},
	plainFlags: []string{
		"--always-approve", "-c", "--continue", "--debug", "--disable-web-search", "--fork-session", "--fullscreen",
		"--include-partial-messages", "--memory-flush", "--minimal", "--no-alt-screen", "--no-memory", "--no-plan",
		"--no-subagents", "--oauth", "--restore-code", "--verbatim", "-r", "--resume", "-w", "--worktree",
	},
	forkFlags: []string{"--fork-session", "-w", "--worktree"},
}

var antigravityInvocation = invocation{
	jobs: []string{
		"acp", "agent", "agents", "changelog", "conversations", "help", "install", "login", "logout", "mcp", "mic-serve",
		"models", "plugin", "plugins", "remote-control", "update", "usage",
	},
	jobFlags: []string{"-h", "-help", "--help", "-p", "-print", "--print", "-prompt", "--prompt"},
	valueFlags: []string{
		"--add-dir", "--agent", "--conversation", "-r", "--resume", "--effort", "--input-format", "--json-schema", "--log-file",
		"--mode", "--model", "--output-format", "--print-timeout", "--project", "--settings", "-i", "--prompt-interactive",
	},
	plainFlags: []string{
		"-c", "--continue", "--dangerously-skip-permissions", "--disable-slash-commands", "--new-project", "--remote-agent",
		"--remote-control", "--sandbox",
	},
}

var museInvocation = invocation{
	jobs: []string{
		"exec", "config", "export", "trace", "model-profile", "skills", "voice", "plugins", "sandbox", "schema",
		"serve", "attach", "acp", "session-message", "sessions", "mcp", "auth", "login", "logout", "usage", "init", "help",
	},
	jobFlags: []string{"-h", "--help", "-V", "--version"},
	valueFlags: []string{
		"--agents", "--provider", "--preset", "--model", "--contributor-mode", "-c", "--config", "--reasoning-effort",
		"--effort", "--base-url", "--image", "--workspace", "--worktree-base", "--worktree-existing", "--approval-mode",
		"--permission-profile", "--approval-judge", "--echo-delay-ms", "--sandbox-network",
	},
	plainFlags: []string{
		"-w", "--worktree", "--parallel-tool-calls", "--no-parallel-tool-calls", "--subagent-worktree-isolation",
		"--no-session-log", "--yolo", "--disable-request-user-input", "--trust-workspace", "--disable-approval",
		"--disable-sandbox", "--disable-write", "--disable-shell", "--enable-shell-tool",
	},
}

func (k Kind) programArgs(command []string) ([]string, bool) {
	for i := 0; i < len(command) && i < 2; i++ {
		base := strings.TrimSuffix(filepath.Base(command[i]), ".js")
		if base == k.Program || base == k.Process() {
			return command[i+1:], true
		}
		if i == 0 && base != "node" {
			break
		}
	}
	return nil, false
}

func (k Kind) OneShot(command []string) bool {
	if !k.Known() || k.Program == "" {
		return false
	}
	args, ok := k.programArgs(command)
	if !ok {
		return false
	}
	inv := k.invocation
	for i := 0; i < len(args); i++ {
		w := args[i]
		switch {
		case w == "--" || w == "":
			return false
		case !strings.HasPrefix(w, "-"):
			return contains(inv.jobs, w)
		}
		name, _, hasValue := strings.Cut(w, "=")
		switch {
		case contains(inv.jobFlags, name):
			return true
		case contains(inv.valueFlags, name):
			if !hasValue {
				i++
			}
		case contains(inv.plainFlags, name) && !hasValue:
		default:
			return false
		}
	}
	return false
}

func contains(list []string, w string) bool {
	for _, x := range list {
		if x == w {
			return true
		}
	}
	return false
}

var wrapperPrograms = []string{"node", "bun", "sh", "bash", "zsh", "dash"}

func (k Kind) RunBy(command []string) (runs, wrapped bool) {
	named := func(word string) bool {
		base := strings.TrimSuffix(filepath.Base(word), ".js")
		return base == k.Program || base == k.Process()
	}
	switch {
	case !k.Known() || k.Program == "" || len(command) == 0:
		return false, false
	case named(command[0]):
		return !k.OneShot(command), false
	case len(command) > 1 && contains(wrapperPrograms, filepath.Base(command[0])) && named(command[1]):
		return !k.OneShot(command[1:]), true
	}
	return false, false
}
