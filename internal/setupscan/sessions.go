package setupscan

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// maxAncestors bounds a walk up the process table (a loop in a damaged table
// can't hang the scan).
const maxAncestors = 64

// procTable is the process table read once, by pid.
type procTable map[int]Proc

// claude reports whether pid runs claude.
func (t procTable) claude(pid int) bool {
	p, ok := t[pid]
	return ok && claudeCommand(p.Command)
}

// helper reports whether a claude process runs below another claude: a
// helper of that session, never a session of its own (OriginOf row 1).
func (t procTable) helper(pid int) bool {
	cur := pid
	for i := 0; i < maxAncestors; i++ {
		p, ok := t[cur]
		if !ok || p.PPID <= 1 || p.PPID == cur {
			return false
		}
		if t.claude(p.PPID) {
			return true
		}
		cur = p.PPID
	}
	return false
}

// paneProcess is the process right below the tmux server that pid runs
// under: the pane's first process (claude itself, or the shell it runs
// in). ok is false when pid is not under a tmux server.
func (t procTable) paneProcess(pid int) (Proc, bool) {
	cur := pid
	for i := 0; i < maxAncestors; i++ {
		p, ok := t[cur]
		if !ok || p.PPID <= 1 || p.PPID == cur {
			return Proc{}, false
		}
		if parent, ok := t[p.PPID]; ok && tmuxCommand(parent.Command) {
			return p, true
		}
		cur = p.PPID
	}
	return Proc{}, false
}

// claudeCommand reports whether a command line runs claude: the program is
// named claude, or it is node or bun running a script whose path names
// claude. The Claude desktop app ("Claude") is not.
func claudeCommand(line string) bool {
	f := strings.Fields(line)
	if len(f) == 0 {
		return false
	}
	switch filepath.Base(f[0]) {
	case "claude":
		return true
	case "node", "bun":
		return len(f) > 1 && strings.Contains(strings.ToLower(f[1]), "claude")
	}
	return false
}

// tmuxCommand reports whether a command line is tmux (its server keeps the
// command line of the client that started it).
func tmuxCommand(line string) bool {
	f := strings.Fields(line)
	return len(f) > 0 && strings.HasPrefix(filepath.Base(f[0]), "tmux")
}

// claudeSubcommands are the claude commands that are not a session: they
// print something and end (Arbor itself runs "claude agents --json").
var claudeSubcommands = map[string]bool{
	"agents": true, "mcp": true, "config": true, "doctor": true, "update": true, "upgrade": true,
	"install": true, "setup-token": true, "plugin": true, "plugins": true, "migrate-installer": true,
}

// interactiveCommand reports whether a claude command line is a session in a
// terminal: not a one-shot -p run, not a subcommand, not --version or --help.
func interactiveCommand(line string) bool {
	f := strings.Fields(line)
	if len(f) == 0 {
		return false
	}
	args := f[1:]
	if b := filepath.Base(f[0]); (b == "node" || b == "bun") && len(args) > 0 {
		args = args[1:]
	}
	if len(args) > 0 && claudeSubcommands[args[0]] {
		return false
	}
	for _, a := range args {
		switch a {
		case "-p", "--print", "-v", "--version", "-h", "--help":
			return false
		}
	}
	return true
}

// onTerminal reports whether a ps tty column names a terminal.
func onTerminal(tty string) bool { return tty != "" && tty != "?" && tty != "??" && tty != "-" }

// resumeID is the conversation a command line resumes or names
// (--resume, -r, --session-id), "" for none.
func resumeID(argv []string) string {
	id := ""
	for i, a := range argv {
		name, val, hasVal := strings.Cut(a, "=")
		if !strings.HasPrefix(a, "--") {
			name, hasVal = a, false
		}
		switch name {
		case "--resume", "-r", "--session-id":
			// The last flag decides: a bare one (the picker) names no
			// conversation, whatever an earlier flag named.
			id = ""
			if hasVal {
				id = val
			} else if i+1 < len(argv) && !strings.HasPrefix(argv[i+1], "-") {
				id = argv[i+1]
			}
		}
	}
	if !safeID(id) {
		return ""
	}
	return id
}

