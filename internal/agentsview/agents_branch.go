package agentsview

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/gitwork"
	"github.com/michaelnkr808/arbor/internal/modellist"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tokens"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// This file is "Agent branch (own worktree)" in the b menu,
// the "where" question of the c picker, and the worktree start
// the picker uses (startInWorktree).
//
// The idea in plain words: an agent branch is a second copy of an agent that
// works on a copy of the code. Arbor takes a snapshot of the parent's code
// (uncommitted edits included, the parent untouched), makes a separate folder
// and branch from that snapshot, and starts a new agent in it that remembers
// the parent's whole conversation. You say what the copy should do first. The
// order never changes: snapshot, then folder, then start; if a step fails the
// later ones do not run.
//
// Nothing here types into a trust dialog or an update screen: if one appears
// in the new pane, the start notice says so and Enter shows it.

// ---- what the git and tmux steps are, so tests can stand in for them ----

// gitOps is the part of gitwork a branch uses.
type gitOps interface {
	Snapshot(ctx context.Context, worktree, parentName string) (*gitwork.SnapshotResult, error)
	SnapshotRepo(ctx context.Context, repoDir, parentName string) (*gitwork.SnapshotResult, error)
	// RepoRoot is the top of the work tree a folder is in (a linked worktree's
	// own top), which an agent Arbor did not start may work below.
	RepoRoot(ctx context.Context, dir string) (string, error)
	UniqueSlug(ctx context.Context, repoDir, projectID, want string) (string, error)
	CreateWorktree(ctx context.Context, repoDir, projectID, slug, commit string) (worktree, branch string, err error)
	RemoveWorktree(ctx context.Context, repoDir, worktree string, why gitwork.RemoveReason) error
	DeleteUnstartedBranch(ctx context.Context, repoDir, branch, tip string) error
	// UntrackedSize is how many bytes of new files a snapshot would carry,
	// measured read-only with gitwork's hardening (before anything is written).
	UntrackedSize(ctx context.Context, dir string) (int64, error)
}

// rollback takes back a worktree and branch that were made for a start that
// failed. When something can't be taken back, the error says which branch is
// left, in plain words.
func rollback(ctx context.Context, g gitOps, repoDir, worktree, branch, tip string, cause error) error {
	var left []string
	if err := g.RemoveWorktree(ctx, repoDir, worktree, gitwork.RemoveDiscard); err != nil {
		left = append(left, "the folder "+worktree+" ("+err.Error()+")")
	}
	if err := g.DeleteUnstartedBranch(ctx, repoDir, branch, tip); err != nil {
		left = append(left, "the branch "+branch+" ("+err.Error()+")")
	}
	if len(left) == 0 {
		return cause
	}
	return fmt.Errorf("%w; left behind: %s", cause, strings.Join(left, " and "))
}

func rollbackUnlessStarted(ctx context.Context, g gitOps, repoDir, worktree, branch, tip string, cause error) error {
	if tmuxdesk.StartMayHaveRun(cause) {
		return &keptWorktree{err: cause, folder: worktree, branch: branch}
	}
	return rollback(ctx, g, repoDir, worktree, branch, tip, cause)
}

type keptWorktree struct {
	err            error
	folder, branch string
}

func (k *keptWorktree) Error() string { return k.err.Error() }

func (k *keptWorktree) Unwrap() error { return k.err }

func keptNote(err error) string {
	var k *keptWorktree
	if !errors.As(err, &k) {
		return ""
	}
	return ". Its new worktree folder " + k.folder + " and branch " + k.branch + " are kept"
}

// starter starts the tmux session and says which pane it made
// (tmuxdesk.Desk.StartRecorded), so the agent can later be told apart from
// another one that reuses its name.
type starter func(ctx context.Context, o tmuxdesk.StartOptions) (tmuxdesk.Started, error)

// SetBranchOps replaces the git and start steps (tests). Nil keeps a default.
func (m *State) SetBranchOps(g gitOps, s starter) {
	m.agents.gitOps, m.agents.startFn = g, s
}

func (m *State) branchGit() (gitOps, error) {
	if m.agents.gitOps != nil {
		return m.agents.gitOps, nil
	}
	g, err := gitwork.New(m.host.Workspace().Home())
	if err != nil {
		return nil, err
	}
	return g, nil
}

func startNamed(ctx context.Context, start starter, opts tmuxdesk.StartOptions) (tmuxdesk.Started, error) {
	k := programs.ByProgram(opts.Program)
	if !k.Learns(programs.ConversationNamed) || opts.Resume != "" || opts.SessionID != "" || opts.Fork != nil && k.MakesCopyWorktree() {
		return start(ctx, opts)
	}
	id, err := tmuxdesk.NewNamedSessionID(k)
	if err != nil {
		return tmuxdesk.Started{}, tmuxdesk.NothingStarted(err)
	}
	opts.SessionID = id
	st, err := start(ctx, opts)
	if err == nil && st.SessionID == "" {
		st.SessionID = id
	}
	return st, err
}

func (m *State) branchStart() starter {
	m.helperNotes = nil
	return m.notedNew(m.newStart())
}

func (m *State) newStart() starter {
	if m.agents.startFn != nil {
		return m.agents.startFn
	}
	return m.desk.StartRecorded
}

// StopStarted stops the tmux agent Arbor started and recorded (session name,
// pane id, pane pid), and nothing else (tmuxdesk.Desk.StopStarted). The fold of
// an agent branch calls it, only after its merge worked.
func (m *State) StopStarted(ctx context.Context, name, pane string, pid int) (tmuxdesk.StopOutcome, error) {
	if m.desk == nil {
		return 0, tmuxdesk.ErrNotInstalled
	}
	return m.desk.StopStarted(ctx, name, pane, pid)
}

func (m *State) QuitStarted(ctx context.Context, name, pane string, pid int, q programs.Quit) (tmuxdesk.StopOutcome, tmuxdesk.QuitTry, error) {
	if m.desk == nil {
		return 0, tmuxdesk.QuitTry{}, tmuxdesk.ErrNotInstalled
	}
	return m.desk.QuitStarted(ctx, name, pane, pid, q)
}

func (m *State) FindAgent(ctx context.Context, name, pane string, k programs.Kind) (tmuxdesk.FoundAgent, string, error) {
	if m.desk == nil {
		return tmuxdesk.FoundAgent{}, "", tmuxdesk.ErrNotInstalled
	}
	return m.desk.FindAgent(ctx, name, pane, k)
}

func (m *State) EndFound(ctx context.Context, name, pane string, found tmuxdesk.FoundAgent, k programs.Kind) (tmuxdesk.QuitTry, error) {
	if m.desk == nil {
		return tmuxdesk.QuitTry{}, tmuxdesk.ErrNotInstalled
	}
	return m.desk.EndFound(ctx, name, pane, found, k)
}

