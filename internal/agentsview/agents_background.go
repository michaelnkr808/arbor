package agentsview

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/codexcli"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// backgroundCommandsOf reads the background commands under a Claude process
// (a var so tests can stand in).
var backgroundCommandsOf = func(pid int) ([]string, error) {
	return claudecode.BackgroundCommandsWithout(pid, tmuxdesk.IsClaudeDaemon)
}

// backgroundCommandsWithout reads them under a process whose program's own
// helpers are left out too (a Codex process and its MCP servers; tests stand
// in with SetBackgroundCommands).
var backgroundCommandsWithout = claudecode.BackgroundCommandsWithout

// backgroundCommandsServed reads them under a process that runs its tools in
// a server of its own (an OpenCode process; tests stand in with
// SetBackgroundCommands).
var backgroundCommandsServed = claudecode.BackgroundCommandsServed

var backgroundCommandsHosted = claudecode.BackgroundCommandsHosted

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
//
// Under a Codex agent Arbor started (a record of this pid), the MCP servers
// Codex runs are left out too: Codex starts each one it has enabled as its
// own child, in a group of its own, for as long as it runs. Which servers
// those are is Codex's own answer (codexServers), asked only when such a
// child is there; a child whose command line is one of them as Codex starts
// it (codexcli.MCPServer.Runs) is Codex's own, not a command it left running.
// When Codex can't be asked, nothing more is left out.
//
// Under an OpenCode agent Arbor started, OpenCode's own server is left out:
// with --standalone OpenCode starts it as its own child, in a group of its
// own, for as long as it runs ("opencode serve --stdio --port 0", the same
// program file). OpenCode runs the agent's shell commands under that server,
// so the server's own children are read in its place, and under it the
// daemon its shell commands run in is left out the same way
// (openCodeHelpers).
//
// Under a Grok Build agent Arbor started, the supervisor of Grok Build's own
// agent host is left out the same way (grokHelpers): Grok Build starts it as
// its own child, in a group of its own, for as long as it runs, and the
// children in other groups of every process in the supervisor's own group
// (its node host runs each shell command in a group of its own) are read in
// its place.
func (m *State) BackgroundCommands(pid int) ([]string, string) {
	return m.BackgroundReader(pid)()
}

func (m *State) BackgroundReader(pid int) func() ([]string, string) {
	var read func() ([]string, error)
	if dir, ok := m.codexDirOf(pid); ok {
		servers := m.codexServers(pid, dir, m.host.UserHome())
		read = func() ([]string, error) { return backgroundCommandsWithout(pid, servers) }
	} else if m.openCodeHolds(pid) {
		read = func() ([]string, error) { return backgroundCommandsServed(pid, openCodeHelpers(pid)) }
	} else if m.grokHolds(pid) {
		read = func() ([]string, error) { return backgroundCommandsHosted(pid, grokHelpers(pid)) }
	} else if parked, ok := m.parkedReader(pid); ok {
		read = parked
	} else {
		read = func() ([]string, error) { return backgroundCommandsOf(pid) }
	}
	return func() ([]string, string) { return keptBackground(read()) }
}