// safeID reports whether id looks like a Claude conversation id: letters,
// digits and dashes, not too long.
func safeID(id string) bool {
	if id == "" || len(id) > 100 {
		return false
	}
	for _, c := range id {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-') {
			return false
		}
	}
	return true
}

// arborServer is what Arbor's tmux server says about itself: its id (start
// time and pid, as tracking keeps it) and every pane, by the pid of its first
// process.
type arborServer struct {
	id    string
	panes map[int]tracking.Pane
}

// readArborServer asks Arbor's tmux server for its panes, through the
// read-only tmux reader. No server (or no tmux, or a failed read) gives an
// empty one: nothing then is on Arbor's server.
func readArborServer(sys System, table procTable) arborServer {
	a := arborServer{panes: map[int]tracking.Pane{}}
	if sys.Tmux == nil {
		return a
	}
	ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
	defer cancel()
	id, running, _, err := sys.Tmux.ServerStartNotes(ctx)
	if err != nil || !running || id == "" {
		return a
	}
	owners, err := sys.Tmux.PaneOwnerInfo(ctx)
	if err != nil {
		return a
	}
	a.id = id
	for pid, o := range owners {
		if pid <= 1 || o.PaneID == "" {
			continue
		}
		a.panes[pid] = tracking.Pane{Server: id, Session: o.Session, ID: o.PaneID, First: tracking.Proc{PID: pid, Start: table[pid].Start}}
	}
	return a
}

// arborRecords reads every agent record of every Arbor project: what
// tracking binds a running process to. outside says which records are of
// agents Arbor adopted rather than started.
type arborRecords struct {
	facts    []tracking.RecordFacts
	outside  map[string]bool
	projects map[string]workspace.Project
}

func readRecords(ws *workspace.Workspace, r *Report) arborRecords {
	rec := arborRecords{outside: map[string]bool{}, projects: map[string]workspace.Project{}}
	projects, err := ws.ListProjects()
	if err != nil {
		r.Problems = append(r.Problems, "Could not read Arbor's project list ("+err.Error()+"), so no session is shown as Arbor's.")
		return rec
	}
	for _, p := range projects {
		rec.projects[p.ID] = p
		state, err := tree.Load(ws.SessionPath(p.ID))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			r.Problems = append(r.Problems, "Could not read the saved agents of project "+p.Name+" ("+err.Error()+").")
			continue
		}
		ids := make([]string, 0, len(state.Nodes))
		for id := range state.Nodes {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			n := state.Nodes[id]
			if !tracking.BindsByProcess(n) {
				continue // a Codex agent or a program Arbor does not know: no Claude session is ever its process
			}
			rec.facts = append(rec.facts, tracking.FactsOf(p.ID, n, false))
			rec.outside[p.ID+"|"+n.ID] = n.Outside
		}
	}
	return rec
}