func (m *State) QuitBlocked(ctx context.Context, name, pane string, pid int, q programs.Quit) string {
	if m.desk == nil {
		return tmuxdesk.ErrNotInstalled.Error()
	}
	return m.desk.QuitBlocked(ctx, name, pane, pid, q)
}

// PanesIn lists the tmux panes whose current folder is dir or inside it,
// except one (tmuxdesk.Desk.PanesIn). A fold keeps a worktree something is
// still working in.
func (m *State) PanesIn(ctx context.Context, dir, except string) ([]string, error) {
	if m.desk == nil {
		return nil, tmuxdesk.ErrNotInstalled
	}
	return m.desk.PanesIn(ctx, dir, except)
}

// ---- the plan of a branch ----

// branchPlan is what a branch in progress knows, kept between the questions.
type branchPlan struct {
	ParentID   string // the parent's tree node id
	ParentKey  string // its row key
	ParentName string
	Runtime    string // tree.RuntimeClaude or tree.RuntimeCodex
	ForkID     string // the parent's session or thread id
	Dir        string // the folder the parent works in
	Model      string // Claude only: the model the parent used, "" when unknown
	Role       string
	ModelFrom  string
	Effort     string
	ParentPane string
	still      func() string
	BaseHint   string // the parent's own base branch when it is a worktree agent
	Project    workspace.Project
	RepoDir    string // the project folder
	// Outside is set when the parent is an agent Arbor did not start: it is
	// checked again (live, same process, idle) at Enter and before the start,
	// and the code to snapshot is the root of the work tree it works in.
	Outside bool
	Instr   string
	// BigOK is true once the user has seen the large-untracked-files warning
	// and pressed Enter again.
	BigOK bool
	Snap  *gitwork.SnapshotResult
	Base  string

	recorded, recordedFrom string
	shown                  shownModel
}

// BranchSource is what an agent branch can fork from.
type BranchSource struct {
	Runtime string
	Fork    string // session or thread id, "" when none was found
	Dir     string // the folder the agent works in
	Model   string
	// Transcript is the path of a Claude agent's session file, "" when unknown.
	Transcript string
	Pane       string
	Why        string
}

var modelRe = regexp.MustCompile(`"model"\s*:\s*"([A-Za-z0-9][A-Za-z0-9._-]*)"`)

// transcriptModel is the last model named near the end of a Claude transcript.
func transcriptModel(path string) string {
	name, _ := transcriptModelAt(path)
	return name
}

func transcriptTail(path string) [][]byte {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil
	}
	start := max(0, info.Size()-128<<10)
	buf := make([]byte, info.Size()-start)
	if _, err := f.ReadAt(buf, start); err != nil && len(buf) == 0 {
		return nil
	}
	lines := bytes.Split(buf, []byte("\n"))
	if start > 0 && len(lines) > 0 {
		lines = lines[1:]
	}
	return lines
}

const (
	localOutput   = "<local-command-stdout>"
	localPrefix   = "<local-command-"
	localCommand  = "<command-name>"
	setModelWords = localOutput + "Set model to "
)

var (
	screenColour = regexp.MustCompile("\x1b\\[[0-9;]*m")
	setModelID   = regexp.MustCompile(`^[^(]*\((claude-[^()\s]+)\)$`)
)

func saidModelName(text string) string {
	rest, ok := strings.CutPrefix(screenColour.ReplaceAllString(text, ""), setModelWords)
	if !ok {
		return ""
	}
	if ticked, found := strings.CutPrefix(rest, "`"); found {
		name, _, closed := strings.Cut(ticked, "`")
		if !closed {
			return ""
		}
		return common.CleanLine(name, 60)
	}
	for _, end := range []string{"</local-command-stdout>", "\n", " and saved", " for this ", " · "} {
		rest, _, _ = strings.Cut(rest, end)
	}
	if id := setModelID.FindStringSubmatch(rest); id != nil {
		rest = id[1]
	}
	return common.CleanLine(rest, 60)
}

func transcriptSetModel(path string) setModel { return lastSetModel(transcriptTail(path)) }

func lastSetModel(lines [][]byte) setModel {
	for i := len(lines) - 1; i >= 0; i-- {
		if !bytes.Contains(lines[i], []byte("Set model to ")) {
			continue
		}
		var l spokenLine
		if json.Unmarshal(lines[i], &l) != nil || l.IsSidechain || l.AgentID != "" {
			continue
		}
		raw := l.Message.Content
		if l.Type == "system" && l.Subtype == "local_command" {
			raw = l.Content
		} else if l.Type != "user" {
			continue
		}
		var text string
		if json.Unmarshal(raw, &text) != nil {
			continue
		}
		at, err := time.Parse(time.RFC3339Nano, l.Timestamp)
		if name := saidModelName(text); name != "" && err == nil {
			return setModel{name: name, at: at}
		}
	}
	return setModel{}
}

