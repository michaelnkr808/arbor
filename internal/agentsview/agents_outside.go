package agentsview

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// This file is adopting the Claude sessions Arbor did not start.
//
// The idea in plain words: the owner already runs Claude in tmux panes. Each
// running Claude keeps a small card (~/.claude/sessions/<its pid>.json) naming
// its conversation, folder and start time. On every poll Arbor reads the cards,
// keeps only the ones whose process is really alive (same pid, same start
// time), finds each one's tmux pane by walking up from its pid, and marks the
// matching row "outside". The tree then shows it as a full agent. Arbor only
// ever reads: it types nothing into it, and it records who the session is so
// that b can fork it, D can diff its folder and w can stop it politely.

// OutsideSession is what one poll learned about a session Arbor did not start.
type OutsideSession struct {
	PID         int
	ProcStart   string // the process start time from the card (UTC, as ps prints it)
	SessionID   string // the conversation it is in now (it changes on /clear and /resume)
	Cwd         string // the folder it works in now
	Status      string // the card's own word: "idle", "busy", ...
	TmuxSession string
	Pane        string // the pane id, such as "%12"
	PanePID     int    // the pane's first process (usually the owner's shell)
	// Branch is the branch of the linked worktree the session works in, "" when
	// it works in the folder of its project itself.
	Branch string
	Parked string
}

// outsideOps are the ways the adoption reads the machine, so tests can stand in.
type outsideOps struct {
	set      bool
	cardsDir string
	ps       claudecode.ProcStartFunc
	signal   func(pid int, sig syscall.Signal) error
	wait     time.Duration // how long a stop waits for the process to go; 0 means 8 seconds
}

// SetOutsideOps replaces where the cards are read, how a process start time is
// found and how a signal is sent (tests). Nil keeps the real one.
func (m *State) SetOutsideOps(cardsDir string, ps claudecode.ProcStartFunc, signal func(int, syscall.Signal) error) {
	m.agents.outside = outsideOps{set: true, cardsDir: cardsDir, ps: ps, signal: signal}
}

// SetLaunchReader replaces how a process's argument list is read (another
// package's tests, which have no such process). Nil puts the system's back.
func (m *State) SetLaunchReader(f func(pid int) ([]string, error)) { m.agents.launchArgv = f }

// standInPS, when set, reads process start times in place of the real ps
// wherever a State has no reader of its own (SetStandInPS).
var standInPS claudecode.ProcStartFunc

var standInExact func(pids []int) (map[int]claudecode.ExactStart, string)

// SetStandInPS makes every State without its own reader (SetOutsideOps) ask
// ps for process start times, nil for the real ps. For another package's
// tests, whose made-up processes the real ps can't see; set once, before any
// test runs.
func SetStandInPS(ps claudecode.ProcStartFunc) { standInPS = ps }

// cardOps is the card folder and the process start reader in use. No home
// folder (in tests) means no cards.
func (m *State) cardOps() (string, claudecode.ProcStartFunc) {
	o := m.agents.outside
	ps := o.ps // nil means the real one (liveCards asks it once for all; the checks below use realPS)
	if ps == nil {
		ps = standInPS
	}
	if o.set {
		return o.cardsDir, ps
	}
	if home := m.host.UserHome(); home != "" {
		return filepath.Join(claudecode.ConfigDir(home), "sessions"), ps
	}
	return "", ps
}

func (m *State) StartedGone() func(pid int) bool {
	if _, ps := m.cardOps(); ps != nil {
		return nil
	}
	return claudecode.PIDGone
}

// ---- the poll's part ----

// interactiveCards keeps the cards of sessions in a terminal.
func interactiveCards(all map[int]claudecode.Card) map[int]claudecode.Card {
	if all == nil {
		return nil
	}
	live := map[int]claudecode.Card{}
	for pid, c := range all {
		if c.Interactive() {
			live[pid] = c
		}
	}
	return live
}

// liveCardsAll is every card in dir whose process is alive and started when
// the card says, of any kind (a background claude -p too), by pid.
func liveCardsAll(dir string, ps claudecode.ProcStartFunc) map[int]claudecode.Card {
	if dir == "" {
		return nil
	}
	cards := claudecode.ReadCards(dir)
	if ps == nil {
		var pids []int
		for _, c := range cards {
			pids = append(pids, c.PID)
		}
		ps = claudecode.FromTable(claudecode.PSStarts(pids))
	}
	live := map[int]claudecode.Card{}
	for _, c := range cards {
		if c.IsLive(ps) {
			live[c.PID] = c
		}
	}
	return live
}