// scanSessions finds the Claude sessions running now: every live session
// card, then every claude process in a terminal that has no card.
func scanSessions(sys System, ws *workspace.Workspace, projects []string, r *Report) []Session {
	if sys.Procs == nil {
		return nil
	}
	procs, err := sys.Procs()
	if err != nil {
		r.Problems = append(r.Problems, "Could not read the list of running programs ("+err.Error()+"), so running sessions are not listed.")
		return nil
	}
	table := procTable{}
	starts := map[int]string{}
	for _, p := range procs {
		table[p.PID] = p
		starts[p.PID] = p.Start
	}
	sort.Slice(procs, func(i, j int) bool { return procs[i].PID < procs[j].PID })

	var found []Session
	cardTmux := map[int]bool{}
	carded := map[int]bool{}
	for _, c := range claudecode.ReadCards(filepath.Join(sys.ClaudeDir, "sessions")) {
		if !c.IsLive(claudecode.FromTable(starts)) {
			continue // left behind by a process that ended
		}
		carded[c.PID] = true
		if (c.Kind != "" && !c.Interactive()) || table.helper(c.PID) {
			continue
		}
		cardTmux[c.PID] = c.Tmux != ""
		found = append(found, Session{PID: c.PID, Start: c.ProcStart, SessionID: c.SessionID, Cwd: c.Cwd, Found: ByCard})
	}
	for _, p := range procs {
		if carded[p.PID] || !claudeCommand(p.Command) || !interactiveCommand(p.Command) || !onTerminal(p.TTY) || table.helper(p.PID) {
			continue
		}
		s := Session{PID: p.PID, Start: p.Start, Found: ByProcess}
		if sys.Cwd != nil {
			if cwd, err := sys.Cwd(p.PID); err == nil && filepath.IsAbs(cwd) {
				s.Cwd = filepath.Clean(cwd)
			}
		}
		found = append(found, s)
	}

	argvs := map[int][]string{}
	for i := range found {
		if sys.Argv == nil {
			break
		}
		if argv, err := sys.Argv(found[i].PID); err == nil && len(argv) > 0 {
			argvs[found[i].PID] = argv
			if found[i].SessionID == "" {
				found[i].SessionID = resumeID(argv)
			}
		}
	}

	// Where each one runs, and whose it is: tracking's own rule.
	server := readArborServer(sys, table)
	records := readRecords(ws, r)
	inTmux := map[int]bool{}
	sightings := make([]tracking.Sighting, len(found))
	for i, s := range found {
		sg := tracking.Sighting{Source: tracking.Local, ListID: "pid:" + strconv.Itoa(s.PID), Conv: s.SessionID,
			Proc: tracking.Proc{PID: s.PID, Start: s.Start}, Interactive: true, Cwd: s.Cwd}
		if first, ok := table.paneProcess(s.PID); ok {
			inTmux[s.PID] = true
			if pane, on := server.panes[first.PID]; on {
				sg.Pane = pane
			}
		}
		inTmux[s.PID] = inTmux[s.PID] || cardTmux[s.PID]
		sightings[i] = sg
	}
	// ps answers only for this user's processes it listed: a pid it did not
	// list is unknown here, never "not running".
	ix := tracking.Build(records.facts, sightings, func(pid int) (string, bool) {
		start, ok := starts[pid]
		return start, ok
	})

	var out []Session
	for i, s := range found {
		sg := sightings[i]
		of := tracking.OriginFacts{OnServer: sg.Pane.ID != ""}
		rf, bound := ix.Bound(sg.ListID)
		if bound {
			of.Bound, of.Outside = &rf, records.outside[rf.Project+"|"+rf.Node]
		}
		s.Origin, _, _ = tracking.OriginOf(sg, of)
		s.Pane = sg.Pane
		if s.Pane.Session != "" {
			n := 0
			for _, p := range server.panes {
				if p.Session == s.Pane.Session {
					n++
				}
			}
			s.PaneAlone = n == 1
		}
		switch s.Origin {
		case tracking.NotAnAgent:
			continue
		case tracking.ByRecord, tracking.ByJournal, tracking.ByMarks, tracking.Adopted:
			s.Where, s.Action = ArborsOwn, NothingToDo
			if bound {
				s.Project = records.projects[rf.Project]
			}
		case tracking.Adoptable:
			s.Where, s.Action = ArborServer, AdoptInPlace
		case tracking.Terminal:
			s.Where, s.Action = TerminalTab, MoveWhenQuit
			if inTmux[s.PID] {
				s.Where = OtherTmux
			}
		}
		if why := cannotBringIn(s); why != "" {
			s.Action, s.Why = CannotMove, why
		} else if why := relativeConfigDir(sys, s); why != "" && s.Action == MoveWhenQuit {
			s.Action, s.Why = CannotMove, why
		}
		if s.Action == MoveWhenQuit {
			if _, _, found, err := transcriptOf(sys.ClaudeDir, s.Cwd, s.SessionID); err == nil && !found {
				s.Action, s.Why = CannotMove, noConversationYet
			}
		}
		if s.Project.ID == "" && s.Cwd != "" {
			if p, ok, _ := ws.ProjectFor(s.Cwd); ok {
				s.Project = p
			} else {
				s.Folder, _, s.LikeOthersIn = projectFolder(s.Cwd, sys.UserHome, projects)
			}
		}
		if why := homeFolder(sys, s); why != "" {
			s.Action, s.Why = CannotMove, why
		}
		if argv, ok := argvs[s.PID]; ok {
			s.Launch = launchOf(argv)
			s.Carry = carryOf(argv)
		}
		out = append(out, s)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Action != out[j].Action {
			return actionOrder(out[i].Action) < actionOrder(out[j].Action)
		}
		if out[i].Cwd != out[j].Cwd {
			return out[i].Cwd < out[j].Cwd
		}
		return out[i].PID < out[j].PID
	})
	return out
}

