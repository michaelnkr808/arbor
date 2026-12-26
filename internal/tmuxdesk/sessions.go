package tmuxdesk

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// Session is one tmux session.
type Session struct {
	Name     string
	Attached bool // at least one terminal is looking at it
	Windows  int
	Created  time.Time
}

// Sessions lists every tmux session on the server. With no server running it
// returns an empty list and no error.
func (d *Desk) Sessions(ctx context.Context) ([]Session, error) {
	// tmux fills in the #{...} formats; a tab keeps the fields apart.
	out, err := d.tmux(ctx, d.Timeout, "list-sessions", "-F",
		"#{session_name}\t#{session_attached}\t#{session_windows}\t#{session_created}")
	if err != nil {
		if noServer(err) {
			return nil, nil
		}
		return nil, err
	}
	return parseSessions(out), nil
}

// parseSessions turns the list-sessions output into Session values. A line it
// cannot read is skipped.
func parseSessions(out string) []Session {
	var sessions []Session
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(line, "\t")
		if len(f) != 4 {
			continue
		}
		attached, err1 := strconv.Atoi(f[1])
		windows, err2 := strconv.Atoi(f[2])
		created, err3 := strconv.ParseInt(f[3], 10, 64)
		if err1 != nil || err2 != nil || err3 != nil {
			continue
		}
		sessions = append(sessions, Session{
			Name:     f[0],
			Attached: attached > 0,
			Windows:  windows,
			Created:  time.Unix(created, 0),
		})
	}
	return sessions
}

// OwnSession returns the name of the tmux session Arbor runs in. It asks
// about this program's own pane (the TMUX_PANE variable); without that,
// tmux would answer for whichever terminal was used last. ok is false when
// Arbor is not inside tmux.
func (d *Desk) OwnSession(ctx context.Context) (name string, ok bool, err error) {
	if !d.InTmux() {
		return "", false, nil
	}
	args := []string{"display-message", "-p"}
	pane := d.Getenv("TMUX_PANE")
	format := "#{session_name}"
	if pane != "" {
		args = append(args, "-t", pane)
		// tmux answers for some other pane when the target is gone, so the
		// answer starts with the pane's own id, which must be the one asked.
		format = "#{pane_id}\t#{session_name}"
	}
	out, err := d.tmux(ctx, d.Timeout, append(args, format)...)
	if err != nil {
		return "", false, err
	}
	out = strings.TrimRight(out, "\n")
	if pane != "" {
		id, rest, _ := strings.Cut(out, "\t")
		if id != pane {
			return "", false, errors.New("can't find Arbor's own pane " + pane)
		}
		out = rest
	}
	name = strings.TrimSpace(out)
	return name, name != "", nil
}

// PaneOwners maps the process id of the first program in each tmux pane to
// the name of that pane's session. Only the process ids and session names
// are read; nothing on any pane's screen is ever read. With no server
// running it returns an empty map and no error.
func (d *Desk) PaneOwners(ctx context.Context) (map[int]string, error) {
	infos, err := d.PaneOwnerInfo(ctx)
	if err != nil {
		return nil, err
	}
	owners := make(map[int]string, len(infos))
	for pid, info := range infos {
		owners[pid] = info.Session
	}
	return owners, nil
}

// PaneOwner is where a pane lives: its session and its own tmux pane id.
type PaneOwner struct {
	Session string
	PaneID  string // such as "%12"; "" when tmux did not say
	// StartPath is the folder tmux started the pane in (pane_start_path):
	// Arbor starts its sessions with -c <dir>, and tmux keeps it however the
	// process cds later, also across a restart of Arbor. "" when not said.
	StartPath string
	// Project is the session option @arbor-project Arbor set when it started
	// the session (a project id), "" when there is none.
	Project string
	// Flags are the owner's extra flags in JoinFlags form, read from the
	// session option @arbor-flags ("" for none).
	Flags string
	// MCP is what the start recorded about the list of Arbor's MCP servers
	// it handed the agent, read from the pane option @arbor-mcp (MCPOption)
	// and only when it was written for this very pane: a fingerprint (a hash or MCPNone) and the project the
	// start was made for. Its Print is "" when it is not known.
	MCP MCPRecord
	// MCPTools is "1" when that start handed the agent Arbor's own tools, "0"
	// when it did not, "" when it is not known (the pane option MCPToolsOption,
	// read only for a pane that has an MCP record).
	MCPTools string
	// Marked says the pane carries an @arbor-origin mark: some Arbor window
	// shows it beside itself (ShownOrigins tells which agent it is).
	Marked bool
	Asked  string
	Active int64
	Size   string
}

