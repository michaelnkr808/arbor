package app

import (
	"path/filepath"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/llm"
	"github.com/michaelnkr808/arbor/internal/review"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// This file is where the shell and the review action meet. The review lives in internal/review. It takes over the
// right pane (and sometimes the whole window) whichever view is showing, so
// the shell asks these functions first. Here are the Host it asks questions of
// (reviewHost) and one function per shell switch. Tree and Agents start a
// review through beginReview.

// reviewFields is everything the review action keeps in the Model (embedded
// there).
type reviewFields struct {
	// The review in progress, if any (nil for none), a counter that gives
	// each review an id, and the programs it runs.
	review     *review.State
	reviewRuns int
	reviewDeps review.Deps
	// reviewProject is the project of the row the review was started on: its
	// log lines (the run, the PR post) are filed under it, not under the
	// window's own project. "" for the window's own.
	reviewProject string
	// codexModels is the list read from Codex's own catalog (nil until it
	// arrives or when the read failed); codexModelsClaimed is set when the
	// read was started, which happens once per run.
	codexModels        []string
	codexModelsClaimed bool
}

// reviewHost is the review's Host: one-line methods over the Model.
type reviewHost struct{ m *Model }

func (m *Model) reviewHost() reviewHost { return reviewHost{m} }

func (h reviewHost) Notice(text string) { h.m.notice = text }
func (h reviewHost) LogEvent(text string) error {
	return h.m.logEventIn(h.m.nameOfProject(h.m.reviewProject), text)
}
func (h reviewHost) Workspace() *workspace.Workspace     { return h.m.ws }
func (h reviewHost) Spinner() string                     { return h.m.spinner.View() }
func (h reviewHost) UserHome() string                    { return h.m.userHome }
func (h reviewHost) EditorSetting() string               { return h.m.editorSetting() }
func (h reviewHost) Deps() review.Deps                   { return h.m.reviewDeps }
func (h reviewHost) ClaudeMissing() error                { return errClaudeMissing }
func (h reviewHost) CodexMissing() error                 { return errCodexMissing }
func (h reviewHost) ModelSetting(provider string) string { return h.m.keys.settings.Model(provider) }

func (h reviewHost) PaneSize() (int, int) {
	_, rightW, paneH := h.m.layout()
	return rightW, paneH
}

func (h reviewHost) CodexModels() []string { return h.m.codexModels }

func (h reviewHost) ClaimCodexModels() bool {
	if h.m.codexModelsClaimed {
		return false
	}
	h.m.codexModelsClaimed = true
	return true
}

func (h reviewHost) SetCodexModels(names []string) { h.m.codexModels = names }

func (h reviewHost) ReleaseCodexModels() { h.m.codexModelsClaimed = false }

func (h reviewHost) NextID() int {
	h.m.reviewRuns++
	return h.m.reviewRuns
}

func (h reviewHost) NewProvider(provider, model, effort string) (llm.Provider, error) {
	return h.m.factory(provider, model, effort)
}

// ---- starting: R ----

// beginReview is R. It works out which folder to review from the view and the
// row under the cursor, then looks at its branch in a command (git calls never
// run inside Update). The picker opens when the answer comes back.
func (m *Model) beginReview() tea.Cmd {
	if m.review != nil || m.view != common.ViewAgents {
		return nil
	}
	dir, base, problem := m.reviewFolder()
	if problem != "" {
		m.notice = problem
		return nil
	}
	m.reviewProject = ""
	if row, ok := m.agents.CursorRow(); ok {
		m.reviewProject = row.ProjectID // its lines go under the agent's project
	}
	m.notice = "Looking at the branch..."
	return review.TargetCmdBase(dir, base)
}

// reviewFolder is the folder R would review and the base Arbor recorded for it
// ("" when it recorded none), or the reason there is no folder.
func (m *Model) reviewFolder() (string, string, string) {
	row, ok := m.agents.SelectedRow()
	cur, _ := m.agents.CursorRow()
	switch {
	case !ok:
		return "", "", "Select a worker worktree or a tmux agent first"
	case row.Worktree != "":
		return row.Worktree, "", ""
	case row.Session != nil && row.TmuxName != "":
		if dir := m.agents.WorktreeFor(*row.Session, m.claudeNodeFor(row.Session.ID)); dir != "" {
			return dir, "", ""
		}
		return m.ownWorktree(cur.Key)
	case row.PaneDir != "":
		if review.IsLinkedWorktree(row.PaneDir) {
			if dir, base, _ := m.ownWorktree(cur.Key); filepath.Clean(dir) == filepath.Clean(row.PaneDir) {
				return row.PaneDir, base, ""
			}
			return row.PaneDir, "", ""
		}
		return "", "", notInAWorktree
	}
	return "", "", ":review reviews a worker worktree or a tmux agent that has a worktree"
}

const notInAWorktree = "That agent isn't in a worktree. :review works on a worker worktree row (:worktrees shows them) or on an agent that works in a worktree"

// ownWorktree is the worktree Arbor made for the agent with this row key (the
// one the c picker makes, under Arbor's home) and the base it recorded, or the
// refusal when the agent has none or its folder is gone.
func (m *Model) ownWorktree(key string) (string, string, string) {
	info, ok := m.agents.BranchOf(key)
	if !ok || info.Worktree == "" || !review.IsLinkedWorktree(info.Worktree) {
		return "", "", notInAWorktree
	}
	return info.Worktree, info.Base, ""
}

// ---- the shell's switches ----

// reviewQuit stops a review that is still running when Arbor quits.
func (m *Model) reviewQuit() { m.closeReview() }

// closeReview stops the review and forgets it.
func (m *Model) closeReview() {
	m.review.Close()
	m.review = nil
}

func (m *Model) reviewPickerOpen() bool { return m.review.PickerOpen() }

// reviewHasKeys reports whether the review has the keyboard.
func (m *Model) reviewHasKeys() bool { return m.review.HasKeys() }

// reviewPaneShowing reports whether the right pane shows a review.
func (m *Model) reviewPaneShowing() bool { return m.reviewHasKeys() && !m.review.PickerOpen() }

// reviewRightPane draws the review pane when a review is running or its
// findings are shown. The bool is false when no review wants the pane.
func (m *Model) reviewRightPane(width, height int) (string, bool) {
	if m.reviewPaneShowing() {
		return m.review.Pane(m.reviewHost(), width, height), true
	}
	return "", false
}

// reviewOverlay draws the review's picker over the whole window while it is
// open. The bool is false when it is not open.
func (m *Model) reviewOverlay() (string, bool) {
	if m.reviewPickerOpen() {
		return m.review.Overlay(m.width, m.height), true
	}
	return "", false
}

// reviewKey gives a key to the review while it wants every key: its picker,
// its run and its findings. The
// bool is false when it does not.
func (m *Model) reviewKey(msg tea.KeyMsg) (tea.Model, tea.Cmd, bool) {
	if !m.reviewHasKeys() {
		return m, nil, false
	}
	if msg.String() == ":" {
		m.openLine(common.LineCommand)
		return m, nil, true
	}
	cmd, closed := m.review.HandleKey(m.reviewHost(), msg)
	if closed {
		m.review = nil
	}
	return m, cmd, true
}

// reviewScroll scrolls the review pane when it is the one showing. The bool is
// false when it is not, and the view that is showing scrolls instead.
func (m *Model) reviewScroll(lines int) bool {
	if !m.reviewPaneShowing() {
		return false
	}
	m.review.ScrollBy(m.reviewHost(), lines)
	return true
}

// reviewUpdate handles the messages that belong to the review action. The
// bool is false for any other message.
func (m *Model) reviewUpdate(msg tea.Msg) (tea.Cmd, bool) {
	h := m.reviewHost()
	switch msg := msg.(type) {
	case review.TargetMsg:
		var cmd tea.Cmd
		m.review, cmd = review.HandleTarget(h, m.review, msg)
		return cmd, true
	case review.ModelsMsg:
		review.HandleModels(h, m.review, msg)
		return nil, true
	case review.DoneMsg:
		return m.review.HandleDone(h, msg), true
	case review.ProgressMsg:
		return m.review.HandleProgress(msg), true
	case review.PRMsg:
		m.review.HandlePR(h, msg)
		return nil, true
	case review.PostedMsg:
		m.review.HandlePosted(h, msg)
		return nil, true
	case review.EditedMsg:
		m.review.HandleEdited(msg)
		return nil, true
	}
	return nil, false
}