type spokenLine struct {
	Type        string          `json:"type"`
	Subtype     string          `json:"subtype"`
	Timestamp   string          `json:"timestamp"`
	IsSidechain bool            `json:"isSidechain"`
	AgentID     string          `json:"agentId"`
	Content     json.RawMessage `json:"content"`
	Message     struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

type modelAnswer struct {
	name      string
	at, asked time.Time
}

func (a modelAnswer) began() time.Time {
	if a.asked.IsZero() {
		return a.at
	}
	return a.asked
}

func transcriptModelAt(path string) (string, time.Time) {
	a := lastModelAnswer(transcriptTail(path))
	return a.name, a.at
}

func lastModelAnswer(lines [][]byte) modelAnswer {
	for i := len(lines) - 1; i >= 0; i-- {
		name, at := lineModelAt(lines[i])
		if name == "" {
			continue
		}
		a := modelAnswer{name: name, at: at}
		for j := i - 1; j >= 0 && a.asked.IsZero(); j-- {
			a.asked = askedAt(lines[j])
		}
		return a
	}
	return modelAnswer{}
}

func askedAt(line []byte) time.Time {
	if !bytes.Contains(line, []byte("user")) {
		return time.Time{}
	}
	var l spokenLine
	if json.Unmarshal(line, &l) != nil || l.Type != "user" || l.IsSidechain || l.AgentID != "" {
		return time.Time{}
	}
	var text string
	if json.Unmarshal(l.Message.Content, &text) == nil && (strings.HasPrefix(text, localPrefix) || strings.HasPrefix(text, localCommand)) {
		return time.Time{}
	}
	at, _ := time.Parse(time.RFC3339Nano, l.Timestamp)
	return at
}

type modelLine struct {
	Type        string `json:"type"`
	Timestamp   string `json:"timestamp"`
	IsSidechain bool   `json:"isSidechain"`
	AgentID     string `json:"agentId"`
	Message     struct {
		Model string `json:"model"`
	} `json:"message"`
	Payload struct {
		Type     string `json:"type"`
		Model    string `json:"model"`
		Settings struct {
			Model string `json:"model"`
		} `json:"thread_settings"`
	} `json:"payload"`
}

func lineModelAt(line []byte) (string, time.Time) {
	if !modelRe.Match(line) {
		return "", time.Time{}
	}
	var l modelLine
	if json.Unmarshal(line, &l) != nil {
		return "", time.Time{}
	}
	name := ""
	switch {
	case l.Type == "assistant" && !l.IsSidechain && l.AgentID == "":
		name = l.Message.Model
	case l.Type == "turn_context":
		name = l.Payload.Model
	case l.Type == "event_msg" && l.Payload.Type == "thread_settings_applied":
		name = l.Payload.Settings.Model
	}
	if !modelRe.MatchString(`"model":"`+name+`"`) || name == "synthetic" {
		return "", time.Time{}
	}
	at, _ := time.Parse(time.RFC3339Nano, l.Timestamp)
	return name, at
}

// BranchSource finds what to fork for the agent with the row key.
func (m *State) BranchSource(key string) BranchSource {
	home := m.host.UserHome()
	switch {
	case programs.IsClaudeKey(key):
		s := m.sessionByID(programs.ClaudeKeyIDOf(key))
		if s == nil || s.SessionID == "" {
			return BranchSource{Runtime: tree.RuntimeClaude}
		}
		out := BranchSource{Runtime: tree.RuntimeClaude, Fork: s.SessionID, Dir: s.Cwd}
		if dir := claudeSessionDir(home, s.Cwd); dir != "" {
			path := filepath.Join(dir, s.SessionID+".jsonl")
			if !modellist.SaysDefault(m.agents.ModelsSaid[key]) {
				out.Model = firstText(m.switchedModel(key), transcriptModel(path))
			}
			out.Transcript = path
		}
		return out
	case programs.IsCodexKey(key):
		name := programs.CodexKeyIDOf(key)
		for _, p := range m.agents.CodexPanes {
			if p.Name == name {
				id, _ := m.codexOwnThread(p)
				out := BranchSource{Runtime: tree.RuntimeCodex, Fork: id, Dir: p.Path}
				if id == "" {
					out.Why = codexUnknownWhy(m.codexRecords()[name], p)
				}
				return out
			}
		}
	}
	if k, name, ok := programs.OfKey(key); ok && k.Learns(programs.ConversationNamed) {
		for _, p := range m.panesOf(k) {
			if p.Name == name {
				return BranchSource{Runtime: k.Runtime, Dir: p.Path, Pane: p.PaneID}
			}
		}
	}
	return BranchSource{}
}

// BranchHint is the cost note of the branch question: forking replays the
// parent's whole conversation, so a big one is slow and costs tokens. The size
// is the real one, read from the parent's own session file (internal/tokens).
// When it is not known there is no note at all, never a guess.
func (m *State) BranchHint(key string) string {
	fig, ok := m.agents.Tokens[key]
	if !ok || fig.Tokens <= 0 {
		return ""
	}
	if pct, ok := fig.Percent(); ok {
		return fmt.Sprintf("Its context is about %d%% full, and the branch replays all of it.", pct)
	}
	return "Its context is about " + tokens.Count(fig.Tokens) + " tokens, and the branch replays all of it."
}

// nodeKey is the row key of an agent node (see agentops.agentKey).
func nodeKey(n *tree.Node) string { return tracking.RecordKey(n) }

// ---- the questions of an agent branch ----

// BeginAgentBranch is "Agent branch (own worktree)" on an agent node of
// project (the agent's own, open or not): check it can be done, then ask what
// the new agent should do first. The new agent is made in that project's
// folder and filed there.
func (m *State) BeginAgentBranch(project workspace.Project, parent *tree.Node) tea.Cmd {
	key := nodeKey(parent)
	switch {
	case parent.Type != tree.NodeAgent || key == "":
		m.host.SetNotice("Only an agent can be branched, and Arbor can't tell which agent that is yet")
		return nil
	case project.IsPersonal():
		m.host.SetNotice("Personal has no folder, so a branch can't be made there")
		return nil
	case !programs.ByRuntime(parent.AgentRuntime).Allows(programs.Branch):
		m.host.SetNotice(programs.ByRuntime(parent.AgentRuntime).Rule(programs.Branch).Reason)
		return nil
	}
	src := m.BranchSource(key)
	role, from, effort := "", "", ""
	if k := programs.ByRuntime(parent.AgentRuntime); k.Learns(programs.ConversationNamed) && src.Dir != "" {
		src.Model, role, from = parent.AgentModel, parent.AgentRole, parent.ModelFrom
		if slices.Contains(k.Launch().Efforts, parent.AgentEffort) {
			effort = parent.AgentEffort
		}
		if !tmuxdesk.NamedSessionID(k, parent.ResumeID) {
			m.host.SetNotice(tracking.NamedUnknown(parent))
			return nil
		}
		if why := m.branchBusy(key); why != "" {
			m.host.SetNotice(why)
			return nil
		}
		id, why, _ := m.sessionToCopy(project.ID, parent, "")
		if why != "" {
			m.host.SetNotice("Not branched: " + why)
			return nil
		}
		src.Fork = id
	}
	if why := m.tmuxRefusalFor(programOf(src.Runtime)); why != "" {
		m.host.SetNotice(why)
		return nil
	}
	if parent.Outside { // an agent Arbor did not start: only while live and idle, and the card names what to fork
		card, why := m.outsideFresh(parent)
		if why != "" {
			m.host.SetNotice(why)
			return nil
		}
		src.Fork, src.Dir = card.SessionID, card.Cwd
	}
	if src.Fork == "" || src.Dir == "" {
		m.host.SetNotice(firstText(src.Why, "Arbor can't find that agent's conversation yet, so it can't be branched"))
		return nil
	}
	plan := &branchPlan{
		ParentID: parent.ID, ParentKey: key, ParentName: common.CleanLine(firstText(parent.ClaudeName, parent.Title), 60),
		Runtime: src.Runtime, ForkID: src.Fork, Dir: src.Dir, Model: src.Model, Role: role, ModelFrom: from, Effort: effort, ParentPane: src.Pane, BaseHint: parent.BaseBranch,
		recorded: parent.AgentModel, recordedFrom: parent.ModelFrom, shown: shownOf(parent),
		Project: project, RepoDir: project.Path, Outside: parent.Outside,
	}
	cmd := m.host.OpenClaudePrompt(StageBranchInstruction, "")
	m.agents.Prompt.branch = plan
	m.agents.Prompt.Header = m.branchHeader(plan, parent, src)
	return cmd
}

// branchHeader says in full what Enter will do, so there is no second question:
// the snapshot is taken at Enter and the new agent starts at
// once. The parent's real context size follows when it is known.
func (m *State) branchHeader(plan *branchPlan, parent *tree.Node, src BranchSource) string {
	from := "its folder " + common.DisplayPath(src.Dir, m.host.UserHome())
	if parent.WorktreeBranch != "" {
		from = common.CleanLine(parent.WorktreeBranch, 40)
	}
	h := fmt.Sprintf("Branch %s into a new worktree from %s; uncommitted work is included. Enter starts, Esc cancels.",
		common.CleanLine(plan.ParentName, 24), from)
	if hint := m.BranchHint(plan.ParentKey); hint != "" {
		h += "\n\n" + hint
	}
	return h
}

func programOf(runtime string) string { return programs.ByRuntime(runtime).Program }

type promptFiles struct {
	path           string
	new, newSource bool
}

func (m *State) newPromptFiles(projectID, name string) promptFiles {
	ws := m.host.Workspace()
	if ws == nil || projectID == "" {
		return promptFiles{}
	}
	path := ws.BriefPromptPath(projectID, name)
	_, err := os.Lstat(path)
	_, serr := os.Lstat(workspace.PromptSourceOf(path))
	return promptFiles{path: path, new: errors.Is(err, os.ErrNotExist), newSource: errors.Is(serr, os.ErrNotExist)}
}

func (p promptFiles) drop(used string) {
	if p.path == "" || used != p.path {
		return
	}
	if p.new {
		_ = os.Remove(p.path)
	}
	if p.newSource {
		_ = os.Remove(workspace.PromptSourceOf(p.path))
	}
}

func (m *State) branchBusy(key string) string {
	k, name, ok := programs.OfKey(key)
	if !ok {
		return ""
	}
	for _, p := range m.panesOf(k) {
		if p.Name != name {
			continue
		}
		switch working, waits := tmuxdesk.CopyWaits(p.NotIdle); {
		case !waits:
			return ""
		case working:
			return k.Name + " is working right now, so the agent is not branched; branch it once it is idle"
		}
		return "The agent is not branched while it is not idle at its box (" + p.NotIdle + "); branch it once it is idle"
	}
	return "Arbor can't find that agent's conversation yet, so it can't be branched"
}

// branchSnapshotMsg is the snapshot step finished.
type branchSnapshotMsg struct {
	Plan *branchPlan
	Err  error
}

// bigUntrackedBytes is the size of new, unignored files above which a branch
// asks a second Enter (the same 50 MB as gitwork's warning).
const bigUntrackedBytes = gitwork.LargeUntracked

// branchSizeMsg is the size check of a branch finished.
type branchSizeMsg struct {
	Plan  *branchPlan
	Bytes int64
	Err   error
}

// AcceptBranchInstruction takes the instruction. Nothing is written yet: it
// first measures the new, unignored files the snapshot would carry. Normally
// that is small and the snapshot follows at once; when it is over 50 MB the
// question stays open with the warning in its header and a second Enter (or
// Esc) decides. The snapshot, the folder and the start come after.
func (m *State) AcceptBranchInstruction(text string) tea.Cmd {
	plan := m.agents.Prompt.branch
	if plan == nil {
		m.host.CloseClaudePrompt()
		return nil
	}
	// Everything that can be refused is checked before the snapshot, so a
	// branch that can't start never leaves anything behind. A bad instruction
	// keeps the question open so it can be fixed.
	instr, err := plan.instruction(text)
	if err != nil {
		m.host.SetNotice("Branch not started: " + err.Error())
		return nil
	}
	if why := m.tmuxRefusalFor(programOf(plan.Runtime)); why != "" {
		m.host.CloseClaudePrompt()
		m.host.SetNotice("Branch not started: " + why)
		return nil
	}
	if why := m.recheckParent(plan); why != "" {
		m.host.CloseClaudePrompt()
		m.host.SetNotice("Branch not started: " + why)
		return nil
	}
	plan.Instr = instr
	if plan.BigOK { // the warning was shown and Enter was pressed again
		return m.beginSnapshot(plan)
	}
	g, err := m.branchGit()
	if err != nil {
		m.host.CloseClaudePrompt()
		m.host.SetNotice("Branch not started: " + err.Error())
		return nil
	}
	ctx, dir := m.agents.Ctx, plan.Dir
	m.host.SetNotice("Checking " + plan.ParentName + "'s new files...")
	return func() tea.Msg {
		cctx, cancel := context.WithTimeout(ctx, time.Minute)
		defer cancel()
		n, err := g.UntrackedSize(cctx, dir) // gitwork's hardened, read-only git
		return branchSizeMsg{Plan: plan, Bytes: n, Err: err}
	}
}

// recheckParent is made again at each step a branch takes. An agent Arbor did
// not start must still be the live process Arbor adopted and idle, and the
// conversation to fork is the one its card names now (it changes on /clear).
// An agent whose session Arbor names must still show the session b found. It
// returns a one-line refusal, "" when the branch may go on.
func (m *State) recheckParent(plan *branchPlan) string {
	named := programs.ByRuntime(plan.Runtime).Learns(programs.ConversationNamed)
	if !plan.Outside && !named {
		return ""
	}
	t := m.treeOf(plan.Project.ID)
	if t == nil {
		return "Arbor can't read the records of " + common.CleanLine(plan.Project.Name, 30) + " now"
	}
	if named {
		parent := t.Get(plan.ParentID)
		if parent == nil {
			return "Arbor no longer has the record of the agent it branches from"
		}
		_, why, still := m.sessionToCopy(plan.Project.ID, parent, plan.ForkID)
		plan.still = still
		return why
	}
	card, why := m.outsideFresh(t.Get(plan.ParentID))
	if why != "" {
		return why
	}
	plan.ForkID = card.SessionID
	return ""
}

// instruction is what the new agent is told first: the typed instruction.
func (p *branchPlan) instruction(text string) (string, error) {
	if k := programs.ByRuntime(p.Runtime); k.MakesCopyWorktree() {
		return tmuxdesk.CheckTypedInstruction(k.Program, text)
	}
	return tmuxdesk.CheckInstruction(text)
}

// BranchProject is the id of the project the open branch question is about
// (its parent agent's), "" when no branch question is open.
func (m *State) BranchProject() string {
	if p := m.agents.Prompt.branch; p != nil {
		return p.Project.ID
	}
	return ""
}

// handleBranchSize goes on to the snapshot, or shows the large-files warning
// and waits for a second Enter. A size that can't be read goes on: the
// snapshot itself refuses what must be refused.
func (m *State) handleBranchSize(msg branchSizeMsg) tea.Cmd {
	p := &m.agents.Prompt
	if p.branch != msg.Plan { // the question was closed (ClosePrompt forgets the plan)
		return nil // cancelled meanwhile
	}
	if msg.Err == nil && msg.Bytes > bigUntrackedBytes {
		msg.Plan.BigOK = true
		warn := fmt.Sprintf("Warning: the new, untracked files add up to about %d MB, and the branch would carry them. Enter again starts anyway, Esc cancels.", msg.Bytes>>20)
		p.Header += "\n\n" + warn
		m.host.SetNotice(warn)
		return nil
	}
	return m.beginSnapshot(msg.Plan)
}

// beginSnapshot closes the question and takes the snapshot (a command: it
// reads the whole checkout).
func (m *State) beginSnapshot(plan *branchPlan) tea.Cmd {
	m.host.CloseClaudePrompt()
	g, err := m.branchGit()
	if err != nil {
		m.host.SetNotice("Branch not started: " + err.Error())
		return nil
	}
	ctx, home := m.agents.Ctx, m.worktreesRoot()
	m.host.SetNotice("Taking a snapshot of " + plan.ParentName + "...")
	return func() tea.Msg {
		cctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		var err error
		root := plan.Dir
		switch {
		case inside(home, plan.Dir):
			plan.Snap, err = g.Snapshot(cctx, plan.Dir, plan.ParentName)
		case plan.Outside:
			// It may work in a subfolder or in a linked worktree of the repo: the
			// snapshot is of that work tree's root, and the branch it starts from
			// is that worktree's own.
			if root, err = g.RepoRoot(cctx, plan.Dir); err == nil {
				plan.Snap, err = g.SnapshotRepo(cctx, root, plan.ParentName)
			}
		default:
			plan.Snap, err = g.SnapshotRepo(cctx, plan.Dir, plan.ParentName)
		}
		if err == nil {
			plan.Base = plan.BaseHint
			if plan.Outside && !inside(home, plan.Dir) {
				plan.Base, err = claudecode.CurrentBranch(cctx, root)
			} else if plan.Base == "" {
				plan.Base, err = claudecode.CurrentBranch(cctx, plan.RepoDir)
			}
		}
		return branchSnapshotMsg{Plan: plan, Err: err}
	}
}

func (m *State) worktreesRoot() string {
	return filepath.Join(m.host.Workspace().Home(), "worktrees")
}

// inside reports whether dir is under root (symlinks resolved where possible).
func inside(root, dir string) bool {
	if root == "" || dir == "" {
		return false
	}
	norm := func(p string) string {
		if r, err := filepath.EvalSymlinks(p); err == nil {
			return r
		}
		return filepath.Clean(p)
	}
	rel, err := filepath.Rel(norm(root), norm(dir))
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// handleBranchSnapshot starts the branch from the snapshot, or says why
// nothing was started. There is no second question: the header of the
// instruction question already said what Enter does.
func (m *State) handleBranchSnapshot(msg branchSnapshotMsg) tea.Cmd {
	if msg.Err != nil {
		m.host.SetNotice("Branch not started: " + common.CleanLine(msg.Err.Error(), 160))
		return nil
	}
	if why := m.recheckParent(msg.Plan); why != "" { // right before the start: still the same live, idle process
		m.host.SetNotice("Branch not started: " + why + " (the snapshot is only objects, nothing was left behind)")
		return nil
	}
	return m.startBranch(msg.Plan)
}

// openQuestion shows a y/n style question in the prompt line.
func (m *State) openQuestion(stage PromptStage, question string) {
	p := &m.agents.Prompt
	p.Stage, p.Question = stage, question
	p.Input.Blur()
}

// AnswerQuestion takes the key that answers any question that has no text box
// (the where choice).
func (m *State) AnswerQuestion(key string) tea.Cmd {
	switch m.agents.Prompt.Stage {
	case StageWhere:
		return m.answerWhere(key)
	case StageLeadSwap:
		return m.answerLeadSwap(key)
	case StageNone, StageAgentName, StageNewAgentName, StageBranchInstruction:
		return nil // these have a text box
	}
	return nil
}

// startBranch is the folder and start steps, in a command: slug, worktree,
// then the tmux session. A failing step stops the rest; a worktree made for a
// start that failed is removed again.
func (m *State) startBranch(plan *branchPlan) tea.Cmd {
	if why := m.tmuxRefusalFor(programOf(plan.Runtime)); why != "" {
		m.host.SetNotice(why)
		return nil
	}
	if plan.ParentPane != "" {
		if why := m.branchBusy(plan.ParentKey); why != "" {
			m.host.SetNotice(why)
			return nil
		}
	}
	g, err := m.branchGit()
	if err != nil {
		m.host.SetNotice("Branch not started: " + err.Error())
		return nil
	}
	k := programs.ByRuntime(plan.Runtime)
	start, ctx, timeout := m.branchStart(), m.agents.Ctx, m.host.StartTimeout()
	identify, free := m.Identifier(), m.nameFreer()
	taken := m.takenAs(tracking.NameHolder{})
	var known map[string]bool
	var mg madeGit
	if k.MakesCopyWorktree() {
		if mg, err = madeGitOf(g, k); err != nil {
			m.host.SetNotice("Branch not started: " + err.Error())
			return nil
		}
		known = m.knownSessions()
	}
	m.agents.StartingAgent = true
	m.host.SetNotice("Starting the branch...")
	if mg != nil {
		timeout += copyWait
	}
	return func() tea.Msg {
		cctx, cancel := context.WithTimeout(ctx, timeout+time.Minute)
		defer cancel()
		msg := AgentStartedMsg{ProjectID: plan.Project.ID}
		want := wordSlug(plan.slugText(), 30)
		var slug, branch string
		var err error
		wt, fork := plan.Dir, &tmuxdesk.ForkOptions{From: plan.ForkID, Pane: plan.ParentPane, Still: plan.still}
		if mg != nil {
			slug, err = mg.UniqueMadeSlug(cctx, plan.RepoDir, plan.Project.ID, want, k)
			fork.Worktree, fork.Ref = slug, plan.Snap.Commit
		} else if slug, err = g.UniqueSlug(cctx, plan.RepoDir, plan.Project.ID, want); err == nil {
			wt, branch, err = g.CreateWorktree(cctx, plan.RepoDir, plan.Project.ID, slug, plan.Snap.Commit)
			fork.Instruction = plan.Instr
		}
		if err != nil {
			msg.Err = err
			return msg
		}
		asked := tmuxdesk.SanitizeName(slug) // the name asked for, before a record's hold may change it (tree.Node.AskedName)
		opts := tmuxdesk.StartOptions{
			Program: programOf(plan.Runtime), Name: free(asked, false), Asked: asked, Dir: wt, Model: plan.Model, Effort: plan.Effort, Taken: taken,
			ProjectID: plan.Project.ID, // its session's tag, as startInWorktree gives it
			Fork:      fork,
			// The forked conversation would carry its parent's name ("q2" twice
			// in the list, in :restart and in the log): it is named after its
			// own tmux session, as every start again is (nameAsAgent).
			NameAsSession: true,
		}
		if opts.Name != asked {
			opts.SeriesOf = asked
		}
		if programs.ByRuntime(plan.Runtime).IsCodex() {
			opts.Model = plan.recorded
			m.modelNow(cctx, &opts, "", plan.recordedFrom, plan.shown)
			if opts.Model != plan.recorded || !plan.shown.changedFrom(plan.recorded) {
				fork.Runs = opts.Model
			}
			opts.Model = ""
		}
		m.openCodeIdentityBack(&opts, plan.Role, plan.ModelFrom)
		made := m.newPromptFiles(plan.Project.ID, opts.Name)
		briefedOpts, _ := m.briefed(opts, plan.Project.ID)
		note := AgentStartedMsg{ProjectID: plan.Project.ID, Requested: asked, Runtime: plan.Runtime, Model: opts.Model}
		if programs.ByRuntime(plan.Runtime).Learns(programs.ConversationNamed) {
			note = note.withRole(plan.Role, opts)
			note.ModelFrom = plan.ModelFrom
		}
		var copied madeCopy
		noted := &newStart{}
		if mg != nil {
			start = m.notedNew(m.provenCopy(m.newStart(), mg, plan, slug, known, &copied))
			noted.first, note.CopyAsked = NewFirstMessage(plan.Instr), slug
		} else {
			note.Wt = &WorktreeMade{Path: wt, Branch: branch, Base: plan.Base, ForkPoint: plan.Snap.Commit, ParentNodeID: plan.ParentID, Kind: tree.BranchAgent, Title: plan.title()}
		}
		noted.msg = note
		st, err := startNamed(withNewStart(cctx, noted), start, briefedOpts)
		if err != nil {
			if tmuxdesk.StartedNothing(err) {
				made.drop(briefedOpts.PromptFile)
			}
			if mg != nil {
				msg.Err, msg.Requested, msg.Runtime = err, asked, plan.Runtime
				return msg
			}
			msg.Err, msg.Requested = rollbackUnlessStarted(cctx, g, plan.RepoDir, wt, branch, plan.Snap.Commit, err), asked
			return msg
		}
		msg.Name, msg.Requested, msg.Runtime, msg.Model, msg.Conv = st.Name, asked, plan.Runtime, opts.Model, st.SessionID
		if programs.ByRuntime(plan.Runtime).Learns(programs.ConversationNamed) {
			msg = msg.withRole(plan.Role, opts)
			msg.ModelFrom = plan.ModelFrom
		}
		msg.Snapshot, msg.SnapWarn = plan.Snap.At.Format("15:04:05"), strings.Join(plan.Snap.Warnings, "; ")
		if mg != nil {
			wt, branch = copied.path, copied.branch
			msg.first, msg.FirstMessage = noted.first, plan.Instr
			msg.first.to = workspace.HeldMessage{Project: plan.Project.ID, Agent: st.Name, Program: k.Program, Pane: st.Pane, PID: st.PID}
			if msg.SnapWarn != "" {
				msg.PickNote, msg.SnapWarn = "Warning: "+msg.SnapWarn+".", ""
			}
		}
		msg.Wt = &WorktreeMade{
			Path: wt, Branch: branch, Base: plan.Base, ForkPoint: plan.Snap.Commit,
			ParentNodeID: plan.ParentID, Kind: tree.BranchAgent,
			Title: plan.title(),
			Pane:  st.Pane, PID: st.PID,
		}
		msg.Wt.Start, msg.Wt.Server = identify(cctx, st.PID)
		return msg
	}
}

// wordSlug makes a folder and branch name from text, at most limit characters,
// cut after a whole word: "add a file child.txt containing hello" is
// "add-a-file-child-txt" at 25, never "add-a-file-child-txt-containin".
func wordSlug(text string, limit int) string {
	full := common.Slugify(common.CleanLine(text, 400), 400)
	if len(full) > limit {
		cut := full[:limit]
		if full[limit] != '-' {
			if i := strings.LastIndex(cut, "-"); i > 0 {
				cut = cut[:i]
			}
		}
		full = strings.TrimRight(cut, "-")
	}
	if full == "" {
		return gitwork.Slugify(text)
	}
	return full
}

// slugText is what the new agent's folder and branch are named from.
func (p *branchPlan) slugText() string { return p.Instr }

// title is the name of the new agent's node.
func (p *branchPlan) title() string {
	return "branch: " + common.CleanLine(p.Instr, 40)
}

// WorktreeMade is the worktree an agent was started in, carried by the
// start's result so the tree node can be made when it succeeds.
type WorktreeMade struct {
	Path, Branch, Base, ForkPoint string
	ParentNodeID                  string // "" for a top-level worktree agent
	ParentName                    string
	Kind                          string // tree.BranchAgent, or "" for a worktree agent
	Title                         string
	// Pane and PID are the tmux pane Arbor started the agent in and its
	// process id ("" and 0 when tmux did not say); Start and Server that
	// process's start time and its tmux server (Identifier).
	Pane          string
	PID           int
	Start, Server string
}

// recordWorktreeStart writes the node of an agent just started in a worktree
// into the tree of the project it was started for, whether that project is
// open or not (a start from c on another project's heading or row), under
// that project's lock (Host.InProject). Nothing of it goes into the open
// project's tree. When that project can't be locked now (held elsewhere), the
// start waits in pendingNodes and is written on a later poll, before that
// project's sync could make a record of its own for the agent.
func (m *State) recordWorktreeStart(msg AgentStartedMsg) {
	if msg.ProjectID == "" || msg.ProjectID == m.host.Project().ID {
		m.addWorktreeNode(msg)
		return
	}
	if why := m.host.InProject(msg.ProjectID, func(t *tree.Manager, persist func()) { addWorktreeNodeOnce(t, persist, msg) }); why != "" {
		m.agents.pendingNodes = append(m.agents.pendingNodes, msg)
		m.host.SetNotice("Started " + common.CleanLine(msg.Name, noticeNameRunes) + ", but its record waits: " + common.CleanLine(why, 120))
	}
}

// recordPendingWorktrees writes the worktree starts that waited for their
// project's lock (recordWorktreeStart). The poll runs it before its sync.
func (m *State) recordPendingWorktrees() {
	pending := m.agents.pendingNodes
	m.agents.pendingNodes = nil
	for _, msg := range pending {
		if why := m.host.InProject(msg.ProjectID, func(t *tree.Manager, persist func()) { addWorktreeNodeOnce(t, persist, msg) }); why != "" {
			m.agents.pendingNodes = append(m.agents.pendingNodes, msg)
		}
	}
}

// WaitsToBeRecorded reports whether a worktree start of this tmux name waits
// for its project's lock to be recorded: the poll's sync makes no record of
// its own for it meanwhile.
func (m *State) WaitsToBeRecorded(name string) bool {
	if name != "" && m.starts.waits[name] {
		return true
	}
	for _, msg := range m.agents.pendingNodes {
		if name != "" && msg.Name == name {
			return true
		}
	}
	return false
}

// addWorktreeNodeOnce is addWorktreeNodeIn unless t already has a node for
// the agent's tmux session.
func addWorktreeNodeOnce(t *tree.Manager, persist func(), msg AgentStartedMsg) {
	if n := tmuxNodeIn(t, msg.Name); n == nil || anotherStart(n, *msg.Wt) {
		addWorktreeNodeIn(t, persist, msg)
	}
}

func anotherStart(n *tree.Node, w WorktreeMade) bool {
	if n.Process.TmuxPID > 1 && w.PID > 1 {
		return n.Process.TmuxPID != w.PID || n.Process.TmuxPane != w.Pane
	}
	return !tracking.LiveClaim(n)
}

// addWorktreeNode makes the tree node of an agent that was just started in a
// worktree: a kept link nested under its parent (or under the root), which the
// next polls adopt by its tmux name and give the agent's id.
func (m *State) addWorktreeNode(msg AgentStartedMsg) {
	addWorktreeNodeIn(m.host.Tree(), m.host.Persist, msg)
}

// addWorktreeNodeIn is addWorktreeNode in tree t, saved with persist.
func addWorktreeNodeIn(t *tree.Manager, persist func(), msg AgentStartedMsg) {
	w := msg.Wt
	parent := w.ParentNodeID
	if parent == "" && w.ParentName != "" {
		if n := agentNodeNamed(t, w.ParentName); n != nil {
			parent = n.ID
			w.ParentNodeID = n.ID
		}
	}
	if parent == "" || t.Get(parent) == nil {
		parent = tree.RootID
	}
	node, err := t.AddAgentNode(parent, w.Title, tree.NodeAgent, "")
	if err != nil {
		return
	}
	node.Kept, node.AgentRuntime, node.ClaudeName = true, recordWord(msg.Runtime), w.Title // "" is Claude Code's "claude"
	node.AskedName = msg.Requested                                                         // the name it was asked to start under (tree.Node.AskedName)
	node.BranchKind, node.WorktreePath, node.WorktreeBranch = w.Kind, w.Path, w.Branch
	node.BaseBranch, node.ForkPoint = w.Base, w.ForkPoint
	tracking.WriteProcess(node, tracking.Written{Pane: tracking.Pane{Server: w.Server, Session: msg.Name, ID: w.Pane, First: tracking.Proc{PID: w.PID, Start: w.Start}}, At: time.Now()})
	// Its list id is not known until the poll lists it, but a node with no id
	// is not written to the session file, so a project switched before then
	// would lose it. Until then its id is its tmux key (agentops.agentKey reads
	// it back as that key after a reload); a Codex agent's id is its tmux name.
	node.ClaudeID = "tmux:" + msg.Name
	if !tracking.BindsByProcess(node) {
		node.ClaudeID = msg.Name // known by its row key, the tmux name (a Codex agent)
	}
	node.LiveKey = tracking.RecordKey(node)
	if programs.ByRuntime(node.AgentRuntime).Learns(programs.ConversationNamed) {
		node.ResumeID = msg.Conv
	}
	if w.ParentNodeID != "" {
		node.ParentAgentID = w.ParentNodeID
	}
	persist()
}

// ---- the where question of the c picker ----

// wherePlan is a start waiting for the answer to "where?".
type wherePlan struct {
	Choice AgentChoice
	Name   string
	Base   string
	NoWt   string // why a worktree is not possible, "" when it is
}

// isGitRepo reports whether dir is inside a git work tree (a .git above it).
func isGitRepo(dir string) bool {
	for d := filepath.Clean(dir); ; d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, ".git")); err == nil {
			return true
		}
		if d == filepath.Dir(d) {
			return false
		}
	}
}

