package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"github.com/michaelnkr808/arbor/internal/programs"
	"io"
	"os"
	"strings"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/mcpview"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// `arbor mcp`: the MCP servers Arbor hands to every Claude agent it starts
// (docs/reference/mcp.md).
//
// The idea in plain words: the list lives in mcp.json in Arbor's home. This
// prints it with every secret masked, adds a server from a definition given
// on standard input (never as an argument, so a key never shows in the
// process list or the shell's history) after a y/n on your terminal, and
// removes one. The y/n is asked on the terminal itself, not on standard
// input. It guards against accidents and unattended pipes (a script with no
// terminal can't answer it); it does not protect against an agent, which can
// answer its own pane's terminal (tmux send-keys) or edit mcp.json by hand,
// trusted like hooks.json (docs/reference/safety.md).

// enableMCP makes every Claude agent this Arbor starts get the servers of
// its project (tmuxdesk.MCPConfigFor), and removes the handed-out files
// nothing needs any more, in the background.
func enableMCP(ws *workspace.Workspace) {
	tmuxdesk.MCPConfigFor = agentsview.MCPHook(ws)
	tmuxdesk.MCPConfigDir = ws.MCPDir()
	go agentsview.PruneMCP(context.Background(), ws)
}

// mcpOps is what the command reaches outside itself, so a test can stand in.
type mcpOps struct {
	Home  string
	Stdin io.Reader
	// OpenTTY opens the terminal for the y/n; an error means there is none.
	OpenTTY func() (io.ReadWriteCloser, error)
	// ClaudeConfigDir (CLAUDE_CONFIG_DIR) and UserHome find Claude's own files.
	ClaudeConfigDir, UserHome string
	// Prune removes handed-out files nothing needs any more.
	Prune func(ws *workspace.Workspace)
	// Worktrees are the other checked-out folders of the repository in dir
	// (git worktree list), none when it can't tell.
	Worktrees func(dir string) []string
}

func realMCPOps(home string) mcpOps {
	userHome, _ := os.UserHomeDir()
	return mcpOps{
		Home:  home,
		Stdin: os.Stdin,
		OpenTTY: func() (io.ReadWriteCloser, error) {
			return os.OpenFile("/dev/tty", os.O_RDWR, 0)
		},
		ClaudeConfigDir: os.Getenv("CLAUDE_CONFIG_DIR"),
		UserHome:        userHome,
		Prune:           func(ws *workspace.Workspace) { agentsview.PruneMCP(context.Background(), ws) },
		Worktrees:       mcpview.GitWorktrees,
	}
}

const mcpUsage = `usage:
  arbor mcp                                   list Arbor's MCP servers (secrets masked)
  arbor mcp add NAME [--all | --project P]... < server.json
                                              add or replace a server, after a y/n on your terminal
                                              (the y/n guards against accidents and unattended pipes;
                                              it is no protection against an agent)
  arbor mcp remove NAME                       remove a server
  arbor mcp run [--home HOME] FINGERPRINT NAME | --name NAME
                                              start a server (the line programs run; stdio servers only)`

// runMCP is `arbor mcp ...`. It returns the exit status.
func runMCP(args []string, stdout, stderr io.Writer, ops mcpOps) int {
	if len(args) == 0 || args[0] == "list" {
		if len(args) > 1 {
			fmt.Fprintln(stderr, mcpUsage)
			return 2
		}
		return mcpList(stdout, ops)
	}
	switch args[0] {
	case "add":
		return mcpAdd(args[1:], stdout, stderr, ops)
	case "run":
		return runMCPRun(args[1:], ops.Home, ops.Stdin, stdout, stderr, os.Environ())
	case "serve":
		return runMCPServe(args[1:], ops.Home, ops.Stdin, stdout, stderr)
	case "remove":
		if len(args) != 2 {
			fmt.Fprintln(stderr, mcpUsage)
			return 2
		}
		return mcpRemove(args[1], stdout, stderr, ops)
	}
	fmt.Fprintln(stderr, mcpUsage)
	return 2
}