// applyCards makes each listed terminal session say what its card says: the
// card follows /clear and /resume at once, the list may lag. Background
// sessions and sessions with no live card are left as listed.
func applyCards(sessions []claudecode.Session, cards map[int]claudecode.Card) {
	for i := range sessions {
		s := &sessions[i]
		if s.PID <= 1 {
			continue
		}
		if c, ok := cards[s.PID]; ok {
			s.SessionID = c.SessionID
			s.NameByUser = c.NamedByUser() && s.Name != ""
			if c.Cwd != "" {
				s.Cwd = c.Cwd
			}
		}
	}
}

// outsideSessions picks the listed sessions Arbor could adopt: a live card
// for the pid, a pane found by walking up the parent table on Arbor's own tmux
// server (and the card's pane id agreeing when it names one), and alone in
// its conversation. Whether Arbor started one is not decided here: the
// origin table is (origin.go, tracking.OriginOf), and only a session it
// finds Arbor did not start is drawn as outside. The result is keyed by the
// session's list id.
func outsideSessions(sessions []claudecode.Session, cards map[int]claudecode.Card, tm tmuxResult) map[string]OutsideSession {
	out := map[string]OutsideSession{}
	inConversation := map[string]int{} // live cards per conversation
	for _, c := range cards {
		inConversation[c.SessionID]++
	}
	for _, s := range sessions {
		c, ok := cards[s.PID]
		if !ok {
			continue
		}
		if inConversation[c.SessionID] > 1 {
			continue // two live processes in one conversation: neither is adopted until it is sorted out
		}
		name, pane, panePID := tm.Names[s.ID], tm.Panes[s.ID], tm.PanePIDs[s.ID]
		if name == "" || pane == "" || panePID <= 1 {
			continue // not in a pane of Arbor's tmux server (or a helper of another Claude)
		}
		if want := c.PaneID(); want != "" && want != pane {
			continue // the card names another pane: not the one the walk reached
		}
		out[s.ID] = OutsideSession{
			PID: c.PID, ProcStart: c.ProcStart, SessionID: c.SessionID, Cwd: c.Cwd, Status: c.Status,
			TmuxSession: name, Pane: pane, PanePID: panePID, Branch: linkedWorktreeBranch(c.Cwd), Parked: s.Parked.Job,
		}
	}
	return out
}

// outsideMark is the faint word after an outside agent's name.
func outsideMark(o OutsideSession) string {
	if o.Branch != "" {
		return "outside · " + common.CleanLine(o.Branch, 30)
	}
	return "outside"
}

// ident is what an agent letter and other "same agent" memory is keyed by: for
// an outside agent the process (pid and start time), which survives /clear and
// /resume; for any other row its key.
func (r Row) ident() string {
	if r.Outside != nil {
		return "outside:" + strconv.Itoa(r.Outside.PID) + ":" + r.Outside.ProcStart
	}
	return r.Key
}

// ---- an agent Arbor started that this run has no memory of ----
//
// The idea in plain words: Arbor remembers which agents it started this run,
// and it keeps a record of each on its project's tree. An agent whose start
// left no record (started by a build of Arbor that wrote records only while
// the agent's project was open, say an approved specialist whose project was
// not opened before Arbor quit) has neither, so a later run would take it for
// one Arbor did not start.
// Its start left two marks that only Arbor leaves together, though: its tmux
// session carries the project's id (@arbor-project), and its Claude process
// was launched with a prompt file Arbor composed in that project's prompts
// folder inside Arbor's home. A session without the mark (another agent's
// script started it again with Arbor's own command line, say) is recognised
// by the prompt file alone: its folder, projects/<id>/prompts, names the
// project, and it must be the file composed for that session's name. Each
// poll checks the marks on the live process,
// with the checks a stop of an outside agent makes; an agent that passes all
// of them is Arbor's own, and its project's tree gives it the record on the
// next poll, whether that project is open or not (agentops SyncClaudeNodes,
// run for every listed project). Any doubt leaves it outside, exactly as
// before.