func keptBackground(names []string, err error) ([]string, string) {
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

// codexMCPListWait is how long Codex is given to say which MCP servers it
// runs.
const codexMCPListWait = 3 * time.Second

// processCommand and codexMCPList read a process's command line and ask
// Codex for its MCP servers (vars so tests can stand in).
var (
	processCommand = claudecode.ProcessCommand
	codexMCPList   = codexcli.MCPList
)

// codexServers says whether a child's command line is a program of the
// Codex process pid's own: a helper Codex ships beside its own program and
// starts itself (codex-code-mode-host), or one of the MCP servers it runs in
// dir. The first child it is asked about reads which codex program that
// process runs (its own command line names it), once. A child whose own
// program file sits in that program's folder and is named codex-something
// (symlinks resolved on both sides) is Codex's helper; one started through a shell, or a program from
// anywhere else, is not. For any other child Codex itself is asked, once,
// with "mcp list --json", in dir and with the Codex home Arbor gives its
// agents. A failure, or no answer in codexMCPListWait, gives no servers.
func (m *State) codexServers(pid int, dir, home string) func(line string) bool {
	codex, codexRead := "", false
	var servers []codexcli.MCPServer
	asked := false
	return func(line string) bool {
		if !codexRead {
			codexRead = true
			if cmd, err := processCommand(pid); err == nil {
				codex = codexProgramIn(cmd)
			}
		}
		if codex == "" {
			return false
		}
		if besideProgram(line, codex) {
			return true
		}
		if !asked {
			asked = true
			servers = askCodex(codex, dir, home)
		}
		for _, s := range servers {
			if s.Runs(line) {
				return true
			}
		}
		return false
	}
}

func askCodex(codex, dir, home string) []codexcli.MCPServer {
	ctx, cancel := context.WithTimeout(context.Background(), codexMCPListWait)
	defer cancel()
	servers, err := codexMCPList(ctx, codex, codexHome(home), dir)
	if err != nil {
		return nil
	}
	return servers
}

// besideProgram reports whether the program a command line runs (its first
// words, an absolute path to a file) sits in the same folder as the program
// file program and has a file name that starts with "codex", symlinks
// resolved on both sides.
func besideProgram(line, program string) bool {
	own, err := filepath.EvalSymlinks(program)
	if err != nil {
		return false
	}
	for i := 1; i <= len(line); i++ {
		if i < len(line) && line[i] != ' ' {
			continue
		}
		p := line[:i]
		if !filepath.IsAbs(p) {
			return false
		}
		if st, err := os.Stat(p); err != nil || !st.Mode().IsRegular() {
			continue
		}
		real, err := filepath.EvalSymlinks(p)
		return err == nil && filepath.Dir(real) == filepath.Dir(own) && strings.HasPrefix(filepath.Base(real), "codex")
	}
	return false
}

// codexProgramIn is the codex program a command line runs: its first words,
// as long as they are an absolute path to a file named as Codex's program;
// "" when they are not.
func codexProgramIn(line string) string {
	for i := 1; i <= len(line); i++ {
		if i < len(line) && line[i] != ' ' {
			continue
		}
		p := line[:i]
		if !filepath.IsAbs(p) || !programs.ByProgram(filepath.Base(p)).IsCodex() {
			continue
		}
		if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() {
			return p
		}
	}
	return ""
}

// codexDirOf is the folder of the Codex agent whose record holds process
// pid; ok is false when no record of a Codex agent holds it.
func (m *State) codexDirOf(pid int) (string, bool) {
	n := m.recordHolding(pid)
	if n == nil || !programs.ByRuntime(n.AgentRuntime).IsCodex() {
		return "", false
	}
	dir := n.ClaudeCwd
	if dir == "" {
		dir = n.WorktreePath
	}
	return dir, true
}

// openCodeHolds reports whether the record that holds process pid is an
// OpenCode agent's.
func (m *State) openCodeHolds(pid int) bool {
	n := m.recordHolding(pid)
	return n != nil && programs.ByRuntime(n.AgentRuntime).IsOpenCode()
}

func (m *State) grokHolds(pid int) bool {
	n := m.recordHolding(pid)
	return n != nil && programs.ByRuntime(n.AgentRuntime).IsGrok()
}

// recordHolding is the first record, in any project, whose process is pid;
// nil when none is.
func (m *State) recordHolding(pid int) *tree.Node {
	if pid <= 1 {
		return nil
	}
	for _, p := range m.host.ProjectTrees() {
		for _, n := range p.Tree.State().Nodes {
			if n.Process.TmuxPID == pid || n.Process.AgentPID == pid {
				return n
			}
		}
	}
	return nil
}

// openCodeHelpers says whether a child of a process is one of the helpers the
// OpenCode process pid runs its tools through, given the parent's command
// line and the child's: its server, a child of pid itself whose command line
// is exactly a program file, then "serve --stdio", then nothing or "--port"
// and a number, where that program file is the one pid runs (its own command
// line names it; symlinks resolved on both sides); or the daemon its shell
// commands run in, a child of that server (openCodePtyDaemon). A helper
// started through a shell, from another program file, or with other words is
// not. When pid's program can't be read, no child is.
func openCodeHelpers(pid int) func(parent, line string) bool {
	agent, program, read := "", "", false
	server := func(line string) bool {
		head, ok := strings.CutSuffix(line, " serve --stdio")
		if !ok {
			rest, port, found := strings.Cut(line, " serve --stdio --port ")
			if !found || port == "" || strings.Trim(port, "0123456789") != "" {
				return false
			}
			head = rest
		}
		return sameProgramFile(head, program)
	}
	return func(parent, line string) bool {
		if !read {
			read = true
			if cmd, err := processCommand(pid); err == nil {
				agent, program = cmd, openCodeProgramIn(cmd)
			}
		}
		if program == "" {
			return false
		}
		if parent == agent {
			return server(line)
		}
		return server(parent) && openCodePtyDaemon(line)
	}
}

// openCodePtyDaemon reports whether a command line is the daemon OpenCode's
// server starts to run its shell commands in, as OpenCode starts it: exactly
// the opencode-pty program OpenCode unpacks into its own cache
// (".../opencode/bin/opencode-pty/<version>-<build>/opencode-pty", a regular
// file), then "daemon --runtime-dir" and an absolute folder ending in
// "/opencode/pty", then "--name" and a UUID.
func openCodePtyDaemon(line string) bool {
	program, rest, ok := strings.Cut(line, " daemon --runtime-dir ")
	if !ok {
		return false
	}
	i := strings.LastIndex(rest, " --name ")
	if i < 0 {
		return false
	}
	dir, name := rest[:i], rest[i+len(" --name "):]
	if !filepath.IsAbs(dir) || !strings.HasSuffix(dir, "/opencode/pty") || !uuidShaped(name) {
		return false
	}
	build := filepath.Dir(program)
	if !filepath.IsAbs(program) || filepath.Base(program) != "opencode-pty" || !strings.Contains(filepath.Base(build), "-") ||
		!strings.HasSuffix(filepath.Dir(build), "/opencode/bin/opencode-pty") {
		return false
	}
	st, err := os.Stat(program)
	return err == nil && st.Mode().IsRegular()
}

// uuidShaped reports whether s is a UUID as 8-4-4-4-12 hex digits.
func uuidShaped(s string) bool {
	parts := strings.Split(s, "-")
	if len(parts) != 5 {
		return false
	}
	for i, n := range []int{8, 4, 4, 4, 12} {
		if len(parts[i]) != n || strings.Trim(strings.ToLower(parts[i]), "0123456789abcdef") != "" {
			return false
		}
	}
	return true
}

// openCodeProgramIn is the OpenCode program a command line runs: its first
// words, as long as they are an absolute path to a file named as OpenCode's
// program; "" when they are not.
func openCodeProgramIn(line string) string {
	for i := 1; i <= len(line); i++ {
		if i < len(line) && line[i] != ' ' {
			continue
		}
		p := line[:i]
		if !filepath.IsAbs(p) || !programs.ByProgram(filepath.Base(p)).IsOpenCode() {
			continue
		}
		if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() {
			return p
		}
	}
	return ""
}

// sameProgramFile reports whether path is an absolute path to a regular file
// that is the program file program, symlinks resolved on both sides.
func sameProgramFile(path, program string) bool {
	if !filepath.IsAbs(path) {
		return false
	}
	if st, err := os.Stat(path); err != nil || !st.Mode().IsRegular() {
		return false
	}
	a, errA := filepath.EvalSymlinks(path)
	b, errB := filepath.EvalSymlinks(program)
	return errA == nil && errB == nil && a == b
}

func grokHelpers(pid int) func(parent, line string) bool {
	agent, program, read := "", "", false
	return func(parent, line string) bool {
		if !read {
			read = true
			if cmd, err := processCommand(pid); err == nil {
				agent, program = cmd, grokProgramIn(cmd)
			}
		}
		return program != "" && parent == agent && grokSupervisor(line, pid, program)
	}
}

const grokSupervisorWord = " grok-agent-host-supervisor "

func grokSupervisor(line string, pid int, program string) bool {
	if !strings.HasPrefix(line, "/bin/sh -c ") || strings.Count(line, grokSupervisorWord) != 1 {
		return false
	}
	_, rest, _ := strings.Cut(line, grokSupervisorWord)
	socket, rest, ok := strings.Cut(rest, " ")
	if !ok || !filepath.IsAbs(socket) || filepath.Clean(socket) != socket ||
		!strings.HasSuffix(socket, "/agent-host/daemon-"+strconv.Itoa(pid)+".sock") ||
		!strings.Contains(rest, " --listen unix://"+socket+" ") {
		return false
	}
	_, server, ok := strings.Cut(rest, " --grok-host-server ")
	if !ok {
		return false
	}
	server, _, _ = strings.Cut(server, " ")
	return sameProgramFile(server, program)
}

func grokProgramIn(line string) string {
	for i := 1; i <= len(line); i++ {
		if i < len(line) && line[i] != ' ' {
			continue
		}
		p := line[:i]
		if !filepath.IsAbs(p) || !programs.ByProgram(filepath.Base(p)).IsGrok() {
			continue
		}
		if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() {
			return p
		}
	}
	return ""
}
