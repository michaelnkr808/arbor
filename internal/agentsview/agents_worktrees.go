package agentsview

import (
	"context"
	"sort"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/crew"
	"github.com/michaelnkr808/arbor/internal/gitwork"
)

// This file is the ":worktrees" command.
//
// The idea in plain words: Claude Code leaves a folder behind for every worker
// it ever ran (<project>/.claude/worktrees/agent-*), and some of them hold work
// nobody has looked at yet. Listing every one of them among the agents the
// user talks to drowned the real agents, so the Agents view leaves them out.
// ":worktrees" brings them back on request: one faint row per folder with its
// branch and how many files changed, and the same command again puts them
// away. It only reads. It never removes or changes a folder or a branch; the
// counts come from gitwork's hardened read-only diff.

// worktreeStatter is the one read the command needs from git.
type worktreeStatter interface {
	DiffStatRepo(ctx context.Context, dir string) ([]gitwork.FileStat, bool, error)
}

// SetWorktreeReader replaces the git read of :worktrees (tests). Nil keeps
// gitwork's.
func (m *State) SetWorktreeReader(r worktreeStatter) { m.agents.wtReader = r }

// worktreeCount is one folder's changed-file count as :worktrees read it.
type worktreeCount struct {
	Changed int
	Known   bool
}

// worktreesReadMsg carries the counts the read found, by folder.
type worktreesReadMsg struct {
	Counts map[string]worktreeCount
}

// orphanWorktrees are the worker folders no listed worker claims: the ones
// that have no live session.
func (m *State) orphanWorktrees() []WorkerWorktree {
	claimed := m.claimedWorktrees()
	var out []WorkerWorktree
	for _, list := range m.agents.Worktrees {
		for _, w := range list {
			if !claimed[w.Dir] {
				out = append(out, w)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Dir < out[j].Dir })
	return out
}

// ToggleWorktrees is ":worktrees": show the leftover worker folders in the
// Agents view, or put them away again when they are showing.
func (m *State) ToggleWorktrees() tea.Cmd {
	a := &m.agents
	m.host.ShowView(common.ViewAgents)
	if a.ShowWorktrees {
		a.ShowWorktrees = false
		m.host.SetNotice("Worker worktrees are hidden again")
		return nil
	}
	a.ShowWorktrees = true
	dirs := m.orphanWorktrees()
	if len(dirs) == 0 {
		m.host.SetNotice("No leftover worker worktrees (nothing here is ever removed by Arbor)")
		return nil
	}
	m.host.SetNotice(common.Plural(len(dirs), "worker worktree") + " listed, read only. :worktrees again hides them")
	return m.readWorktrees(dirs)
}

// readWorktrees counts the changed files of each folder, off the Update loop.
func (m *State) readWorktrees(list []WorkerWorktree) tea.Cmd {
	reader, err := m.worktreeReader()
	if err != nil {
		m.host.SetNotice("Couldn't count the changes: " + common.CleanLine(err.Error(), 80))
		return nil
	}
	dirs := make([]string, len(list))
	for i, w := range list {
		dirs[i] = w.Dir
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		out := worktreesReadMsg{Counts: map[string]worktreeCount{}}
		for _, dir := range dirs {
			stats, _, err := reader.DiffStatRepo(ctx, dir)
			out.Counts[dir] = worktreeCount{Changed: len(stats), Known: err == nil}
		}
		return out
	}
}

// worktreeReader is the git read: the test's, or gitwork's.
func (m *State) worktreeReader() (worktreeStatter, error) {
	if m.agents.wtReader != nil {
		return m.agents.wtReader, nil
	}
	return gitwork.New(m.host.Workspace().Home())
}

// workersOf is every worker of the leads, copied for the poll's goroutine.
func workersOf(crews map[string]crew.Lead) []crew.Worker {
	var out []crew.Worker
	for _, lead := range crews {
		out = append(out, lead.Workers...)
	}
	return out
}

// countedFolders says which worker folders the poll counts the changes of:
// every one while :worktrees shows them, otherwise only those of a listed
// worker (its row tells the count). A count nothing shows would start git for
// nothing; :worktrees counts the folders itself when it shows them.
func countedFolders(all bool, workers []crew.Worker) func(dir string) bool {
	return func(dir string) bool {
		if all {
			return true
		}
		for _, w := range workers {
			if workerClaims(w, dir) {
				return true
			}
		}
		return false
	}
}

// keptCounts is the poll's folders, where a folder the poll did not count
// keeps the count it had while :worktrees shows it (the poll began before
// :worktrees was turned on, and its own read may already have landed).
func (m *State) keptCounts(read map[string][]WorkerWorktree) map[string][]WorkerWorktree {
	if !m.agents.ShowWorktrees {
		return read
	}
	old := map[string]WorkerWorktree{}
	for _, list := range m.agents.Worktrees {
		for _, w := range list {
			old[w.Dir] = w
		}
	}
	for _, list := range read {
		for i, w := range list {
			if before, ok := old[w.Dir]; ok && w.skipped {
				list[i].Changed, list[i].Known, list[i].skipped = before.Changed, before.Known, before.skipped
			}
		}
	}
	return read
}

// handleWorktreesRead puts the counts on the folders the rows show. The next
// poll that reads the folders replaces them with its own.
func (m *State) handleWorktreesRead(msg worktreesReadMsg) {
	for _, list := range m.agents.Worktrees {
		for i := range list {
			if c, ok := msg.Counts[list[i].Dir]; ok {
				list[i].Changed, list[i].Known = c.Changed, c.Known
			}
		}
	}
}
