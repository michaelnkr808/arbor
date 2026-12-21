package setupscan

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// Applying the checklist. The idea in plain words: the scan only looks; this
// part asks the user which of the listed folders to add, adds them the one
// way Arbor adds a project (workspace.AddProject), and keeps a note of what
// it added (setup.json) so --undo can take exactly that back, and nothing
// else. Everything it writes is in Arbor's home: projects.json and the
// projects' own folders (through AddProject), setup.json and setup.lock.

// Result is what Apply did.
type Result struct {
	Added   []workspace.Project // new projects, now in setup.json
	Already []workspace.Project // folders that were projects already: not claimed
	// Warnings are problems with a folder that was still added (its old
	// session could not be copied in, say).
	Warnings []string
	Failed   []Failure // folders that were not added
	// Adopted are the sessions to be taken over where they run; Moving the
	// ones that wait to move in; SessionFailed the ticked ones setup could
	// not bring in.
	Adopted, Moving []SessionDone
	SessionFailed   []SessionFailure
	// Cancelled are the pending moves cancelled; StillStarting the ones a
	// window is starting right now, so they could not be.
	Cancelled, StillStarting []Move
}

// Failure is a folder that could not be added, and why.
type Failure struct {
	Path string
	Err  error
}

// Apply adds the chosen folders as projects (ApplyChoice with folders only).
func Apply(ws *workspace.Workspace, paths []string) (Result, error) {
	return ApplyChoice(ws, System{Now: time.Now}, Choice{Folders: paths})
}

// SessionDone is a session setup brought in (taken over, or waiting to move
// in), and the project it goes to.
type SessionDone struct {
	Session Session
	Project workspace.Project
}

// SessionFailure is a ticked session setup could not bring in, and why.
type SessionFailure struct {
	Session Session
	Err     error
}