// projectNames are the project names by id.
func projectNames(ws *workspace.Workspace) (map[string]string, []workspace.Project) {
	names := map[string]string{}
	projects, _ := ws.ListProjects()
	for _, p := range projects {
		names[p.ID] = p.Name
	}
	return names, projects
}

// confirmMCP asks y/n on the terminal. When the lines above hide anything it
// says how many values and takes s as well: the whole definition, unmasked,
// once, on the terminal only, and then the y/n again. The hiding is a
// courtesy against someone looking over your shoulder, not a safety
// boundary.
func confirmMCP(tty io.ReadWriter, def workspace.MCPDef) bool {
	shownDef := mcpview.Describe(def)
	hidden := shownDef.Hidden
	switch shownDef.Odd {
	case 0:
	case 1:
		fmt.Fprintln(tty, "  1 odd character is shown as an escape.")
	default:
		fmt.Fprintf(tty, "  %d odd characters are shown as escapes.\n", shownDef.Odd)
	}
	in := bufio.NewReader(tty)
	shown := false
	for {
		// s is always offered: written text can copy Arbor's own dots or
		// escapes, and only the whole definition tells them apart.
		switch {
		case shown:
			fmt.Fprint(tty, "Agents Arbor starts or restarts will run this. y/n: ")
		case hidden == 1:
			fmt.Fprint(tty, "Agents Arbor starts or restarts will run this. 1 value is hidden above. y/n, or s to see everything first: ")
		case hidden > 1:
			fmt.Fprintf(tty, "Agents Arbor starts or restarts will run this. %d values are hidden above. y/n, or s to see everything first: ", hidden)
		default:
			fmt.Fprint(tty, "Agents Arbor starts or restarts will run this. Nothing is hidden above. y/n, or s to see everything first: ")
		}
		answer, _ := in.ReadString('\n')
		switch a := strings.ToLower(strings.TrimSpace(answer)); {
		case a == "y" || a == "yes":
			return true
		case a == "s" && !shown:
			shown = true
			fmt.Fprintln(tty, "  The whole definition, as Claude gets it:")
			for _, line := range mcpview.Unmasked(def) {
				fmt.Fprintln(tty, "    "+line)
			}
			continue
		}
		return false
	}
}

// showServer writes one server's lines (mcpview.ServerLines), the same lines
// the Settings page's MCP tab shows.
func showServer(w io.Writer, name string, def workspace.MCPDef, where string, also []string) {
	for _, line := range mcpview.ServerLines(name, def, where, also) {
		fmt.Fprintln(w, line)
	}
}

func mcpList(stdout io.Writer, ops mcpOps) int {
	ws := workspace.Open(ops.Home)
	// LoadMCP, as a start does: a list others can read is made private here
	// too, and the note below says so.
	cfg := ws.LoadMCP()
	names, _ := projectNames(ws)
	fmt.Fprintf(stdout, "Arbor's MCP servers (%s):\n", cfg.Path)
	switch {
	case cfg.Refused != "":
		fmt.Fprintln(stdout, "  Refused: "+cfg.Refused+". Fix it and every server in it is used again.")
	case len(cfg.Servers) == 0 && len(cfg.LeftOut) == 0:
		fmt.Fprintln(stdout, "  none yet. Add one with: arbor mcp add NAME < server.json")
	}
	// Names Claude Code's own files use too: marked for as long as both are.
	_, projects := projectNames(ws)
	theirs, problems := mcpview.ClaudeLook(ops.ClaudeConfigDir, ops.UserHome, projects, ops.Worktrees)
	clash := mcpview.Clashes(theirs)
	for _, s := range cfg.Servers {
		showServer(stdout, s.Name, s.Def, mcpview.WhereOn(s.MCPEntry, names), clash[s.Name])
	}
	if len(problems) > 0 && len(cfg.Servers) > 0 {
		fmt.Fprintln(stdout, "Note: can't check whether Claude Code's own files use these names too: "+strings.Join(problems, "; "))
	}
	for _, p := range cfg.LeftOut {
		fmt.Fprintln(stdout, "Left out: "+p)
	}
	if cfg.Twice != "" {
		fmt.Fprintln(stdout, "Given twice: "+cfg.Twice)
	}
	for _, n := range cfg.Notes {
		fmt.Fprintln(stdout, "Note: "+n)
	}
	if cfg.Managed != "" {
		fmt.Fprintf(stdout, "A managed-mcp.json is in place (%s): Claude Code refuses extra servers then, so Arbor passes none.\n", cfg.Managed)
	}
	fmt.Fprintln(stdout, "Claude Code, Codex, OpenCode and Muse Code agents Arbor starts or restarts get these. Grok and Antigravity keep their own list: the MCP tab shows, once, the line to add a server there yourself.")
	return 0
}