// PaneOwnerInfo is PaneOwners with the pane id of each pane as well, from the
// same single list-panes call. It lets a caller read exactly the pane an agent
// runs in, not whichever pane of the session is active.
func (d *Desk) PaneOwnerInfo(ctx context.Context) (map[int]PaneOwner, error) {
	// The pid comes first and the pane id last, so a session name holding a
	// tab cannot upset the split: the first tab ends the pid and the last tab
	// begins the pane id.
	//
	// A viewer's pane (viewer.go) gets a "v" before its pid, so the line is
	// skipped: a viewer runs ssh to another computer, and nothing found under
	// it is an agent of this one.
	out, err := d.tmux(ctx, d.Timeout, "list-panes", "-a", "-F", paneOwnerFormat)
	if err != nil {
		if noServer(err) {
			return map[int]PaneOwner{}, nil
		}
		return nil, err
	}
	return parsePaneOwners(out), nil
}

// paneOwnerFormat is what PaneOwnerInfo asks list-panes for.
//
// A pane an Arbor shows beside itself (it carries @arbor-origin) gets an "o"
// before its pid, so a poll knows when to read whose it is (ShownOrigins) with
// no extra call when no Arbor shows anything.
const paneOwnerFormat = "#{?" + ViewerOption + ",v,}#{?" + originOption + ",o,}#{pane_pid} #{window_activity} #{pane_width}x#{pane_height}\t#{session_name}\t#{pane_id}\t#{pane_start_path}\t#{@arbor-project}\t#{@arbor-flags}\t#{" + MCPOption + "}\t#{" + MCPToolsOption + "}\t#{" + AskedOption + "}"

// parsePaneOwners turns the list-panes output into a pid to owner map. A line
// without a pane id at its end (the older two-field shape) has an empty one.
func parsePaneOwners(out string) map[int]PaneOwner {
	owners := make(map[int]PaneOwner)
	for _, line := range strings.Split(out, "\n") {
		pidText, rest, found := strings.Cut(line, "\t")
		if !found {
			continue
		}
		marked := strings.HasPrefix(pidText, "o")
		pidText, activeText, _ := strings.Cut(strings.TrimSpace(strings.TrimPrefix(pidText, "o")), " ")
		pid, err := strconv.Atoi(pidText)
		if err != nil || pid <= 1 {
			continue
		}
		owner := PaneOwner{Session: rest}
		// Newest shape: session, pane id, start path, project option (the
		// last two may be empty). A session name may hold a tab, so the
		// fields are counted from the end and the pane id marks the split.
		parts := strings.Split(rest, "\t")
		n := len(parts)
		switch {
		case n >= 8 && paneIDPattern.MatchString(parts[n-7]):
			sess := strings.Join(parts[:n-7], "\t")
			owner = PaneOwner{Session: sess, PaneID: parts[n-7], StartPath: parts[n-6], Project: parts[n-5], Flags: DecodeFlagsOption(parts[n-4], sess), MCP: DecodeMCPOption(parts[n-3], parts[n-7]), Asked: DecodeAskedOption(parts[n-1], sess)}
			if owner.MCP.Print != "" {
				owner.MCPTools = DecodeMCPToolsOption(parts[n-2], parts[n-7])
			}
		case n >= 7 && paneIDPattern.MatchString(parts[n-6]):
			sess := strings.Join(parts[:n-6], "\t")
			owner = PaneOwner{Session: sess, PaneID: parts[n-6], StartPath: parts[n-5], Project: parts[n-4], Flags: DecodeFlagsOption(parts[n-3], sess), MCP: DecodeMCPOption(parts[n-2], parts[n-6]), Asked: DecodeAskedOption(parts[n-1], sess)}
		case n >= 6 && paneIDPattern.MatchString(parts[n-5]): // with the MCP option
			sess := strings.Join(parts[:n-5], "\t")
			owner = PaneOwner{Session: sess, PaneID: parts[n-5], StartPath: parts[n-4], Project: parts[n-3], Flags: DecodeFlagsOption(parts[n-2], sess), MCP: DecodeMCPOption(parts[n-1], parts[n-5])}
		case n >= 5 && paneIDPattern.MatchString(parts[n-4]):
			owner = PaneOwner{Session: strings.Join(parts[:n-4], "\t"), PaneID: parts[n-4], StartPath: parts[n-3], Project: parts[n-2], Flags: DecodeFlagsOption(parts[n-1], strings.Join(parts[:n-4], "\t"))}
		case n >= 4 && paneIDPattern.MatchString(parts[n-3]):
			owner = PaneOwner{Session: strings.Join(parts[:n-3], "\t"), PaneID: parts[n-3], StartPath: parts[n-2], Project: parts[n-1]}
		case n >= 3 && paneIDPattern.MatchString(parts[n-2]):
			owner = PaneOwner{Session: strings.Join(parts[:n-2], "\t"), PaneID: parts[n-2], StartPath: parts[n-1]}
		case n >= 2 && paneIDPattern.MatchString(parts[n-1]):
			owner = PaneOwner{Session: strings.Join(parts[:n-1], "\t"), PaneID: parts[n-1]}
		}
		owner.Marked = marked
		activeText, owner.Size, _ = strings.Cut(activeText, " ")
		if at, err := strconv.ParseInt(activeText, 10, 64); err == nil {
			owner.Active = at
		}
		for _, field := range []*string{&owner.Session, &owner.PaneID, &owner.StartPath, &owner.Project, &owner.Flags, &owner.MCP.Print, &owner.MCP.Project, &owner.MCPTools, &owner.Asked, &owner.Size} {
			*field = strings.Clone(*field)
		}
		owners[pid] = owner
	}
	return owners
}