// ApplyChoice does what the user ticked, under the setup lock (so it never
// interleaves with another setup, an undo or a window carrying out a move):
//   - each ticked folder is added as a project through workspace.AddProject
//     and recorded in setup.json. A folder that is a project already is left
//     as it is and never recorded as setup's; the projects that were on the
//     list before are recorded as such;
//   - a session to take over where it runs gets its folder added the same
//     way (the adopt path, :adopt): a running Arbor window then takes it over
//     on its next look, with no restart;
//   - a session to move in gets its folder added and a pending move written
//     (pending-moves.json): which conversation, which process, which folder,
//     what is carried over, and when it was asked;
//   - a pending move the user unticked is cancelled, unless a window is
//     starting it right now (then it says so).
//
// Nothing outside Arbor's home is written, and no session is touched. A
// damaged setup.json or pending-moves.json stops it before anything is done.
func ApplyChoice(ws *workspace.Workspace, sys System, c Choice) (Result, error) {
	var res Result
	now := time.Now
	if sys.Now != nil {
		now = sys.Now
	}
	lock, err := ws.LockSetup()
	if err != nil {
		return res, err
	}
	defer lock.Release()
	rec, _, err := LoadRecord(ws.Home())
	if err != nil {
		return res, err
	}
	moves, err := LoadMoves(ws.Home())
	if err != nil {
		return res, err
	}
	before, err := ws.ListProjects()
	if err != nil {
		return res, err
	}
	rec.Existed = existedNow(rec, before)
	added := map[string]workspace.Project{} // what this run found or added, by folder
	addFolder := func(path string) (workspace.Project, error) {
		if p, ok := added[path]; ok {
			return p, nil
		}
		if p, ok, err := ws.FindProject(path); err == nil && ok {
			// A project already: AddProject would only try its old
			// session's import again.
			res.Already = append(res.Already, p)
			added[path] = p
			return p, nil
		}
		if beforeAdd != nil {
			beforeAdd(path)
		}
		p, created, err := ws.AddProjectNew(path)
		if err != nil {
			if p.ID == "" {
				res.Failed = append(res.Failed, Failure{Path: path, Err: err})
				return p, err
			}
			// Listed, but its old session could not be copied in.
			res.Warnings = append(res.Warnings, err.Error())
		}
		added[path] = p
		if !created {
			// Another Arbor window added it after the look: not setup's.
			res.Already = append(res.Already, p)
			return p, nil
		}
		res.Added = append(res.Added, p)
		entry := AddedProject{ID: p.ID, Name: p.Name, Path: p.Path, Added: p.Added}
		if i := rec.addedIndex(p.ID); i >= 0 {
			rec.Added[i] = entry // added again after it was removed
		} else {
			rec.Added = append(rec.Added, entry)
		}
		// Noted at once: an apply cut short (Ctrl-C, a crash) leaves no
		// project added that --undo does not know.
		rec.Existed = existedNow(rec, before)
		return p, saveRecord(ws.Home(), rec)
	}
	for _, path := range c.Folders {
		if _, err := addFolder(path); err != nil && !isFailure(res, path) {
			return res, err
		}
	}
	// sessionProject is the project a ticked session goes to: its own, or
	// the one its folder becomes.
	sessionProject := func(s Session) (workspace.Project, error) {
		if s.Project.ID != "" {
			return s.Project, nil
		}
		if s.Folder == "" {
			return workspace.Project{}, errors.New("Arbor can't tell which folder it belongs to")
		}
		if sys.UserHome != "" && canonical(s.Folder) == canonical(sys.UserHome) {
			return workspace.Project{}, errors.New("it runs in your home folder, which setup never makes a project")
		}
		p, err := addFolder(s.Folder)
		if err != nil && !isFailure(res, s.Folder) {
			return p, err // setup.json could not be written: stop
		}
		if p.ID == "" {
			return p, fmt.Errorf("its folder %s could not be added", s.Folder)
		}
		return p, nil
	}
	for _, s := range c.Adopt {
		p, err := sessionProject(s)
		if err != nil {
			res.SessionFailed = append(res.SessionFailed, SessionFailure{Session: s, Err: err})
			continue
		}
		res.Adopted = append(res.Adopted, SessionDone{Session: s, Project: p})
		t := TakenSession{PID: s.PID, Start: s.Start, Cwd: s.Cwd, ProjectID: p.ID, At: now()}
		// Filed under its project the way m files a session (by its tmux
		// session's name), so every Arbor window lists it there, not only a
		// window of that project; only when its pane is the only one of that
		// tmux session, so nothing else is filed with it, and never over a
		// filing the person made with m.
		if s.PaneAlone && s.Pane.Session != "" {
			filings, ferr := ws.AgentFilings()
			f, filed := filings[s.Pane.Session]
			switch {
			case ferr != nil:
				res.Warnings = append(res.Warnings, "the session "+SessionLabel(s, sys.UserHome)+" was taken over, but Arbor could not read where sessions are filed ("+ferr.Error()+"), so it is listed under its project only in a window of that project")
			case filed && f.ProjectID != p.ID:
				res.Warnings = append(res.Warnings, "the session "+SessionLabel(s, sys.UserHome)+" was taken over; its tmux session "+s.Pane.Session+" is filed under another project already (with m), and setup left that as it is")
			default:
				if err := ws.SetAgentFiling(s.Pane.Session, p.ID); err != nil {
					res.Warnings = append(res.Warnings, "the session "+SessionLabel(s, sys.UserHome)+" was taken over, but Arbor could not file it under project "+p.Name+" ("+err.Error()+")")
				} else {
					t.Filed = s.Pane.Session
				}
			}
		}
		rec.Taken = append(slices.DeleteFunc(rec.Taken, func(o TakenSession) bool { return o.key() == t.key() }), t)
	}
	if len(c.Adopt) > 0 {
		// Taken-over sessions whose process has ended are forgotten.
		if l, ok := tableLook(sys); ok {
			var ended []TakenSession
			rec.Taken = slices.DeleteFunc(rec.Taken, func(t TakenSession) bool {
				gone := !l.alive(t.PID, t.Start)
				if gone {
					ended = append(ended, t)
				}
				return gone
			})
			rec.Taken = append(rec.Taken, unfileEnded(ws, ended, rec.Taken, &res)...)
		}
	}
	for _, s := range c.Move {
		why := cannotBringIn(s)
		if why == "" {
			why = relativeConfigDir(sys, s)
		}
		if why != "" || s.Action != MoveWhenQuit {
			if why == "" {
				why = "it is not a session setup moves in"
			}
			res.SessionFailed = append(res.SessionFailed, SessionFailure{Session: s, Err: errors.New(why)})
			continue
		}
		p, err := sessionProject(s)
		if err != nil {
			res.SessionFailed = append(res.SessionFailed, SessionFailure{Session: s, Err: err})
			continue
		}
		m := Move{SessionID: s.SessionID, PID: s.PID, Start: s.Start, Cwd: s.Cwd, Carry: s.Carry, Asked: now()}
		size, _, found, terr := transcriptOf(sys.ClaudeDir, s.Cwd, s.SessionID)
		switch {
		case terr != nil:
			res.SessionFailed = append(res.SessionFailed, SessionFailure{Session: s, Err: errors.New("Arbor can't read its saved conversation (" + terr.Error() + ")")})
			continue
		case !found:
			res.SessionFailed = append(res.SessionFailed, SessionFailure{Session: s, Err: errors.New(noConversationYet)})
			continue
		}
		if why := m.bound(m.Asked); why != "" {
			res.SessionFailed = append(res.SessionFailed, SessionFailure{Session: s, Err: errors.New(why)})
			continue
		}
		m.Watch = Watch{AliveAt: m.Asked, AliveSize: size}
		if i := indexOf(moves, m.key()); i >= 0 {
			moves[i] = m // asked again: the newer ask counts
		} else {
			moves = append(moves, m)
		}
		res.Moving = append(res.Moving, SessionDone{Session: s, Project: p})
	}
	starting := startingAlive(sys)
	for _, m := range c.Cancel {
		i := indexOf(moves, m.key())
		switch {
		case i < 0:
			res.Cancelled = append(res.Cancelled, m) // gone already: moved in, dropped or cancelled meanwhile
		case starting(moves[i]):
			res.StillStarting = append(res.StillStarting, moves[i])
		default:
			res.Cancelled = append(res.Cancelled, moves[i])
			moves = append(moves[:i], moves[i+1:]...)
		}
	}
	if len(c.Move)+len(c.Cancel) > 0 {
		// A conversation ticked again is no longer listed as dropped.
		moving := map[string]bool{}
		for _, d := range res.Moving {
			moving[d.Session.SessionID] = true
		}
		keep := func(d DroppedMove) bool { return !moving[d.SessionID] }
		if err := saveMovesKeeping(ws.Home(), moves, keep); err != nil {
			// Nothing of it was written: no session waits, none was cancelled.
			for _, d := range res.Moving {
				res.SessionFailed = append(res.SessionFailed, SessionFailure{Session: d.Session, Err: err})
			}
			res.Moving, res.Cancelled, res.StillStarting = nil, nil, nil
			return res, err
		}
	}
	rec.Existed = existedNow(rec, before)
	return res, saveRecord(ws.Home(), rec)
}