// whereReadyMsg carries the base branch found for the where question.
type whereReadyMsg struct {
	Plan *wherePlan
	Err  error
	// keySeq is the key that asked (SetKeySeq): the host takes the question
	// as one the user brought up only when no key came since.
	keySeq int
}

// AskedKeySeq is the key count a check was started at, when msg is the
// answer of a check a key starts to bring up a question or box: the where
// question of a start, or the look at the screen before the reply box.
func AskedKeySeq(msg tea.Msg) (int, bool) {
	switch msg := msg.(type) {
	case whereReadyMsg:
		return msg.keySeq, true
	case ReplyProbeMsg:
		return msg.keySeq, true
	case PreviewMsg:
		return msg.keySeq, msg.asked
	}
	return 0, false
}

// SetKeySeq tells the view how many keys have arrived, so a check a key starts
// can carry it back (AskedKeySeq).
func (m *State) SetKeySeq(n int) { m.keySeq = n }

// askWhere is what follows the session name of an agent start: in a git repo,
// ask where it should work; elsewhere there is only the project folder.
func (m *State) askWhere(c AgentChoice, name string) tea.Cmd {
	dir := m.orOpen(c.Target).Dir
	if !isGitRepo(dir) {
		return m.startAgent(c, name)
	}
	ctx := m.agents.Ctx
	plan := &wherePlan{Choice: c, Name: name}
	seq := m.keySeq
	return func() tea.Msg {
		cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		base, err := claudecode.CurrentBranch(cctx, dir)
		plan.Base = base
		return whereReadyMsg{Plan: plan, Err: err, keySeq: seq}
	}
}