// projectList collects repeated --project values.
type projectList []string

func (p *projectList) String() string     { return strings.Join(*p, ",") }
func (p *projectList) Set(v string) error { *p = append(*p, v); return nil }

func mcpAdd(args []string, stdout, stderr io.Writer, ops mcpOps) int {
	fail := func(msg string) int {
		fmt.Fprintln(stderr, "arbor mcp add: "+msg)
		return 1
	}
	name := ""
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		name, args = args[0], args[1:]
	}
	fs := flag.NewFlagSet("arbor mcp add", flag.ContinueOnError)
	fs.SetOutput(stderr)
	all := fs.Bool("all", false, "turn it on for every project")
	var projects projectList
	fs.Var(&projects, "project", "turn it on for this project (a name or an id; again for more)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if name == "" && fs.NArg() == 1 {
		name = fs.Arg(0)
	} else if fs.NArg() > 0 {
		fmt.Fprintln(stderr, mcpUsage)
		return 2
	}
	if name == "" {
		fmt.Fprintln(stderr, mcpUsage)
		return 2
	}
	if !workspace.ValidMCPName(name) {
		return fail(fmt.Sprintf("%q can't be a server's name (letters, digits, _ and -, at most 64)", name))
	}
	if *all && len(projects) > 0 {
		return fail("give --all or --project, not both")
	}
	text, err := io.ReadAll(io.LimitReader(ops.Stdin, 256<<10+1))
	if err != nil {
		return fail("can't read the definition: " + err.Error())
	}
	if len(text) > 256<<10 {
		return fail("the definition is too large")
	}
	_, def, err := mcpview.ParseEntry(string(text), name)
	if err != nil {
		return fail(err.Error() + "; nothing changed")
	}
	ws := workspace.Open(ops.Home)
	names, list := projectNames(ws)
	on := map[string]bool{}
	for _, want := range projects {
		id := ""
		for _, p := range list {
			if p.ID == want || strings.EqualFold(p.Name, want) {
				id = p.ID
				break
			}
		}
		if id == "" {
			return fail(fmt.Sprintf("there is no project %q", want))
		}
		on[id] = true
	}
	// A name Claude's own files use too: two definitions under one name, and
	// Claude would silently pick one.
	// Each project's folder and its worktrees: an agent runs in either, and
	// Claude keeps local servers and reads .mcp.json per folder.
	theirs, problems := mcpview.ClaudeLook(ops.ClaudeConfigDir, ops.UserHome, list, ops.Worktrees)
	if len(problems) > 0 {
		// A server of that name could be in the file that can't be read.
		return fail("can't check that Claude doesn't already use the name: " + strings.Join(problems, "; ") + ". Nothing changed.")
	}
	var clash []string
	for _, s := range theirs {
		if s.Name == name {
			clash = append(clash, s.Where())
		}
	}
	if len(clash) > 0 {
		return fail(fmt.Sprintf("Claude already has a server called %s (%s). Two definitions under one name make Claude pick one without saying which; give this one another name. Nothing changed.", name, strings.Join(clash, "; ")))
	}
	if why := ws.MCPRefused(); why != "" {
		return fail(why + "; fix it first, nothing changed")
	}
	doc, err := ws.ReadMCPDoc()
	if err != nil {
		return fail(err.Error() + "; fix it first, nothing changed")
	}
	// What is kept, shown for the y/n and handed to Claude all come from the
	// checked definition (workspace.ParseMCPDef), never the text given.
	// (Put keeps the fields left out next to them, for arbor mcp to name.)
	entry := workspace.MCPEntry{All: *all, Server: def.Given}
	if len(on) > 0 {
		entry.Projects = on
	}
	// A replaced server keeps where it was on, also one left out now for its
	// definition: the y/n and the write read its place the same strict way
	// (workspace.MCPPlacement).
	keep := !*all && len(projects) == 0
	shownRaw, replaces := doc.Servers[name]
	if keep && replaces {
		if old, ok := workspace.MCPPlacement(doc.Servers[name]); ok {
			entry.All, entry.Projects, entry.Off = old.All, old.Projects, old.Off
		}
	}

	tty, err := ops.OpenTTY()
	if err != nil {
		return fail("this asks you to confirm on your terminal, and there is none here; nothing changed")
	}
	defer tty.Close()
	verb := "Add"
	if replaces {
		verb = "Replace"
	}
	fmt.Fprintf(tty, "%s the MCP server %s?\n", verb, name)
	showServer(tty, name, def, mcpview.WhereOn(entry, names), nil)
	switch {
	case entry.Off:
		fmt.Fprintln(tty, "  It stays off: turn it on in Arbor's MCP tab (:mcp), or add it again with --all or --project.")
	case !entry.All && len(entry.Projects) == 0:
		fmt.Fprintln(tty, "  It starts off: turn it on with --all or --project.")
	}
	if !confirmMCP(tty, def) {
		fmt.Fprintln(stdout, "Nothing changed.")
		return 1
	}
	// What is saved is what the y/n said: a server added or changed
	// elsewhere meanwhile (the MCP tab, another arbor mcp) is not
	// overwritten, and the place is not taken from what it became.
	// The entry is compared as written, so one whose place or definition
	// can't be read is replaced as well as any other.
	err = ws.ChangeMCP(func(doc *workspace.MCPDoc) error {
		doc.By = "arbor mcp add"
		raw, now := doc.Servers[name]
		if now != replaces || keep && now && !workspace.SameJSON(raw, shownRaw) {
			return errMCPChanged
		}
		return doc.Put(name, entry)
	})
	if err != nil {
		return fail(err.Error())
	}
	if ops.Prune != nil {
		ops.Prune(ws)
	}
	done := "Added"
	if replaces {
		done = "Replaced"
	}
	if !mcpview.IsOn(entry, names) {
		fmt.Fprintf(stdout, "%s %s (%s). It stays off: agents Arbor starts don't get it until it is turned on.\n", done, name, mcpview.WhereOn(entry, names))
		return 0
	}
	fmt.Fprintf(stdout, "%s %s (%s). %s agents Arbor starts or restarts from now on get it; running ones keep what they have until they are restarted. %s\n", done, name, mcpview.WhereOn(entry, names), programs.With(programs.MCPServers), programs.Without(programs.MCPServers))
	return 0
}

// errMCPChanged refuses a write whose y/n showed a list that changed while
// it was answered.
var errMCPChanged = errors.New("Arbor's list changed while you answered (the MCP tab or another arbor mcp); nothing changed, run it again to see it as it is now")

func mcpRemove(name string, stdout, stderr io.Writer, ops mcpOps) int {
	ws := workspace.Open(ops.Home)
	errNone := errors.New("there is no server called " + name + " in Arbor's list")
	err := ws.ChangeMCP(func(doc *workspace.MCPDoc) error {
		doc.By = "arbor mcp remove"
		if !doc.Remove(name) {
			return errNone
		}
		return nil
	})
	if err != nil {
		fmt.Fprintln(stderr, "arbor mcp remove: "+err.Error())
		return 1
	}
	if ops.Prune != nil {
		ops.Prune(ws)
	}
	fmt.Fprintf(stdout, "Removed %s. Agents Arbor starts or restarts from now on don't get it; running ones keep it until they are restarted.\n", name)
	return 0
}
