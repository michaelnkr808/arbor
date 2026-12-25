package setupscan

import (
	"context"
	"path/filepath"
	"time"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// RecentDays is how far back the transcripts that point at folders go.
const RecentDays = 14

// System is every question the scan asks the computer. Real fills it in for
// this computer; tests give fakes. Files are read from the folders named here
// (UserHome, ClaudeDir, ArborHome), so a test points them at a temp folder.
type System struct {
	UserHome  string // the user's home folder
	ClaudeDir string // Claude Code's folder: $CLAUDE_CONFIG_DIR, else ~/.claude (ClaudeDirFor)
	ArborHome string // Arbor's home folder (projects.json and the saved sessions)
	Now       func() time.Time
	LookPath  func(name string) (string, error)
	// Run runs a short command that only prints (a --version) and returns
	// its output.
	Run func(bin string, args ...string) (string, error)
	// Tmux reads Arbor's tmux server: a read-only tmuxdesk.Desk (ArborTmux),
	// which refuses any command that is not a read and runs tmux with -u so
	// its tab-separated answers survive a C locale. nil: no tmux.
	Tmux TmuxReader
	// Procs is the process table of this user's processes.
	Procs func() ([]Proc, error)
	// Argv is a process's exact argument list.
	Argv func(pid int) ([]string, error)
	// Cwd is the folder a process works in.
	Cwd func(pid int) (string, error)
	// TempDirs are throwaway folders (TempFolders): a folder below one is
	// listed unticked.
	TempDirs []string
}

// TmuxReader is what the scan reads from Arbor's tmux server (a read-only
// *tmuxdesk.Desk in the program).
type TmuxReader interface {
	// ServerStartNotes says which server runs ("<start time>:<pid>");
	// running is false when none does.
	ServerStartNotes(ctx context.Context) (start string, running bool, noted []string, err error)
	// PaneOwnerInfo is every pane, by the pid of its first process.
	PaneOwnerInfo(ctx context.Context) (map[int]tmuxdesk.PaneOwner, error)
}

// Proc is one row of the process table.
type Proc struct {
	PID, PPID int
	TTY       string // the controlling terminal as ps prints it; "" or "??" for none
	Start     string // the start time as a session card writes it (ps lstart, UTC)
	Command   string // the command line as ps prints it (argument boundaries lost)
}

// ClaudeDirFor is Claude Code's folder: $CLAUDE_CONFIG_DIR when set (a
// leading ~ is the user's home), else ~/.claude.
func ClaudeDirFor(userHome string, getenv func(string) string) string {
	if d := getenv("CLAUDE_CONFIG_DIR"); d != "" {
		return filepath.Clean(common.ExpandHome(d, userHome))
	}
	return filepath.Join(userHome, ".claude")
}

// Report is the whole checklist. Steps that apply it (adding projects,
// bringing sessions in) read the same values: a Folder's Path is what
// workspace.AddProject would get, a Session's PID, Start and SessionID name
// the process and the conversation a move would wait for and resume.
type Report struct {
	ClaudeDir    string
	ArborHome    string // where adding a project writes
	Requirements []Requirement
	Sessions     []Session
	// Folders are the folders that would become projects, ticked first, then
	// the most recently used first.
	Folders []Folder
	// AlreadyProjects counts the recent folders left out because they are
	// Arbor projects already (or lie inside one, as a worktree does).
	AlreadyProjects int
	// Gone counts the recent folders that no longer exist; LeftOut the
	// others left out: the home folder (that is Personal), and folders that
	// can't be projects (inside .git, Claude Code's or Arbor's own folder).
	Gone, LeftOut int
	// Transcripts counts the recent transcripts read; Unread those whose
	// folder could not be read from the first part of the file.
	Transcripts, Unread int
	// Problems are things the scan could not read, in plain words. The
	// checklist is still made from the rest.
	Problems []string
	// Pending are the moves that still wait for their session to end
	// (pending-moves.json), the ones that have expired left out.
	Pending []Move
	// Dropped are the moves dropped or expired lately, each listed with the
	// whole command that continues it by hand.
	Dropped []DroppedMove
}

// Status is how a requirement stands.
type Status int

const (
	Ready   Status = iota // installed and working
	Missing               // not found
	Broken                // found, but it did not run or is too old
)

// Requirement is one thing Arbor needs (or can use) on this computer.
type Requirement struct {
	Name     string
	Status   Status
	Optional bool   // Arbor works without it
	Detail   string // the version, where it was found, or what went wrong
	// Fix is the command or step that puts it right, "" when there is none
	// to give. Setup prints it and never runs it.
	Fix string
}

// Found says how a running session was found.
type Found int

const (
	ByCard    Found = iota // Claude Code's session card (~/.claude/sessions/<pid>.json)
	ByProcess              // the process list only: it has no card
)

// Where says where a running session lives.
type Where int

const (
	ArborsOwn   Where = iota // Arbor started it, or adopted it already: it has a record
	ArborServer              // in a tmux pane on Arbor's tmux server, not Arbor's yet
	OtherTmux                // in a tmux pane of another tmux server
	TerminalTab              // not in tmux: a terminal window or tab (or an editor's terminal)
)

// Action is what setup would do with a running session.
type Action int

const (
	NothingToDo  Action = iota // already Arbor's
	AdoptInPlace               // on Arbor's server: adopted where it runs, never restarted
	MoveWhenQuit               // elsewhere: once it ends, Arbor resumes its conversation in its own tmux
	CannotMove                 // elsewhere, and Arbor can't tell which conversation to resume (Why)
)

// Session is one Claude session running now.
type Session struct {
	PID       int
	Start     string // the process start time, as a card writes it
	SessionID string // its conversation, "" when not known
	Cwd       string // the folder it works in, "" when not known
	Found     Found
	Where     Where
	Origin    tracking.Origin
	Pane      tracking.Pane // its pane on Arbor's server (ArborServer, and an Arbor record's)
	// Project is the Arbor project it is (or would be) filed under, when
	// that project exists already; Folder is the folder that would become its
	// project otherwise (a worktree's repository). Both "" when Cwd is not
	// known.
	Project workspace.Project
	Folder  string
	// LikeOthersIn is the repository whose other subfolder projects Folder
	// sits beside ("" when Folder is a whole repository or no repository).
	LikeOthersIn string
	Action       Action
	Why          string // why it can't be moved (CannotMove)
	Launch       Launch
	// Carry is what a move would carry over from its command line.
	Carry Carry
	// Waiting says a pending move waits for this very process already
	// (moves.go): it is listed with the pending moves, not again here.
	Waiting bool
	// (TakenAlready in Why marks a session an earlier setup took over.)
	// PaneAlone says its pane is the only one of its tmux session (on
	// Arbor's server), so filing that session under a project files only it.
	PaneAlone bool
}

// Launch is what a move could carry over from a session's command line.
type Launch struct {
	Read       bool   // the command line was read
	Model      string // --model, "" for Claude's default
	Permission string // --permission-mode, "bypassPermissions" for --dangerously-skip-permissions, "" for the default
	// Flags are the other words it would be started with again.
	Flags []string
	// Why is why the launch options can't be carried over, "" when they can
	// (or the command line could not be read: Read is false).
	Why string
}

// Folder is a folder that would become a project.
type Folder struct {
	Path string
	Git  bool
	// Tick says the folder is added unless the user unticks it: a git
	// repository that is not a temporary folder. Why says why not.
	Tick bool
	Why  string
	// LastUsed is the newest of its transcripts (zero when it is listed only
	// for a running session).
	LastUsed time.Time
	// Conversations counts its recent transcripts, Worktrees those of them
	// that were in a worktree of it; Running counts its running sessions.
	Conversations, Worktrees, Running int
	// LikeOthersIn is the repository this folder is a top-level subfolder
	// of, when the user already keeps other subfolders of it as projects:
	// it would be a project beside them, not the whole repository.
	LikeOthersIn string
	// ImportsOldSession says AddProject would copy its old
	// .arbor/session.json into the new project (the original stays).
	ImportsOldSession bool
}

// Scan builds the checklist. It only reads.
func Scan(sys System) Report { return scan(sys, true) }

// ScanFound is Scan without the checks of the programs Arbor needs (its
// Requirements stay empty): only the folders and the sessions, all a "what
// is there to bring in" question needs. It looks up no program and runs no
// --version (on a Mac without the developer tools, git --version opens the
// system's install window).
func ScanFound(sys System) Report { return scan(sys, false) }

func scan(sys System, tools bool) Report {
	r := Report{ClaudeDir: sys.ClaudeDir, ArborHome: sys.ArborHome}
	ws := workspace.Open(sys.ArborHome)
	folders := map[string]*Folder{}
	projects := projectFolders(ws)
	r.Sessions = scanSessions(sys, ws, projects, &r)
	if moves, err := LoadMoves(sys.ArborHome); err != nil {
		r.Problems = append(r.Problems, "Could not read the sessions waiting to move in ("+err.Error()+").")
	} else {
		waiting := map[string]bool{}
		for _, m := range moves {
			if !m.Expired(sys.Now()) {
				r.Pending = append(r.Pending, m)
				waiting[m.key()] = true
			}
		}
		for i, s := range r.Sessions {
			r.Sessions[i].Waiting = waiting[Move{PID: s.PID, Start: s.Start}.key()]
		}
	}
	if d, err := LoadDropped(sys.ArborHome, sys.Now()); err == nil {
		r.Dropped = d
	}
	// A session setup took over already is not offered again.
	if rec, _, err := LoadRecord(sys.ArborHome); err == nil {
		taken := map[string]TakenSession{}
		for _, t := range rec.Taken {
			taken[t.key()] = t
		}
		for i, s := range r.Sessions {
			if t, ok := taken[Move{PID: s.PID, Start: s.Start}.key()]; ok && s.Action == AdoptInPlace {
				r.Sessions[i].Action, r.Sessions[i].Why = NothingToDo, TakenAlready
				if p, found, _ := ws.ProjectByID(t.ProjectID); found {
					r.Sessions[i].Project = p
				}
			}
		}
	}
	scanTranscripts(sys, folders, projects, &r)
	for _, s := range r.Sessions {
		if s.Folder == "" || s.Project.ID != "" {
			continue
		}
		f := folders[s.Folder]
		if f == nil {
			f = &Folder{Path: s.Folder}
			folders[s.Folder] = f
		}
		f.LikeOthersIn = s.LikeOthersIn
		f.Running++
	}
	r.Folders = sortFolders(sys, ws, folders, &r)
	if tools {
		r.Requirements = requirements(sys)
	}
	return r
}

// TakenAlready is the Why of a session an earlier "arbor setup" took over
// where it runs (setup.json notes it): it is not offered again.
const TakenAlready = "already taken over by arbor setup"