// recognisedAgent is a live agent whose marks the poll checked: what each
// mark says (Marks; tracking.OriginOf decides whether they prove Arbor
// started it, origin row 4) and, for one they prove, what it was launched
// with, which its record keeps.
type recognisedAgent struct {
	Marks     tracking.Marks
	ProjectID string // the project its marks name
	PID       int    // the Claude process the poll resolved for its pane
	ProcStart string
	Session   string // its own tmux session (never Arbor's)
	Pane      string
	Cwd       string        // the folder it works in, from its card
	Launch    RestartLaunch // how it was launched (model, permission, skip, effort, the prompt file)
	Role      string        // the identity its prompt was composed from, "" when that can't be told
	Flags     string        // the owner's extra flags, from its session's @arbor-flags option ("" for none)
	Asked     string
}

// effort is the --effort it was launched with, "".
func (r recognisedAgent) effort() string {
	for i := 0; i+1 < len(r.Launch.Args); i++ {
		if r.Launch.Args[i] == "--effort" {
			return r.Launch.Args[i+1]
		}
	}
	return ""
}

// recogniseInput is what the poll's recognition reads, copied on the screen
// thread.
type recogniseInput struct {
	ws       *workspace.Workspace
	cardsDir string
	ps       claudecode.ProcStartFunc        // nil means the real one
	argv     func(pid int) ([]string, error) // nil means the real one
	inTmux   bool                            // Arbor runs inside tmux (so it has an own session to keep apart)
}

// recogniseSetup copies what the recognition needs, on the screen thread.
func (m *State) recogniseSetup() recogniseInput {
	in := recogniseInput{ws: m.host.Workspace(), argv: m.agents.launchArgv}
	in.cardsDir, in.ps = m.cardOps()
	in.inTmux = m.desk != nil && m.desk.InTmux()
	return in
}

// recogniseOwn runs in the poll's goroutine after the outside check: the
// marks of every session that check found, by list id, also of one a record
// holds (a record filed in the wrong project is moved by them: app
// repairMisfiled). A session whose marks can't be read at all is left out.
func recogniseOwn(in recogniseInput, outside map[string]OutsideSession, allCards map[int]claudecode.Card, tm tmuxResult, projects map[string]workspace.Project) map[string]recognisedAgent {
	if len(outside) == 0 || in.ws == nil || !tm.Ok {
		return nil
	}
	argv := in.argv
	if argv == nil {
		argv = readArgv
	}
	type launched struct {
		id  string
		o   OutsideSession
		rec recognisedAgent
	}
	var all []launched
	var pids []int
	for id, o := range outside {
		rec, why := recogniseLaunch(in, id, o, allCards, tm, projects, argv)
		if why != "" {
			continue
		}
		all = append(all, launched{id, o, rec})
		pids = append(pids, o.PID)
	}
	ps := in.ps
	if ps == nil && len(pids) > 0 {
		ps = claudecode.FromTable(claudecode.PSStarts(pids))
	}
	out := map[string]recognisedAgent{}
	for _, l := range all {
		if rec, why := recogniseCard(in, l.o, l.rec, ps); why == "" {
			out[l.id] = rec
		}
	}
	return out
}