// isFailure reports whether adding path is one of the result's failures (a
// folder that could not be added, as opposed to setup.json that could not be
// written).
func isFailure(res Result, path string) bool {
	for _, f := range res.Failed {
		if f.Path == path {
			return true
		}
	}
	return false
}

// noConversationYet is why a session with nothing saved can't move in.
const noConversationYet = "nothing of its conversation is saved yet, so there is nothing to continue (say something in it, then run setup again)"

// beforeAdd is a test hook: it runs after Apply looked a folder up and
// before it adds it, where another window could add it first.
var beforeAdd func(path string)

// SetBeforeAdd sets the beforeAdd hook, for the tests of "arbor setup"'s
// Ctrl-C in cmd/arbor (an interrupt sent while setup writes). Nothing else
// calls it.
func SetBeforeAdd(f func(path string)) { beforeAdd = f }

// existedNow is the record's projects that were Arbor's before setup: the
// ones noted earlier and the ones listed before this run, never Personal and
// never one setup added.
func existedNow(rec Record, before []workspace.Project) []KnownProject {
	var out []KnownProject
	seen := map[string]bool{}
	add := func(k KnownProject) {
		if seen[k.ID] || rec.addedIndex(k.ID) >= 0 {
			return
		}
		seen[k.ID] = true
		out = append(out, k)
	}
	for _, k := range rec.Existed {
		add(k)
	}
	for _, p := range before {
		if !p.IsPersonal() {
			add(KnownProject{ID: p.ID, Path: p.Path})
		}
	}
	return out
}

// UndoResult is what Undo did with each project setup had added.
type UndoResult struct {
	// Nothing: setup had added no project (no record, or an empty one) and
	// no move was pending.
	Nothing bool
	// Cancelled are the pending moves cancelled; StillStarting the ones a
	// window is starting right now (they could not be).
	Cancelled, StillStarting []Move
	Removed                  []AddedProject
	// Kept were in use and the user said no: they stay, and in the record.
	Kept []AddedProject
	// Gone were off Arbor's list already; NotSetups were removed and added
	// again since, so they are the user's now. Both leave the record.
	Gone, NotSetups []AddedProject
	Failed          []UndoFailure // could not be removed: they stay in the record
	// Left counts the projects still in the record afterwards (0: the
	// record is gone).
	Left int
}

// UndoFailure is a project that could not be removed, and why.
type UndoFailure struct {
	Project AddedProject
	Err     error
}

