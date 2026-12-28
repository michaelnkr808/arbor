package agentsview

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/gitwork"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tokens"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

var (
	copyWait      = 2 * time.Minute
	copyStep      = 250 * time.Millisecond
	copyStopWait  = 30 * time.Second
	firstRestWait = time.Minute
)

type madeGit interface {
	UniqueMadeSlug(ctx context.Context, repoDir, projectID, want string, k programs.Kind) (string, error)
	TakeMade(ctx context.Context, repoDir, parentDir, path, slug, commit string) (worktree, branch string, err error)
	FindMade(ctx context.Context, repoDir, slug string, k programs.Kind) (string, error)
}

type madeCopy struct{ path, branch, id, trouble string }

func madeGitOf(g gitOps, k programs.Kind) (madeGit, error) {
	if made, ok := g.(madeGit); ok {
		return made, nil
	}
	return nil, errors.New("Arbor can't check the worktree " + k.Name + " makes for a copy, so nothing was started")
}

func (m *State) knownSessions() map[string]bool {
	known := map[string]bool{}
	for _, p := range m.host.ProjectTrees() {
		if p.Tree == nil {
			continue
		}
		for _, n := range p.Tree.State().Nodes {
			known[n.ResumeID] = true
		}
	}
	return known
}

func (m *State) provenCopy(start starter, g madeGit, plan *branchPlan, slug string, known map[string]bool, out *madeCopy) starter {
	k := programs.ByRuntime(plan.Runtime)
	return func(ctx context.Context, o tmuxdesk.StartOptions) (tmuxdesk.Started, error) {
		st, err := start(ctx, o)
		if tmuxdesk.StartedNothing(err) {
			return st, err
		}
		if err == nil {
			if *out, err = m.takeCopy(ctx, g, plan, slug, st, known); err == nil {
				st.SessionID = out.id
				return st, nil
			}
		}
		cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), copyStopWait)
		defer cancel()
		_, stopErr := m.StopStarted(cctx, st.Name, st.Pane, st.PID)
		if stopErr != nil {
			out.trouble = fmt.Sprintf("Arbor typed nothing into the new %s and could not stop it (%v): %v. Its worktree, if it makes one, is named %s, in %s's worktrees folder", k.Name, stopErr, err, slug, k.Name)
			return tmuxdesk.Started{}, err
		}
		return tmuxdesk.Started{}, tmuxdesk.NothingStarted(fmt.Errorf("%w. Arbor stopped it, typed nothing, and left the agent it was branched from as it was. %s", err, leftCopy(cctx, g, plan.RepoDir, slug, k)))
	}
}

func (m *State) takeCopy(ctx context.Context, g madeGit, plan *branchPlan, slug string, st tmuxdesk.Started, known map[string]bool) (madeCopy, error) {
	k := programs.ByRuntime(plan.Runtime)
	open, err := m.waitForCopy(ctx, k, plan.ForkID, slug, st.PID)
	switch {
	case err != nil:
		return madeCopy{}, err
	case !tmuxdesk.NamedSessionID(k, open.Session):
		return madeCopy{}, fmt.Errorf("%s calls the copy %s, whose id Arbor can't start it again with", k.Name, common.CleanLine(open.Session, 60))
	case known[open.Session]:
		return madeCopy{}, fmt.Errorf("%s opened session %s, which another agent's record has", k.Name, open.Session)
	}
	path, branch, err := g.TakeMade(ctx, plan.RepoDir, plan.Dir, filepath.Clean(open.Cwd), slug, plan.Snap.Commit)
	if err != nil {
		return madeCopy{}, fmt.Errorf("the copy works in %s, which Arbor does not accept: %w", common.CleanLine(open.Cwd, 200), err)
	}
	return madeCopy{path: path, branch: branch, id: open.Session}, nil
}

func (m *State) waitForCopy(ctx context.Context, k programs.Kind, parent, slug string, pid int) (tokens.GrokOpen, error) {
	why := "its list of open sessions named no copy for the process Arbor started"
	var other *tokens.GrokOpen
	for deadline := time.Now().Add(copyWait); ; {
		parents, err := m.desk.ParentTable(ctx)
		_, alive := parents[pid]
		switch {
		case pid <= 1:
			return tokens.GrokOpen{}, errors.New("tmux did not say which process it started")
		case err != nil:
			why = "the running processes can't be read"
		case !alive:
			return tokens.GrokOpen{}, errors.New(k.Name + " ended before it named a copy (one too old for --worktree does that)")
		default:
			open, err := tokens.GrokOpenIn(m.host.UserHome(), runsIn(pid, parents))
			copies := slices.DeleteFunc(open, func(o tokens.GrokOpen) bool { return o.Session == parent || o.Cwd == "" })
			own := slices.IndexFunc(copies, func(o tokens.GrokOpen) bool { return filepath.Base(o.Cwd) == slug })
			other = nil
			switch {
			case err != nil:
				why = "its list of open sessions can't be read"
			case own >= 0 && len(copies) == 1:
				return copies[own], nil
			case len(copies) == 1:
				other = &copies[0]
			case len(copies) > 1:
				why = "its list of open sessions names more than one for the process Arbor started"
			}
		}
		if !time.Now().Before(deadline) {
			if other != nil {
				return *other, nil
			}
			return tokens.GrokOpen{}, fmt.Errorf("%s made no copy Arbor can use in %s: %s", k.Name, copyWait, why)
		}
		select {
		case <-ctx.Done():
			return tokens.GrokOpen{}, ctx.Err()
		case <-time.After(copyStep):
		}
	}
}