// recogniseLaunch reads the marks of one session that its launch holds (what
// tracking.Marks holds, each as the poll found it), or why they can't be read
// (then it has none). recogniseCard then checks the process is still the one
// the poll resolved; the poll asks ps about every session at once in between.
func recogniseLaunch(in recogniseInput, id string, o OutsideSession, allCards map[int]claudecode.Card, tm tmuxResult, projects map[string]workspace.Project,
	argv func(int) ([]string, error)) (recognisedAgent, string) {
	var none recognisedAgent
	if projects == nil {
		return none, "the project list could not be read"
	}
	switch {
	case o.PID <= 1 || o.ProcStart == "" || o.TmuxSession == "" || o.Pane == "":
		return none, "the poll did not resolve its process and pane"
	case tm.Names[id] != o.TmuxSession || tm.Panes[id] != o.Pane:
		return none, "the poll did not resolve its process and pane"
	case in.inTmux && tm.Own == "":
		return none, "Arbor's own tmux session is not known"
	case tm.Own != "" && o.TmuxSession == tm.Own:
		return none, "it runs in Arbor's own tmux session"
	}
	rec := recognisedAgent{PID: o.PID, ProcStart: o.ProcStart, Session: o.TmuxSession, Pane: o.Pane, Cwd: o.Cwd, Flags: tm.Flags[id], Asked: tm.Asked[id]}
	// Only a process in a terminal counts: a background claude -p of a task
	// the agent runs shares its conversation and is no second agent (case "busy agent
	// not recognised" in agent-tracking.md).
	inConversation := 0
	for _, c := range allCards {
		if c.SessionID == o.SessionID && c.Interactive() {
			inConversation++
		}
	}
	rec.Marks.AloneInConv = inConversation == 1
	args, err := argv(o.PID)
	if err != nil || len(args) == 0 {
		return none, "its launch can't be read"
	}
	// ParseLaunch refuses every flag Arbor does not pass itself. That is what
	// keeps out the other Claude processes that sit in tmux panes with a prompt
	// file, such as Claude Code's own teammates (started with their agent and
	// team flags): only a command line Arbor could have produced gets past it.
	// The owner's extra flags (the session's @arbor-flags option) are Arbor's
	// own too: taken out of the command line before the check.
	launch, why := ParseLaunchWithout(args, rec.Flags)
	rec.Marks.OnlyArborFlags = why == ""
	rec.Marks.PromptFiles = promptFlags(args)
	project := tm.Projects[id]
	if project == "" {
		// No mark on its session (started again by another agent's script, say,
		// with Arbor's own command line): the prompt file Arbor composed for it
		// names the project, and the marks below still hold it to that
		// project's prompts folder and to the file composed for this session's name.
		var file string
		if project, file = projectOfPrompt(in.ws.Home(), launch.PromptFile); project != "" {
			launch.PromptFile = file // the same file, spelled under Arbor's home
		}
	}
	_, known := projects[project]
	rec.Marks.Project, rec.Marks.KnownProject, rec.ProjectID = project, known, project
	if promptInProject(in.ws.Home(), project, launch.PromptFile) {
		rec.Marks.PromptForSession = ownPrompt(in.ws, project, o.TmuxSession, rec.Asked, launch.PromptFile) != ""
	}
	rec.Launch = launch
	return rec, ""
}

// recogniseCard is the rest of the marks, read after the launch: the process is
// still the one the poll resolved, and which identity its prompt names.
func recogniseCard(in recogniseInput, o OutsideSession, rec recognisedAgent, ps claudecode.ProcStartFunc) (recognisedAgent, string) {
	var none recognisedAgent
	project := rec.ProjectID
	// Read after the launch: the process is still the one the poll resolved.
	// Whether it is busy or idle says nothing about whose it is, so it is not
	// read (case "busy agent not recognised" in agent-tracking.md: an agent busy with a background task at every poll
	// stayed outside).
	card, err := claudecode.ReadCard(in.cardsDir, o.PID)
	switch {
	case in.cardsDir == "" || err != nil:
		return none, "its card can't be read"
	case !card.IsLive(ps) || card.ProcStart != o.ProcStart:
		return none, "its process ended or was replaced during the check"
	}
	if card.SessionID != o.SessionID && (card.ParkedJob == "" || card.ParkedJob != o.Parked) || card.PaneID() != o.Pane {
		return none, "its card changed during the check"
	}
	if rec.Marks.PromptForSession {
		role, sure := roleOfPrompt(in.ws, project, o.TmuxSession, rec.Asked, rec.Launch.PromptFile)
		if !sure {
			// Which identity it was started with can't be told: a :close
			// would bring it back as plain Claude, so the marks prove nothing.
			rec.Marks.PromptForSession = false
		}
		rec.Role = role
	}
	return rec, ""
}

// projectOfPrompt is the project id of a prompt file in Arbor's own
// projects/<id>/prompts folder, "" for any other path, and the file's path
// spelled under home (the form the checks after it compare). A path that
// reaches the folder only through a link (a symlinked home, say) counts once
// every link is followed; anything that can't be resolved gives "".
// promptInProject then checks the file itself.
func projectOfPrompt(home, file string) (id, inHome string) {
	if home == "" || file == "" || !filepath.IsAbs(file) {
		return "", ""
	}
	under := func(home, file string) string {
		dir := filepath.Dir(file)
		if filepath.Base(dir) != "prompts" {
			return ""
		}
		projectDir := filepath.Dir(dir)
		if filepath.Dir(projectDir) != filepath.Join(home, "projects") {
			return ""
		}
		return filepath.Base(projectDir)
	}
	clean := filepath.Clean(file)
	if id := under(filepath.Clean(home), clean); id != "" {
		return id, clean
	}
	realHome, err := filepath.EvalSymlinks(home)
	if err != nil {
		return "", ""
	}
	real, err := filepath.EvalSymlinks(clean)
	if err != nil {
		return "", ""
	}
	if id := under(realHome, real); id != "" {
		return id, filepath.Join(filepath.Clean(home), "projects", id, "prompts", filepath.Base(real))
	}
	return "", ""
}

