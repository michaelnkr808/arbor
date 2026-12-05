// Package tmuxdesk lets Arbor work with Claude Code agents that live in tmux
// sessions: find which tmux session hosts an agent, start a new agent in a
// named session, and show an agent's real pane beside Arbor (sidebar.go) so
// the owner never has to leave Arbor.
//
// The idea: the owner runs one Claude Code agent per tmux session. Claude
// Code can tell Arbor each agent's process id; tmux can tell Arbor each pane's
// process id and session name. Joining the two by process ancestry says which
// session an agent is in. The only thing read from a pane's screen is
// CapturePane, for the preview of the selected agent.
//
// Everything hangs off a Desk, made with New. The names the task asks for are
// its methods: Available, InTmux, OwnSession, Sessions, PaneOwners, Resolve
// (and ParentTable plus the plain function ResolveIn for many pids at once),
// Start, and the Sidebar made with NewSidebar (Toggle, OpenAttach, Focus, Hide).
// A viewer (viewer.go: StartViewer, CloseViewer, ToggleViewer) is the pane
// that shows another computer's agent through ssh.
// Tests change the fields of the Desk (the tmux and claude programs, the
// environment lookup, the process-table lookup) instead of patching globals.
//
// # Safety rules built into the package
//
//   - Every child process gets an environment without ANTHROPIC_API_KEY,
//     ANTHROPIC_AUTH_TOKEN, OPENAI_API_KEY, GEMINI_API_KEY, GOOGLE_API_KEY, CODEX_API_KEY,
//     CLAUDE_CODE_USE_BEDROCK, CLAUDE_CODE_USE_VERTEX and
//     CLAUDE_CODE_USE_FOUNDRY (the same list as internal/claudecode), and the
//     agent that Start creates is run through "/usr/bin/env -u NAME ..." for
//     the same names (see "Starting" below for why that is needed). The
//     absolute path matters: the new session looks programs up in the tmux
//     server's PATH, not Arbor's.
//   - Every call except the interactive attach takes a context and has its
//     own timeout.
//   - Start only creates a detached session. It never attaches.
//   - --dangerously-skip-permissions is added only when StartOptions asks for
//     it. The Permission option takes Claude Code's modes except
//     bypassPermissions. The free-form Args accept only an allowlist
//     (--verbose, --effort LEVEL, --name NAME, --add-dir PATH); every other
//     argument, including empty ones, is refused.
//   - ExtraEnv adds NAME=value words after the "env -u" options, but only for
//     names of the form ARBOR_NAME (capitals, digits, underscores) and values
//     without a newline; anything else is refused before tmux is called.
//   - The working folder must be given, is made absolute, and may not contain
//     "#": tmux expands #(command) in the value of -c and would run it.
//   - Session names are sanitized and must match
//     ^[A-Za-z0-9][A-Za-z0-9_-]{0,40}$ before they reach a command line.
//     Targets use tmux's exact-match form "=name", so a name is never taken
//     for a prefix of another or for a flag.
//   - Arbor never kills, renames or reads another session. Ending an agent is
//     done by jumping into it and quitting claude.
//
// # What the spike found (tmux 3.6b, claude 2.1.321, macOS, 2026-11-09)
//
// All checks used private tmux servers (socket names arbor-live-*) so the
// owner's own sessions were never touched.
//
// Mapping a pid to a session: "tmux list-panes -a -F
// '#{session_name}<tab>#{pane_pid}'" prints one line per pane. The pane pid
// is the first process tmux started in the pane. Three shapes were checked:
//
//   - A program started directly as the pane command (new-session ... --
//     env -u ... claude): the program's pid IS the pane pid. "env" replaces
//     itself with claude, so the pid does not change. A real claude started
//     this way showed the same pid in "claude agents --json" and in list-panes.
//   - A program started by a shell that is the pane's first process (claude
//     typed at a shell prompt, or "sh -c 'sleep; true'"): the pid is a direct
//     child of the pane pid.
//   - The owner's claude-in-tmux function passes a command string, which tmux
//     hands to a shell; either of the two shapes above can result.
//
// So Resolve walks parents ("ps -o ppid= -p N") from the agent's pid until a
// pane pid is found. A claude in a plain
// terminal, has a chain ending at pid 1 (launchd) without meeting a pane, and
// Resolve says "not in tmux". The walk stops at pid 1 or 0, at a process that
// is not in the snapshot, at a loop, or after 64 steps. That bounds the walk
// but does not defend against pid reuse: if a pid number is recycled by a
// different process, the walk happily follows the new process's parents. The
// protection is to resolve pids taken from a fresh agents list in the same
// round as the pane list and process snapshot (ParentTable is one `ps` call
// for the whole round; ResolveIn then needs no further program).
//
// Jumping (switch-client, tmux attach) was removed in Revision 13: no key
// leaves Arbor any more. Enter shows the agent beside Arbor instead (see
// sidebar.go).
//
// Starting: "tmux new-session -d -s NAME -c DIR -- /usr/bin/env -u KEY... /path/claude
// --append-system-prompt-file FILE" works, with the arguments after "--" run
// directly (no shell, so no quoting). Two things in the spike decided the
// design:
//
//   - A new session's processes get the tmux SERVER's environment, not the
//     environment of the tmux command that created them. A key variable that
//     the server was started with reaches every new session (checked: a
//     server started with ANTHROPIC_API_KEY and OPENAI_API_KEY handed both to
//     the program in a new session, while GEMINI_API_KEY set only on the
//     creating command did not arrive). The owner's server, at the time of the
//     spike, had none of the names in its global environment, but any shell
//     that exports one and starts tmux would put it there. "new-session -e
//     NAME=" only sets the variable to an empty string, so the name still
//     exists. Wrapping the program in "env -u NAME" removes it; the check of
//     the new program's environment names showed none left.
//   - The server's PATH, not Arbor's, is what a bare "claude" would be looked
//     up in, so Start resolves claude to an absolute path first.
//
// Starting a session whose name exists is avoided by asking "tmux
// has-session -t =name" (status 1 means free) and adding -2, -3, ... like the
// owner's shell function. Start checks, then creates; if another program
// creates the same name in between, tmux itself refuses ("duplicate session")
// and that text is returned.
//
// Quitting a claude from outside: sending "/exit" and Enter with send-keys to
// the session's pane ends claude; the pane closes and so does the session.
//
// One surprise worth remembering: tmux runs a pane command string through the
// user's shell, and zsh reads a bare =name as "look up the command called
// name". Anything that builds a shell line with these targets must quote
// them. Arbor does not: exec.Command and tmux's own argument form involve no
// shell.
package tmuxdesk