func (m *State) handleWhereReady(msg whereReadyMsg) tea.Cmd {
	plan := msg.Plan
	m.agents.Prompt.where = plan
	if msg.Err == nil {
		// The name question already said Enter starts a worktree, so no
		// second question. Only a repo that cannot have one asks again.
		m.agents.Prompt.Question, m.agents.Prompt.where = "", nil
		return m.startAgentInWorktree(plan)
	}
	if msg.Err != nil {
		plan.NoWt = msg.Err.Error()
		m.openQuestion(StageWhere, "Start in the project folder? f yes, Esc cancels (a worktree needs the folder on a branch)")
		return nil
	}
	m.openQuestion(StageWhere, "Start in a new worktree? Enter yes (branches from "+common.CleanLine(plan.Base, 30)+"), f: in the project folder instead, Esc cancels")
	return nil
}

func (m *State) answerWhere(key string) tea.Cmd {
	plan := m.agents.Prompt.where
	if plan != nil && key != "esc" {
		if why := m.pasteRefusal(&plan.Choice); why != "" {
			m.host.SetNotice(why)
			return nil
		}
	}
	m.host.CloseClaudePrompt()
	m.agents.Prompt.Question, m.agents.Prompt.where = "", nil
	if plan == nil {
		return nil
	}
	m.armPicker(plan.Choice)
	switch {
	case key == "f":
		return m.startAgent(plan.Choice, plan.Name)
	case (key == "enter" || key == "w") && plan.NoWt == "":
		return m.startAgentInWorktree(plan)
	}
	m.host.SetNotice("Not started. c starts it any time")
	return nil
}