func unfileEnded(ws *workspace.Workspace, ended, still []TakenSession, res *Result) []TakenSession {
	keep := map[string]bool{}
	for _, t := range still {
		if t.Filed != "" {
			keep[t.Filed] = true
		}
	}
	drop := map[string]string{}
	for _, t := range ended {
		if t.Filed != "" && !keep[t.Filed] {
			drop[t.Filed] = t.ProjectID
		}
	}
	if len(drop) == 0 {
		return nil
	}
	err := ws.ForgetAgentFilings(func(agent string, f workspace.AgentFiling) bool {
		project, ok := drop[agent]
		return ok && f.ProjectID == project
	})
	if err != nil {
		res.Warnings = append(res.Warnings, "a taken-over session has ended, but Arbor could not take back where it was filed ("+err.Error()+"); the next setup tries again")
	}
	left, rerr := ws.AgentFilings()
	var retry []TakenSession
	for _, t := range ended {
		project, ok := drop[t.Filed]
		if !ok {
			continue
		}
		if f, filed := left[t.Filed]; rerr != nil || (filed && f.ProjectID == project) {
			retry = append(retry, t)
		}
	}
	if err == nil && len(retry) > 0 {
		res.Warnings = append(res.Warnings, "a taken-over session has ended, but another Arbor window was busy with where sessions are filed; the next setup takes the filing back")
	}
	return retry
}

// InUse is why a project setup added should not go without asking: it has
// Arbor agents, or another Arbor window is using it. Empty when neither.
func InUse(ws *workspace.Workspace, p workspace.Project) []string {
	return inUse(ws, p, nil)
}

// inUse is InUse leaving out the filings of the tmux sessions in skip (a
// taken-over session undo counts as such already).
func inUse(ws *workspace.Workspace, p workspace.Project, skip map[string]bool) []string {
	var why []string
	if n, err := agentsIn(ws, p.ID); err != nil {
		why = append(why, "its saved agents could not be read ("+err.Error()+")")
	} else if n > 0 {
		why = append(why, "it has "+plural(n, "Arbor agent", "Arbor agents"))
	}
	if filings, err := ws.AgentFilings(); err == nil {
		n := 0
		for agent, f := range filings {
			if f.ProjectID == p.ID && !skip[agent] {
				n++
			}
		}
		if n > 0 {
			why = append(why, plural(n, "agent is", "agents are")+" filed under it")
		}
	}
	if windowUsing(ws, p.ID) {
		why = append(why, "another Arbor window is using it now")
	}
	return why
}

// agentsIn counts the agents in a project's saved session that are not
// killed: the agents Arbor's list shows under it.
func agentsIn(ws *workspace.Workspace, id string) (int, error) {
	state, err := tree.Load(ws.SessionPath(id))
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	n := 0
	for _, node := range state.Nodes {
		if node.Type.IsAgent() && node.Status != tree.StatusKilled {
			n++
		}
	}
	return n, nil
}

// windowUsing reports whether another Arbor window holds one of the
// project's locks, the way the app knows: the project's lock
// (workspace.LockProject), held while a window changes the project (and the
// whole time by an older Arbor that has it open), or its daily-log lock
// (workspace.LockProjectLog), which a running window keeps for as long as it
// runs once it has logged something of the project's agents. Each is only
// tried, never waited for, and given back at once. A project with no
// folder in Arbor's home yet has had no window lock it, and none is made.
// A lock that can't be tried at all counts as in use, so the user is asked.
func windowUsing(ws *workspace.Workspace, id string) bool {
	if _, err := os.Stat(filepath.Dir(ws.SessionPath(id))); err != nil {
		return false
	}
	l, err := ws.LockProject(id, 0)
	if err != nil {
		return true
	}
	l.Release()
	l, err = ws.LockProjectLog(id)
	if err != nil {
		return true
	}
	l.Release()
	return false
}

// Undo takes back the projects setup added, under the setup lock: each one
// still on Arbor's list as setup added it is removed the way the app removes
// a project (workspace.RemoveProject: off the list, its data kept in Arbor's
// home). One in use (InUse) is removed only when ask says yes. No session is
// stopped or touched. The record keeps only what stays (none: it is removed).
func Undo(ws *workspace.Workspace, ask func(p workspace.Project, why []string) bool) (UndoResult, error) {
	return UndoAll(ws, System{}, ask)
}