// cannotBringIn says why a session that is not Arbor's can't be brought in
// with certainty ("" when it can): a move needs its conversation, every one
// needs its process (with its start time, so a reused pid is never taken for
// it) and the folder it runs in.
func cannotBringIn(s Session) string {
	if s.Action != AdoptInPlace && s.Action != MoveWhenQuit {
		return ""
	}
	switch {
	case s.PID <= 1:
		return "Arbor can't tell which process it is"
	case s.Start == "":
		return "Arbor can't read when its process started, so it could not tell it from a later one"
	case s.Action == MoveWhenQuit && s.SessionID == "":
		return "Arbor can't tell which conversation it is"
	case s.Cwd == "":
		return "Arbor can't tell which folder it runs in"
	}
	if info, err := os.Stat(s.Cwd); err != nil || !info.IsDir() {
		return "its folder " + s.Cwd + " is gone"
	}
	return ""
}

// actionOrder lists what needs the user first, what is already Arbor's last.
func actionOrder(a Action) int {
	switch a {
	case AdoptInPlace:
		return 0
	case MoveWhenQuit:
		return 1
	case CannotMove:
		return 2
	case NothingToDo:
		return 3
	}
	return 4
}

// launchOf is what a move could carry over from a command line, read the way
// :restart reads it (agentsview.ParseLaunch).
func launchOf(argv []string) Launch {
	l, why := agentsview.ParseLaunch(argv)
	out := Launch{Read: true, Why: why}
	if why != "" {
		return out
	}
	out.Model, out.Permission = l.Model, l.Permission
	if l.Skip {
		out.Permission = "bypassPermissions"
	}
	if l.PromptFile != "" {
		out.Flags = append(out.Flags, "--append-system-prompt-file", l.PromptFile)
	}
	out.Flags = append(out.Flags, l.Args...)
	out.Flags = append(out.Flags, l.Flags...)
	return out
}

// sameDir reports whether two paths are the same folder (symlinks followed
// where they resolve).
func sameDir(a, b string) bool {
	if ra, err := filepath.EvalSymlinks(a); err == nil {
		a = ra
	}
	if rb, err := filepath.EvalSymlinks(b); err == nil {
		b = rb
	}
	return filepath.Clean(a) == filepath.Clean(b)
}

// homeFolder says why a session can't be brought in when it would make the
// home folder a project: the folder list leaves the home folder out on
// purpose, and a session must not add it either. "" otherwise.
func homeFolder(sys System, s Session) string {
	if s.Project.ID != "" || s.Folder == "" || sys.UserHome == "" || canonical(s.Folder) != canonical(sys.UserHome) {
		return ""
	}
	switch s.Action {
	case AdoptInPlace:
		return "it runs in your home folder, which setup never makes a project; Arbor lists it under Other as it is"
	case MoveWhenQuit:
		return "it runs in your home folder, which setup never makes a project, and a move needs one; once you quit it, continue it yourself: " +
			HandResume(Move{Cwd: s.Cwd, SessionID: s.SessionID})
	case NothingToDo, CannotMove:
	}
	return ""
}

func relativeConfigDir(sys System, s Session) string {
	if sys.ClaudeDir == "" || filepath.IsAbs(sys.ClaudeDir) {
		return ""
	}
	return "CLAUDE_CONFIG_DIR (" + sys.ClaudeDir + ") is not an absolute path, so Arbor can't tell where its start would look for the conversation; once you quit it, continue it yourself: cd " + s.Cwd + " && claude --resume " + s.SessionID
}