// startAgentInWorktree is startAgent with a new worktree from the base
// branch: slug, worktree, then the start. A failed start removes the worktree.
func (m *State) startAgentInWorktree(plan *wherePlan) tea.Cmd {
	c, name := plan.Choice, plan.Name
	opts, problem := m.AgentOptions(c, name)
	if problem == "" {
		problem = m.pickedStartProblem(c)
	}
	if problem != "" {
		return m.refuseBack(c, problem)
	}
	requested := opts.Name            // the name the pick was saved under
	opts.Name = m.freeName(opts.Name) // never the tmux name a record holds or keeps (case "name kept by a restart row" in agent-tracking.md)
	first, cut, problem := takeCodexPrompt(&opts)
	if problem != "" {
		m.host.SetNotice(problem)
		return nil
	}
	note := m.rememberPick(c)
	g, err := m.branchGit()
	if err != nil {
		m.host.SetNotice(err.Error())
		m.addToNotice(note)
		return nil
	}
	target := m.orOpen(c.Target)
	repoDir, start, ctx, timeout := target.Dir, m.branchStart(), m.agents.Ctx, m.host.StartTimeout()
	identify := m.Identifier()
	m.givenNames(&opts, requested)
	m.agents.StartingAgent = true
	m.notePick(opts.Name)
	m.notePickerBack(requested, c)
	m.host.SetNotice("Starting " + common.CleanLine(name, common.MaxTitleRunes) + " in a new worktree...")
	return withPickNote(func() tea.Msg {
		cctx, cancel := context.WithTimeout(ctx, timeout+time.Minute)
		defer cancel()
		opts, err := listedEffortModel(cctx, opts)
		if err != nil {
			return AgentStartedMsg{ProjectID: target.Id, Requested: requested, Err: err}
		}
		msg := AgentStartedMsg{Skip: opts.SkipPermissions, Model: opts.Model, ProjectID: target.Id, FirstMessage: first, PromptCut: cut, Requested: requested}.withRole(roleOf(c), opts)
		msg.ModelFrom = m.startedModelFrom(cctx, opts, roleOf(c), startPos{named: c.ModelSet})
		slug, err := g.UniqueSlug(cctx, repoDir, target.Id, wordSlug(name, 40))
		if err != nil {
			msg.Err = err
			return msg
		}
		msg.plain = first == "" && len(opts.Args) == 0 && handsLines(programs.ByProgram(opts.Program))
		opts, first, cut := m.placedFirst(opts, target.Id, roleOf(c), first, cut, startPos{})
		msg.PromptCut = cut
		briefedOpts, left, linesCut := m.briefedCut(opts, target.Id, startPos{})
		typed, typedLeft, typedCut := m.typedBriefed(opts, first, target.Id, false, true)
		left, msg.LinesCut, msg.FirstMessage = firstText(left, typedLeft), firstText(linesCut, typedCut), tmuxdesk.CleanSendText(typed)
		note := msg
		note.Runtime, note.Wt = programs.ByProgram(programOf(opts.Program)).Runtime, &WorktreeMade{Title: name}
		asked := &newStart{msg: note, first: firstMessageOf(typed, nil)}
		msg.first = asked.first
		wt, branch, st, err := startInWorktree(linesOnly(withNewStart(cctx, asked), opts, briefedOpts), g, start, repoDir, target.Id, slug, plan.Base, briefedOpts)
		if err != nil {
			msg.Err = err
			return msg
		}
		asked.first.lines = msg.plain
		m.noteTold(asked.first, typed != "", opts, target.Id, st, startPos{}, msg.LinesCut)
		msg.RulesLeft = left
		msg.Name, msg.Runtime, msg.Conv = st.Name, opts.Program, st.SessionID
		msg.Wt = &WorktreeMade{Path: wt, Branch: branch, Base: plan.Base, Title: name, Pane: st.Pane, PID: st.PID}
		msg.Wt.Start, msg.Wt.Server = identify(cctx, st.PID)
		if opts.Program == "" {
			msg.Runtime = tree.RuntimeClaude
		}
		return msg
	}, note)
}