// UndoAll is Undo, and it first cancels every pending move (moves.go),
// under the same lock: one a window is starting right now can't be, and is
// said to be. A session already moved in or taken over stays as it is: undo
// never stops a session, types into it or takes it off Arbor's records.
// sys answers whether the window starting a move still runs.
func UndoAll(ws *workspace.Workspace, sys System, ask func(p workspace.Project, why []string) bool) (UndoResult, error) {
	var res UndoResult
	rec, found, err := LoadRecord(ws.Home())
	if err != nil {
		return res, err
	}
	f, err := loadMovesFile(ws.Home())
	if err != nil {
		return res, err
	}
	if !found && len(f.Moves) == 0 && len(f.Dropped) == 0 {
		res.Nothing = true
		return res, nil
	}
	lock, err := ws.LockSetup()
	if err != nil {
		return res, err
	}
	defer lock.Release()
	if f, err = loadMovesFile(ws.Home()); err != nil {
		return res, err
	}
	moves := f.Moves
	if rec, found, err = LoadRecord(ws.Home()); err != nil {
		return res, err
	}
	if len(moves) > 0 || len(f.Dropped) > 0 {
		starting := startingAlive(sys)
		var stay []Move
		for _, m := range moves {
			if starting(m) {
				res.StillStarting = append(res.StillStarting, m)
				stay = append(stay, m)
				continue
			}
			res.Cancelled = append(res.Cancelled, m)
		}
		// Undo clears the list of dropped moves too.
		if err := saveMovesKeeping(ws.Home(), stay, func(DroppedMove) bool { return false }); err != nil {
			return res, err
		}
	}
	// The taken-over sessions still running, by project: undo asks before
	// it removes a project that has one (it never stops or un-adopts them).
	l, tableOK := tableLook(sys)
	takenIn := map[string]int{}
	filedBySetup := map[string]bool{} // tmux sessions setup filed for a live take-over: counted once, as taken over
	var liveTaken []TakenSession
	for _, t := range rec.Taken {
		if tableOK && !l.alive(t.PID, t.Start) {
			continue
		}
		liveTaken = append(liveTaken, t)
		takenIn[t.ProjectID]++
		if t.Filed != "" {
			filedBySetup[t.Filed] = true
		}
	}
	if !found || len(rec.Added) == 0 {
		res.Nothing = len(res.Cancelled)+len(res.StillStarting) == 0
		return res, saveRecord(ws.Home(), Record{Taken: liveTaken})
	}
	list, err := ws.ListProjects()
	if err != nil {
		return res, err
	}
	byID := map[string]workspace.Project{}
	for _, p := range list {
		byID[p.ID] = p
	}
	var stay []AddedProject
	all := rec.Added
	for i, a := range all {
		cur, ok := byID[a.ID]
		switch {
		case rec.existedIndex(a.ID) >= 0:
			// Was Arbor's before setup (only a hand edit puts it in both).
			res.NotSetups = append(res.NotSetups, a)
			continue
		case !ok:
			res.Gone = append(res.Gone, a)
			continue
		case cur.Path != a.Path || !cur.Added.Equal(a.Added):
			res.NotSetups = append(res.NotSetups, a)
			continue
		}
		why := inUse(ws, cur, filedBySetup)
		if n := takenIn[cur.ID]; n > 0 {
			why = append(why, plural(n, "session setup took over runs", "sessions setup took over run")+" in it")
		}
		if len(why) > 0 && !ask(cur, why) {
			res.Kept = append(res.Kept, a)
			stay = append(stay, a)
			continue
		}
		if err := ws.RemoveProject(cur.ID); err != nil {
			res.Failed = append(res.Failed, UndoFailure{Project: a, Err: err})
			stay = append(stay, a)
			continue
		}
		res.Removed = append(res.Removed, a)
		// Noted at once, as Apply notes each add: an undo cut short leaves a
		// record that lists only what is still on the list.
		rest := append(append([]AddedProject(nil), stay...), all[i+1:]...)
		liveTaken = slices.DeleteFunc(liveTaken, func(t TakenSession) bool { return t.ProjectID == a.ID })
		if err := saveRecord(ws.Home(), Record{Added: rest, Existed: rec.Existed, Taken: liveTaken}); err != nil {
			return res, err
		}
	}
	rec.Added, rec.Taken = stay, liveTaken
	if len(stay) == 0 {
		rec = Record{Taken: liveTaken}
	}
	res.Left = len(stay)
	return res, saveRecord(ws.Home(), rec)
}

// AskYesNo prints a question and reads one answer: y or yes is yes, anything
// else (and the end of the input) is no.
func AskYesNo(in *bufio.Reader, out io.Writer, question string) bool {
	fmt.Fprint(out, question+" [y/N] ")
	line, err := in.ReadString('\n')
	answer := strings.ToLower(strings.TrimSpace(line))
	if answer == "" && err != nil {
		fmt.Fprintln(out)
	}
	return answer == "y" || answer == "yes"
}