// promptFlags counts the --append-system-prompt-file flags of a command line
// (either spelling): ParseLaunch keeps the last of several, which would let a
// second file hide behind the one that passes.
func promptFlags(args []string) int {
	n := 0
	for _, a := range args {
		if a == "--append-system-prompt-file" || strings.HasPrefix(a, "--append-system-prompt-file=") {
			n++
		}
	}
	return n
}

// ownPrompt is the name file is the prompt Arbor composes for, "" for none:
// the agent of this tmux session in the project (workspace BriefPromptPath, which names it
// after the agent and a hash of the name), not just any file of the folder.
// Arbor composes it under the name it asked for, and tmux may have given the
// session that name with a clash suffix ("-2", tmuxdesk freeName), or a restart
// may run it under such a name while it composes the plain one
// (backToPlainName): so the session's plain name counts too. A session renamed
// by hand no longer matches, and stays outside.
func ownPrompt(ws *workspace.Workspace, projectID, session, asked, file string) (named string) {
	clean := filepath.Clean(file)
	if session == "" {
		return ""
	}
	if clean == filepath.Clean(ws.BriefPromptPath(projectID, session)) {
		return session
	}
	if plain := tmuxdesk.PlainNameAsked(session, asked); plain != session && clean == filepath.Clean(ws.BriefPromptPath(projectID, plain)) {
		return plain
	}
	return ""
}

// promptInProject reports whether file is a prompt file in the prompts folder
// of the project in Arbor's home: an absolute path with no "..", directly in
// projects/<id>/prompts, a regular file, and the same place once every link
// is followed (no link out of the folder, nor a folder on the way that is one).
func promptInProject(home, projectID, file string) bool {
	if home == "" || projectID == "" || file == "" || !filepath.IsAbs(file) || !filepath.IsAbs(home) {
		return false
	}
	if projectID != filepath.Base(projectID) || projectID == "." || projectID == ".." {
		return false
	}
	for _, part := range strings.Split(filepath.ToSlash(file), "/") {
		if part == ".." {
			return false
		}
	}
	folder := filepath.Join(home, "projects", projectID, "prompts")
	if filepath.Dir(filepath.Clean(file)) != folder {
		return false
	}
	realHome, err := filepath.EvalSymlinks(home)
	if err != nil {
		return false
	}
	real, err := filepath.EvalSymlinks(filepath.Clean(file))
	if err != nil || filepath.Dir(real) != filepath.Join(realHome, "projects", projectID, "prompts") {
		return false
	}
	info, err := os.Lstat(real)
	return err == nil && info.Mode().IsRegular()
}

// roleOfPrompt is the identity a composed prompt file was made from: the role
// whose prompt copy the file's note names (workspace OriginalPrompt). role is
// "" with sure true for a prompt of position lines only (no note beside it)
// that the team file does not give an identity either. sure is false whenever
// the sources do not agree or can't be read: a note naming a file that is no
// single role's copy, a role list that can't be read, a team file that can't
// be read or remembers another identity. A :close would otherwise bring the
// agent back as plain Claude without saying so, so such an agent stays outside.
func roleOfPrompt(ws *workspace.Workspace, projectID, name, asked, promptFile string) (role string, sure bool) {
	original := ws.OriginalPrompt(promptFile)
	roles, _, err := ws.LoadRoles()
	if err != nil {
		return "", false
	}
	if original != "" && filepath.Clean(original) != filepath.Clean(promptFile) {
		for _, r := range roles {
			if r.File != "" && filepath.Clean(ws.RolePromptCopy(r.File)) == filepath.Clean(original) {
				if role != "" {
					return "", false // two roles share the copy
				}
				role = r.Name
			}
		}
		if slug := strings.TrimSuffix(filepath.Base(original), ".md"); role == "" && filepath.Clean(ws.RolePromptCopy(slug+".md")) == filepath.Clean(original) {
			if r, ok := workspace.FindRole(roles, slug); ok {
				role = r.Name
			}
		}
		if role == "" {
			return "", false // an identity file that is no role's copy: it can't be given back
		}
	}
	notes, err := ws.LoadTeamNotes(projectID)
	if err != nil {
		return "", false
	}
	for _, key := range []string{name, tmuxdesk.PlainNameAsked(name, asked)} {
		if note, ok := notes[key]; ok && note.Role != "" && note.Role != role {
			if r, found := workspace.FindRole(roles, note.Role); found && r.Name == role {
				continue
			}
			return "", false // the team file remembers another identity (or one where the prompt has none)
		}
	}
	return role, true
}