// startInWorktree makes the worktree <home>/worktrees/<projectID>/<slug> and
// its new branch arbor/<slug> from base in the repository at repoDir, then
// starts the agent in it (opts.Dir becomes the worktree). A start that fails
// takes the worktree and the branch back.
func startInWorktree(ctx context.Context, g gitOps, start starter, repoDir, projectID, slug, base string, opts tmuxdesk.StartOptions) (wt, branch string, st tmuxdesk.Started, err error) {
	wt, branch, err = g.CreateWorktree(ctx, repoDir, projectID, slug, base)
	if err != nil {
		return "", "", tmuxdesk.Started{}, err
	}
	newStartIn(ctx).madeIn(wt, branch, base)
	opts.Dir = wt
	// Its session is tagged with its project, as a start in the project
	// folder is (startAgentAs): a record follows a relaunch of the agent (a
	// wrapper script running claude --resume in the worktree) only in a
	// session with its project's tag (agents_repair.go launchedForAgent).
	opts.ProjectID = projectID
	st, err = startNamed(ctx, start, opts)
	if err != nil {
		return "", "", tmuxdesk.Started{}, rollbackUnlessStarted(ctx, g, repoDir, wt, branch, base, err)
	}
	return wt, branch, st, nil
}

// ---- which project a folder belongs to ----