func leftCopy(ctx context.Context, g madeGit, repoDir, slug string, k programs.Kind) string {
	path, err := g.FindMade(ctx, repoDir, slug, k)
	switch {
	case err != nil:
		return "Arbor can't tell whether " + k.Name + " left a worktree named " + slug + " in its worktrees folder"
	case path == "":
		return k.Name + " left no worktree of that name in the project"
	}
	return "The worktree " + k.Name + " made is left at " + path + "; " + removesCopy(k, slug)
}

func copyAsked(n workspace.StartNote) string {
	var msg AgentStartedMsg
	if len(n.New) == 0 || json.Unmarshal(n.New, &msg) != nil {
		return ""
	}
	return msg.CopyAsked
}

func (m *State) recordedCopy(pane tracking.Pane) bool {
	for _, t := range m.host.ProjectTrees() {
		for _, r := range t.Tree.State().Nodes {
			if r.WorktreePath != "" && r.Process.TmuxPane == pane.ID && r.Process.TmuxPID == pane.First.PID {
				return true
			}
		}
	}
	return false
}

func (m *State) mayBeLeft(n workspace.StartNote) string {
	name, k := copyAsked(n), programs.ByProgram(n.Program)
	if name == "" {
		return ""
	}
	return k.Name + " may have left a worktree named " + name + " in " + k.CopyRoot(m.host.UserHome()) + "; " + removesCopy(k, name)
}

func removesCopy(k programs.Kind, name string) string {
	return strings.Join(append([]string{k.Program}, k.RemoveWords(name)...), " ") + " takes it away"
}

func (m *State) sendFirstReplyCmd(msg AgentStartedMsg) tea.Cmd {
	desk, ctx := m.desk, m.agents.Ctx
	return func() tea.Msg {
		callCtx, cancel := context.WithTimeout(ctx, firstRestWait+callTimeout)
		defer cancel()
		err := desk.TypeFirstReply(msg.first.Before(callCtx), tmuxdesk.Target{PaneID: msg.Pane, Session: msg.Name, RecordPID: msg.PID, RecordStart: msg.Wt.Start}, msg.Program, msg.FirstMessage, firstRestWait)
		if ctx.Err() == nil {
			err = m.holdFirst(msg.first, msg.FirstMessage, err)
			msg.first.Settle()
		}
		return PromptSentMsg{Name: msg.Name, Err: err, Own: true}
	}
}

func recordsNaming(ws *workspace.Workspace, projects map[string]workspace.Project, dir string) (named []workspace.Project, unread error) {
	real := realOr(dir)
	for id, p := range projects {
		st, err := tree.Load(ws.SessionPath(id))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			unread = err
			continue
		}
		for _, n := range st.Nodes {
			if n.WorktreePath != "" && (n.WorktreePath == dir || realOr(n.WorktreePath) == real) {
				named = append(named, p)
				break
			}
		}
	}
	return named, unread
}

func madeProject(ws *workspace.Workspace, dir string) (workspace.Project, bool, error) {
	if !gitwork.InMadeRoot(dir) {
		return workspace.Project{}, false, nil
	}
	byID := projectsByID(ws)
	named, unread := recordsNaming(ws, byID, dir)
	switch {
	case len(named) == 1:
		return named[0], true, nil
	case len(named) > 1:
		return workspace.Project{}, false, fmt.Errorf("the records of %d projects name the worktree %s", len(named), dir)
	case unread != nil:
		return workspace.Project{}, false, fmt.Errorf("a project's records can't be read, so Arbor can't tell whose worktree %s is: %w", dir, unread)
	}
	repo := linkedWorktreeRepo(dir)
	if repo == "" {
		return workspace.Project{}, false, nil
	}
	if p, ok, err := ws.ProjectFor(repo); ok || err != nil {
		return p, ok, err
	}
	var found []workspace.Project
	for _, p := range byID {
		if top, _ := workTreeTop(p.Path); top != "" && (top == repo || linkedWorktreeRepo(p.Path) == repo) {
			found = append(found, p)
		}
	}
	if len(found) != 1 {
		return workspace.Project{}, false, nil
	}
	return found[0], true, nil
}