// ---- which folder a session is in ----

// workTreeTop walks up from dir to the folder holding ".git" and returns it
// with the ".git" path, or "" when there is none. It only looks at the disk.
func workTreeTop(dir string) (top, dotgit string) {
	for cur := filepath.Clean(dir); filepath.IsAbs(cur); cur = filepath.Dir(cur) {
		p := filepath.Join(cur, ".git")
		if info, err := os.Lstat(p); err == nil && (info.IsDir() || info.Mode().IsRegular()) {
			return cur, p
		}
		if cur == filepath.Dir(cur) {
			break
		}
	}
	return "", ""
}

// linkedWorktreeGitdir is the "gitdir:" a linked worktree's .git file names, ""
// for a folder whose .git is a folder (the main work tree) or unreadable.
func linkedWorktreeGitdir(dotgit string) string {
	gitdir, ok := strings.CutPrefix(strings.TrimSpace(readSmallFile(dotgit)), "gitdir:")
	if !ok {
		return ""
	}
	return strings.TrimSpace(gitdir)
}

// linkedWorktreeBranch is the branch of the linked worktree dir is in, "" when
// dir is in a main work tree or not in a repository.
func linkedWorktreeBranch(dir string) string {
	top, dotgit := workTreeTop(dir)
	if top == "" || linkedWorktreeGitdir(dotgit) == "" {
		return ""
	}
	return WorktreeBranch(top)
}

// linkedWorktreeRepo is the main repository's folder when dir is in a linked
// worktree of it (<repo>/.git/worktrees/<name>), "" otherwise. It lets a session
// in another worktree of the owner's repo belong to that repo's project.
func linkedWorktreeRepo(dir string) string {
	top, dotgit := workTreeTop(dir)
	if top == "" {
		return ""
	}
	gitdir := linkedWorktreeGitdir(dotgit)
	if gitdir == "" {
		return ""
	}
	if !filepath.IsAbs(gitdir) {
		gitdir = filepath.Join(top, gitdir)
	}
	gitdir = filepath.Clean(gitdir)
	wts := filepath.Dir(gitdir)
	if filepath.Base(wts) != "worktrees" || filepath.Base(filepath.Dir(wts)) != ".git" {
		return ""
	}
	return filepath.Dir(filepath.Dir(wts))
}

// ---- checks before an outside agent is forked or stopped ----

// outsideFresh re-reads the card of the process an outside node recorded and
// says whether it may be forked now: the very process (same pid and start time),
// still alive, one conversation per card, and idle. The card it returns holds
// the conversation id and folder to fork. why is a one-line refusal.
func (m *State) outsideFresh(n *tree.Node) (card claudecode.Card, why string) {
	dir, ps := m.cardOps()
	if ps == nil {
		ps = claudecode.PSStart
	}
	if n == nil || !n.Outside || n.Process.ClaudePID <= 1 || n.Process.ClaudeStart == "" {
		return card, "Arbor has no record of which process that session is"
	}
	return outsideFreshAt(dir, ps, n.Process.ClaudePID, n.Process.ClaudeStart)
}

// outsideBusy is outsideFresh's answer for a session that is only busy.
const outsideBusy = "That session is busy right now; branch it when it is idle"