// projectForDir is ws.ProjectFor, plus: a folder under
// <home>/worktrees/<project id>/ belongs to that project (an agent working in
// one of Arbor's worktrees is the project's agent).
func projectForDir(ws *workspace.Workspace, dir string) (workspace.Project, bool, error) {
	root := filepath.Join(ws.Home(), "worktrees")
	for _, r := range []string{root, realOr(root)} {
		for _, d := range []string{dir, realOr(dir)} {
			if rel, err := filepath.Rel(r, d); err == nil && rel != "." && !strings.HasPrefix(rel, "..") {
				id, _, _ := strings.Cut(rel, string(filepath.Separator))
				if p, ok := projectsByID(ws)[id]; ok {
					return p, true, nil
				}
				return workspace.Project{}, false, nil
			}
		}
	}
	if p, ok, err := madeProject(ws, dir); ok || err != nil {
		return p, ok, err
	}
	return ws.ProjectFor(dir)
}

func realOr(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return p
}

// tmuxNodeIn is the agent node for the tmux session in tree t, or nil.
func tmuxNodeIn(t *tree.Manager, session string) *tree.Node {
	var hit *tree.Node
	for _, n := range ui.AllNodes(t) {
		if n.Process.TmuxSession == session && (hit == nil || tracking.LiveClaim(n)) {
			hit = n
		}
	}
	return hit
}