// ParentTable returns a snapshot of the process table, pid to parent pid, from
// a single ps call. Take one snapshot per round of resolving, not one per agent.
func (d *Desk) ParentTable(ctx context.Context) (map[int]int, error) {
	return d.ReadProcessTable(ctx)
}

// maxAncestors stops a walk up the parent chain. Real chains are a handful of
// processes long; the limit only protects against a loop.
const maxAncestors = 64

// Resolve finds the tmux session that hosts the process pid, by process
// ancestry: a program started in a tmux pane is either the pane's first
// process (the pane pid itself) or a descendant of it (started from the shell
// that runs in the pane). So walk from pid up through its parents until one
// of them is a pane pid. ok is false when no tmux pane is an ancestor, for
// example a claude started in a plain terminal.
//
// Resolve asks tmux and ps afresh on every call. To resolve many agents,
// fetch PaneOwners and ParentTable once and call ResolveIn for each.
func (d *Desk) Resolve(ctx context.Context, pid int) (session string, ok bool) {
	owners, err := d.PaneOwners(ctx)
	if err != nil {
		// Not being able to ask tmux is reported as "not in tmux": this
		// convenience has no error to return, and callers that need the
		// reason call PaneOwners themselves.
		return "", false
	}
	parents, err := d.ParentTable(ctx)
	if err != nil {
		return "", false // same reasoning as above
	}
	return ResolveIn(owners, parents, pid)
}

// ResolveIn is the walk behind Resolve, on a pane list and process table
// already in hand. It runs no program. The pid it is given should come from a
// fresh agents list: a pid number can be reused by a different process after
// the first one exits, and the walk only knows the snapshot it was handed.
func ResolveIn(owners map[int]string, parents map[int]int, pid int) (session string, ok bool) {
	paneOwner, ok := walkToPane(parents, pid, func(p int) bool { _, found := owners[p]; return found })
	if !ok {
		return "", false
	}
	return owners[paneOwner], true
}

// walkToPane walks from pid up through its parents until isPane says yes, and
// returns that process id.
func walkToPane(parents map[int]int, pid int, isPane func(int) bool) (int, bool) {
	cur := pid
	for i := 0; i < maxAncestors; i++ {
		// Process ids 0 and 1 are the kernel and launchd (init): the end of
		// every chain.
		if cur <= 1 {
			return 0, false
		}
		if isPane(cur) {
			return cur, true
		}
		parent, known := parents[cur]
		if !known || parent == cur {
			return 0, false // the process is gone, or the chain loops
		}
		cur = parent
	}
	return 0, false
}

// psParentTable reads the whole process table with one ps call:
// "ps -axo pid=,ppid=" prints "pid ppid" for every process (the "=" drops the
// column headers).
func (d *Desk) psParentTable(ctx context.Context) (map[int]int, error) {
	ctx, cancel := context.WithTimeout(ctx, d.Timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ps", "-axo", "pid=,ppid=")
	cmd.Env = cleanEnv()
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("ps: %w", endedBy(ctx, err))
	}
	return parseParentTable(string(out)), nil
}

// parseParentTable turns "pid ppid" lines into a map; other lines are skipped.
func parseParentTable(out string) map[int]int {
	parents := make(map[int]int)
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) != 2 {
			continue
		}
		pid, err1 := strconv.Atoi(f[0])
		ppid, err2 := strconv.Atoi(f[1])
		if err1 == nil && err2 == nil {
			parents[pid] = ppid
		}
	}
	return parents
}

// ProcessArgs returns the command line of each given process that still runs.
func (d *Desk) ProcessArgs(ctx context.Context, pids []int) (map[int]string, error) {
	if len(pids) == 0 {
		return map[int]string{}, nil
	}
	return d.ReadArgs(ctx, pids)
}

// psArgs reads those command lines with one ps call: "ps -o pid=,args= -p a,b".
func (d *Desk) psArgs(ctx context.Context, pids []int) (map[int]string, error) {
	ctx, cancel := context.WithTimeout(ctx, d.Timeout)
	defer cancel()
	list := make([]string, len(pids))
	for i, p := range pids {
		list[i] = strconv.Itoa(p)
	}
	cmd := exec.CommandContext(ctx, "ps", "-o", "pid=,args=", "-p", strings.Join(list, ","))
	cmd.Env = cleanEnv()
	out, _ := cmd.Output() // ps exits 1 when some pid is gone; the others are still printed
	res := map[int]string{}
	for _, line := range strings.Split(string(out), "\n") {
		pid, rest, ok := strings.Cut(strings.TrimSpace(line), " ")
		if n, err := strconv.Atoi(pid); ok && err == nil {
			res[n] = strings.TrimSpace(rest)
		}
	}
	return res, nil
}
