package agentsview

import (
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/llm"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// Host is what the Agents view needs from the shell, and nothing more. The
// shell implements it in internal/app/host_agents.go. The State keeps the Host
// it was given with Start (the Agents code is a web of small functions that
// would otherwise all carry it as an argument).
type Host interface {
	// ---- the shell's shared state ----

	// Notice is the one-off message in the status bar; SetNotice replaces it.
	Notice() string
	SetNotice(text string)
	// Workspace is the Arbor home's store.
	Workspace() *workspace.Workspace
	// Project is the open project; ProjectName is its name as shown.
	Project() workspace.Project
	ProjectName() string
	// UserHome is the user's home folder, to show paths as ~.
	UserHome() string
	// View is which view is showing.
	View() common.ViewKind
	// LogEvent writes one line to today's daily log; LogEventIn files it under
	// a project by id (the open project when the id is "" or unknown).
	LogEvent(text string) error
	LogEventIn(projectID, text string) error
	// ShowView switches to a view.
	ShowView(v common.ViewKind)
	// PollSetting and QuietSetting are the "Agents poll" and "Quiet after"
	// settings; the bool is false when there is no setting (the headless
	// report without a poll setting, a test's host).
	PollSetting() (time.Duration, bool)
	// AgentModelSetting is the model a new Claude agent starts on from the
	// picker ("" means pass no --model, Claude Code's own).
	AgentModelSetting() string
	// DefaultSkipSetting is true only when the owner set default_permissions
	// to skip: the picker's Permissions line then starts on skip.
	DefaultSkipSetting() bool
	QuietSetting() (time.Duration, bool)
	// TeamSetting is the "Team file" setting (agents_team.go): false turns
	// off the team files, the model's descriptions and the team lines in
	// the prompts.
	TeamSetting() bool
	// SummaryProvider is the small model the fold, finish and ship
	// summaries use (the "Summary model" setting), for the team file's one
	// line per agent. An error means no model can be asked.
	SummaryProvider() (llm.Provider, error)

	// ---- the tree ----

	// Tree is the open session's tree.
	Tree() *tree.Manager
	// ClaudeNodeFor is the live Claude node for a session id, or nil.
	ClaudeNodeFor(id string) *tree.Node
	// Persist saves the session file.
	Persist()
	// SyncNodes brings the Claude nodes of every listed project in line with a
	// successful poll that began at polledAt (claude_nodes.go reads the lists
	// back through the exported methods of State).
	SyncNodes(polledAt time.Time)
	// ProjectTrees is the tree of every listed project Arbor holds (the
	// agents' saved records), the open project's first. A project whose
	// session file can't be read is left out. Only for reading: a change goes
	// through InProject.
	ProjectTrees() []ProjectTree
	// ClaudeNodeIn is ClaudeNodeFor in one project's tree: the live Claude
	// node for a session id there, or nil.
	ClaudeNodeIn(projectID, id string) *tree.Node
	// InProject runs fn on one project's tree with that project's lock held
	// and its tree brought up to date with its file; persist saves it under
	// that lock. It returns "" when fn ran, or in plain words why it did not
	// (the project is held elsewhere, or its session file can't be read).
	InProject(projectID string, fn func(t *tree.Manager, persist func())) string

	// ---- starting a session or an agent ----

	// OpenClaudePrompt and CloseClaudePrompt open and close the question that
	// has the keyboard.
	OpenClaudePrompt(stage PromptStage, initial string) tea.Cmd
	CloseClaudePrompt()
	// EditFile hands the terminal to the person's editor on a file; done turns
	// the editor's exit into the message the view gets back.
	EditFile(path string, done func(error) tea.Msg) tea.Cmd
	// StartTimeout limits one start; StartFailure words a failed one.
	StartTimeout() time.Duration
	StartFailure(what string, err error) string
	// CheckAgentStart and ResolveAgentStart work out the tmux options of the
	// role with that name (the first is a dry run).
	CheckAgentStart(role string) (tmuxdesk.StartOptions, string)
	ResolveAgentStart(role string) (tmuxdesk.StartOptions, string)
	// OverlayMotion gives a key to the vim motions of a full-screen list; the
	// bool is true when a motion used it. enter accepts the choice under the
	// cursor.
	OverlayMotion(msg tea.KeyMsg, labels []string, cursor *int, enter func() tea.Cmd) (tea.Cmd, bool)

	// ---- projects ----

	// AddProject adds a folder as a project (and says what happened in the
	// notice). It reports whether the folder is a project now.
	AddProject(dir string) bool

	// ---- the review action (internal/review is moving; the shell side of
	// these is one marked block in host_agents.go, which the review group edits) ----

	// BeginReview is R on the row under the cursor.
	BeginReview() tea.Cmd
	// IsLinkedWorktree reports whether dir is a linked git worktree.
	IsLinkedWorktree(dir string) bool
	// ReviewVerdict describes the review that is on screen, when it finished
	// with a result. Token says which review it is (a different review has a
	// different token); ok is false when none is shown, or it failed or found
	// nothing.
	ReviewVerdict() (v ReviewVerdict, ok bool)
}

// ProjectTree is one listed project's tree, as Host.ProjectTrees gives it.
// Held says another Arbor window is known to hold the project right now (an
// older build keeps it for as long as it has it open): R does not offer its
// stopped agents, so the bottom line does not count them either.
type ProjectTree struct {
	ID        string
	Name      string // its name, for a heading drawn before a poll has read the list
	Tree      *tree.Manager
	Held      bool
	Undecided map[string]bool
}

// treeOf is the tree of a listed project, nil when Arbor holds none.
func (m *State) treeOf(projectID string) *tree.Manager {
	for _, p := range m.host.ProjectTrees() {
		if p.ID == projectID {
			return p.Tree
		}
	}
	return nil
}

// ReviewVerdict is the part of a finished review the history keeps a line of.
type ReviewVerdict struct {
	Token    any
	Dir      string // the folder reviewed
	Branch   string
	Role     string
	Findings string
}