// outsideFreshAt is outsideFresh for the process pid started at start, with
// the card folder and the process start reader given (the poll's goroutine
// asks it too).
func outsideFreshAt(dir string, ps claudecode.ProcStartFunc, pid int, start string) (card claudecode.Card, why string) {
	card, err := claudecode.ReadCard(dir, pid)
	switch {
	case dir == "" || err != nil:
		return card, "Arbor can't read that session's card any more, so it can't tell whether it is idle"
	case !card.IsLive(ps) || card.ProcStart != start:
		return card, "That session has ended or been replaced: its process is not the one Arbor adopted"
	}
	if liveCardFor(dir, card.SessionID, card.PID, ps) != 0 {
		return card, "Two running sessions are in that conversation; end one of them first"
	}
	if run, parked := parkedProcess(dir, card.ParkedJob, ps); !card.Idle() || parked && !run.Idle() {
		return card, outsideBusy
	}
	return card, ""
}

// liveCardFor is the pid of a live session other than except that is in the
// conversation sid, 0 when there is none. except 0 means "any".
func liveCardFor(dir, sid string, except int, ps claudecode.ProcStartFunc) int {
	if dir == "" || sid == "" {
		return 0
	}
	for _, c := range claudecode.ReadCards(dir) {
		if c.PID != except && c.SessionID == sid && c.IsLive(ps) {
			return c.PID
		}
	}
	return 0
}

// ConversationRunning says whether a live Claude session is in the conversation
// sid right now (its pid, or 0). A resume of it would be a second process
// writing one transcript, so a resume refuses.
func (m *State) conversationRunning(sid string) int {
	dir, ps := m.cardOps()
	if ps == nil {
		ps = claudecode.PSStart
	}
	if pid := liveCardFor(dir, sid, 0, ps); pid != 0 {
		return pid
	}
	if home := m.host.UserHome(); home != "" && !m.agents.outside.set {
		if other := filepath.Join(home, ".claude", "sessions"); filepath.Clean(other) != filepath.Clean(dir) {
			return liveCardFor(other, sid, 0, ps)
		}
	}
	return 0
}

// OutsideStopRefusal is why w must not ask to stop this adopted agent now, or ""
// when it may: it must be the live process Arbor recorded, alone in its
// conversation (the busy state is only a note in the question, not a refusal).
func (m *State) OutsideStopRefusal(n *tree.Node) string {
	if n == nil || !n.Outside {
		return ""
	}
	if _, why := m.outsideFresh(n); why != "" && why != outsideBusy {
		return why
	}
	return ""
}

// OutsideForkRefusal is why a branch (b) of this node must not
// happen now, or "" when it may (always "" for an agent Arbor started).
func (m *State) OutsideForkRefusal(n *tree.Node) string {
	if n == nil || !n.Outside {
		return ""
	}
	_, why := m.outsideFresh(n)
	return why
}

// OutsideStop stops an adopted session: SIGTERM to the Claude process, after
// checking again that pid is still the process the node recorded and that a
// card for it names the conversation the node follows. Never the pane (that is
// the owner's shell) and never a stronger signal. It may block briefly.
func (m *State) OutsideStop(ctx context.Context, pid int, start string) error {
	dir, ps := m.cardOps()
	if ps == nil {
		ps = claudecode.PSStart
	}
	card, err := claudecode.ReadCard(dir, pid)
	if dir == "" || err != nil || card.ProcStart != start {
		return claudecode.ErrNotSameProcess // no card of that process: it is not a Claude Arbor adopted
	}
	if liveCardFor(dir, card.SessionID, pid, ps) != 0 {
		return errors.New("two running sessions are in that conversation; end one of them first")
	}
	if !claudecode.SameProcess(pid, start, ps) {
		return claudecode.ErrNotSameProcess
	}
	if err := (parking{m}).End(ctx, pid); err != nil {
		return err
	}
	if err := claudecode.Terminate(pid, start, ps, m.agents.outside.signal); err != nil {
		return err
	}
	// Claude Code ends cleanly on SIGTERM, but not instantly. Only a process
	// that is gone counts as stopped, so the node never says "stopped" while
	// the session is still running.
	wait := m.agents.outside.wait
	if wait == 0 {
		wait = 8 * time.Second
	}
	deadline := time.Now().Add(wait)
	for claudecode.SameProcess(pid, start, ps) {
		if time.Now().After(deadline) || ctx.Err() != nil {
			return errors.New("it was asked to stop but is still running; it was not touched again")
		}
		time.Sleep(100 * time.Millisecond)
	}
	return nil
}
