package agentops

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/tree"
)

// This file is b on an agent node (the question the Agents view asks) and
// what the agent fold (agentfold.go) needs of the agent it folds: where its
// session or transcript is (SideSource).

// maxSideTail is the most transcript text asked of an agent's transcript where
// forking is not possible (a fold's summary reads it).
const maxSideTail = 6000

// SideSource is what a fold of an agent can open with (the Agents view
// finds it): the session or thread to fork, and/or the end of the transcript.
type SideSource struct {
	// Folder and ListedPane: where the listing says the agent runs and its tmux
	// pane, for every runtime. Pause compares them with what Arbor recorded.
	Folder, ListedPane string
	Fork               string // "" when nothing can be forked
	Tail               string // the end of the transcript as text; "" when none
	Dir                string // the folder a Codex agent runs in (the fork runs there)
	Pane               string // a Codex agent's tmux pane id, to tell it from a later agent of the same name
	Why                string
}

// SummaryEditedMsg is the editor closing on the summary of an agent fold.
type SummaryEditedMsg struct {
	NodeID  string
	Project string // the project whose tree holds the node (MsgProject)
	Text    string
	Err     error
}

// ---- b ----

// BeginAgentBranch is b on an agent node: straight to the question of what the
// new agent should do first (the Agents view asks it and does the rest). A crew
// worker can't be forked into an agent of its own (spike 11), so it says so.
func (m *State) BeginAgentBranch() tea.Cmd {
	node := m.host.CursorNode()
	switch {
	case node == nil || (node.Type != tree.NodeAgent && node.Type != tree.NodeCrewWorker):
		m.host.SetNotice("Only an agent can be branched here")
		return nil
	case node.Type == tree.NodeCrewWorker:
		m.host.SetNotice("A worker can't be branched into an agent of its own")
		return nil
	}
	if m.AgentBranchHook != nil {
		return m.AgentBranchHook(node)
	}
	m.host.SetNotice("Agent branch isn't built yet")
	return nil
}

// clipTail keeps the last max characters of s, starting at a line.
func clipTail(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	cut := string(r[len(r)-max:])
	if i := strings.IndexByte(cut, '\n'); i >= 0 && i < len(cut)-1 {
		cut = cut[i+1:]
	}
	return cut
}

// PaneAtEnd reports whether the open fold, ship, pause or confirm pane was
// drawn scrolled to its last line, so none of it was cut off (the one screen
// refuses a confirming key until it is true).
func (m *State) PaneAtEnd() bool { return m.paneScroll >= m.paneMax }

// ConfirmOpen reports whether an agent fold's confirm pane has the keyboard:
// while it asks or can still be cancelled. A pane that only works (after the y
// of a fold, ship, pause or :restart, or a resume, which asks nothing) shows
// its progress but leaves the keys to the list, so a ":" typed right after the
// y opens the command line instead of being taken by the pane.
func (m *State) ConfirmOpen() bool { return m.fold != nil && !m.fold.working() }

// working reports whether the pane only shows progress: nothing it shows can
// be answered or cancelled now.
func (f *agentFold) working() bool { return f.Phase == foldWorking || f.Mode == modeResume }

// ConfirmHint is the status-bar line while a confirm pane is open.
func (m *State) ConfirmHint() string {
	if m.fold != nil {
		return m.foldKeysHint()
	}
	return ""
}

// ConfirmKey takes a key while the confirm pane is open.
func (m *State) ConfirmKey(msg tea.KeyMsg) tea.Cmd {
	if m.fold != nil {
		return m.AgentFoldKey(msg)
	}
	return nil
}
