package agentsview

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/crew"
	"github.com/michaelnkr808/arbor/internal/tokens"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// This file is what the Pipeline page (internal/app/pipeline.go) reads about
// the agents: every project of the list and its live agents, each with the
// folder it works in and, for a crew worker, the branch Claude Code recorded.
//
// The idea in plain words: the page draws each piece of work in the step it
// is in, and a piece of work is found from the agents that sit on a branch of
// their own. Everything here is read from what the list already holds; the
// one file read (which branch a folder has checked out) is BranchOf, which
// the page calls in a command, never while drawing. Nothing here acts on an
// agent.

// PipelineProject is one project of the list, in list order.
type PipelineProject struct {
	ID, Name string
	Dir      string // the project's folder ("" when unknown)
	Lead     string // the lead's name, "" for none
}

// PipelineAgent is one live agent of a project.
type PipelineAgent struct {
	Row  Row
	Lead bool // the project's lead

	StartedBy string
	// Dir is the folder the agent works in ("" when unknown); for a crew
	// worker it is its own worktree ("" when it has none).
	Dir string
	// Branch is the branch when it is known without reading a file: a crew
	// worker's worktree branch, as Claude Code recorded it.
	Branch string
	// NeedsYou is the list's own test (Row.NeedsYou), and for a crew worker
	// a BLOCKED report its lead has not handled yet.
	NeedsYou bool
	Task     string
	Asks     string

	Resting            bool
	Running            bool
	ForWorkers         bool
	OwnWorking         bool
	AsksAt, BlockedAt  time.Time
	Specialist         bool
	Handoff, Recap     string
	HandoffAt, RecapAt time.Time
	Last               string
	Since              time.Time
	Handoffs           []tokens.Handoff
	Passes             []tokens.Handoff
	LastAt             time.Time
	LastSeen           time.Time
	Unread             UnreadWhy
	Transcript         string
}

type PipelineReport struct {
	ProjectID, Name, OwnerKey string
	Task, Branch              string
	At                        time.Time
}

// PipelineFacts is every project of the list (not Other, Recent, Personal
// or another machine's) and its live agents: the agents of the list, and
// each lead's workers that have not finished. Folds are ignored.
func (m *State) PipelineFacts() ([]PipelineProject, []PipelineAgent) {
	var projects []PipelineProject
	known := map[string]bool{}
	var agents []PipelineAgent
	for _, r := range m.agentRowsWith(false) {
		if r.Remote != nil || r.ProjectID == "" || r.ProjectID == RecentKey || r.ProjectID == workspace.PersonalID {
			continue
		}
		if r.Head {
			if known[r.ProjectID] {
				continue
			}
			known[r.ProjectID] = true
			name := m.agents.Projects[r.ProjectID].Name
			if name == "" {
				name = r.Name
			}
			projects = append(projects, PipelineProject{ID: r.ProjectID, Name: name, Dir: m.projectFolder(r.ProjectID), Lead: m.LeadOf(r.ProjectID)})
			continue
		}
		resting := r.Dim && (r.State == "paused" || r.State == StoppedByRestartWords || r.InBackground())
		if !isAgentRow(r) || r.Worker || r.Dim && !resting || strings.HasPrefix(r.Key, "worktree:") {
			continue
		}
		pa := PipelineAgent{Row: r, Lead: m.IsLead(r), Dir: m.agentDir(r), NeedsYou: r.NeedsYou(), Resting: resting}
		if pa.NeedsYou && r.Session != nil {
			pa.Asks = r.Session.Reason
		}
		if pa.NeedsYou && r.Session == nil {
			pa.Asks = r.Asks
		}
		if r.Session != nil {
			pa.OwnWorking = r.Session.State == claudecode.StateWorking
			if _, blocked := m.openBlocked(r.Session.ID); blocked && pa.NeedsYou && r.Session.State != claudecode.StateNeedsYou {
				pa.ForWorkers, pa.Asks = true, ""
			}
		}
		m.pipelineLines(&pa)
		agents = append(agents, pa)
		if r.Session == nil || resting {
			continue
		}
		at := len(agents) - 1
		lead := m.agents.Crews[r.Session.ID]
		for _, w := range lead.Workers {
			if workerFinished(w) {
				continue
			}
			wr := m.workerRow(r, w)
			wr.ProjectID = r.ProjectID
			wa := PipelineAgent{Row: wr, Dir: w.WorktreePath, Branch: w.WorktreeBranch, NeedsYou: wr.Warn && wr.Rank == RankNeedsYou, Task: w.Description, Since: w.Report.At, Transcript: w.Transcript}
			if wa.Since.IsZero() {
				wa.Since = w.Started
			}
			wa.Running = !wa.NeedsYou && w.Report.Status == crew.ReportNone && workerRunning(w)
			if w.Report.Status == crew.ReportBlocked {
				wa.Asks, wa.AsksAt = w.Report.Question, w.Report.At
				if wa.Asks == "" {
					wa.Asks = "BLOCKED: " + w.Description
				}
			}
			if wa.NeedsYou && !w.Report.At.IsZero() && (agents[at].BlockedAt.IsZero() || w.Report.At.Before(agents[at].BlockedAt)) {
				agents[at].BlockedAt = w.Report.At
			}
			agents = append(agents, wa)
		}
	}
	m.pipelineStarters(agents)
	return projects, agents
}

func (m *State) pipelineStarters(agents []PipelineAgent) {
	for i := range agents {
		parent, ok := m.workerParentOf(agents[i].Row)
		if !ok {
			continue
		}
		for _, s := range agents {
			if s.Row.ProjectID != agents[i].Row.ProjectID || !m.rowCalled(s.Row, parent) {
				continue
			}
			if _, worker := m.workerParentOf(s.Row); !worker {
				agents[i].StartedBy = s.Row.Key
				break
			}
		}
	}
}

func (m *State) pipelineLines(pa *PipelineAgent) {
	key := pa.Row.Key
	pa.Specialist = m.IsSpecialist(pa.Row)
	pa.Last, pa.LastAt = m.agents.Last[key], m.agents.LastAt[key]
	pa.LastSeen = m.agents.lastSeen[key].at
	pa.Unread = m.agents.Unread[key]
	if m.agents.Last == nil {
		pa.Unread = UnreadLater
	}
	pa.Since = m.agents.Since[key].At
	pa.Passes = m.passesOf(pa.Row)
	up, ok := m.agents.CatchUps[key]
	if !ok {
		return
	}
	pa.Handoffs = append([]tokens.Handoff(nil), up.Handoffs...)
	if len(up.Handoffs) > 0 {
		h := newestHandoff(up.Handoffs)
		arrow := "← from "
		if h.Out {
			arrow = "→ to "
		}
		pa.Handoff, pa.HandoffAt = arrow+h.Other, h.At
		if h.Text != "" {
			pa.Handoff += ": " + h.Text
		}
	}
	if up.Recap != "" && !up.RecapStale {
		pa.Recap, pa.RecapAt = up.Recap, up.RecapAt
	}
}

type WorkerSaid struct {
	Text string
	At   time.Time
}

func ReadWorkersSaid(cache *tokens.Cache, transcripts map[string]string) map[string]WorkerSaid {
	out, paths := map[string]WorkerSaid{}, map[string]bool{}
	for key, path := range transcripts {
		paths[path] = true
		if text, at, ok := cache.Said(path, tokens.LastClaudeSaid); ok {
			out[key] = WorkerSaid{Text: clipLast(text), At: at}
		}
	}
	cache.Keep(paths, nil)
	return out
}

func (m *State) PipelineSpecialists(projectID string) []string {
	p := m.agents.Projects[projectID]
	if p.Lead == "" {
		return nil
	}
	return append([]string(nil), p.Specialists...)
}

func (m *State) PipelineReports() []PipelineReport {
	var out []PipelineReport
	for _, r := range m.agentRowsWith(false) {
		if r.Remote != nil || r.Session == nil || r.Head || r.Worker || r.ProjectID == "" || r.ProjectID == RecentKey || r.ProjectID == workspace.PersonalID || !isAgentRow(r) {
			continue
		}
		for _, w := range m.agents.Crews[r.Session.ID].Workers {
			if w.Report.Status != crew.ReportDone || w.Report.At.IsZero() {
				continue
			}
			out = append(out, PipelineReport{ProjectID: r.ProjectID, Name: workerName(w), OwnerKey: r.Key, Task: w.Description, Branch: w.WorktreeBranch, At: w.Report.At})
		}
	}
	return out
}

// BranchOf is the branch the folder dir is in has checked out, and the top of
// that work tree. branch is "" for the main work tree of a repository (the
// project folder itself), a detached HEAD, or a folder in no repository (top
// is "" then too); detached is true for a linked worktree on a detached HEAD
// (a worktree of its own, but on no branch). It reads two small files, never
// runs git, and may be called from any goroutine.
func BranchOf(dir string) (branch, top string, detached bool) {
	if dir == "" || !filepath.IsAbs(dir) {
		return "", "", false
	}
	top, dotgit := workTreeTop(dir)
	if top == "" {
		return "", "", false
	}
	gitdir := linkedWorktreeGitdir(dotgit)
	if gitdir == "" {
		return "", top, false // the main work tree: no branch of its own
	}
	if !filepath.IsAbs(gitdir) {
		gitdir = filepath.Join(top, gitdir)
	}
	head := strings.TrimSpace(readSmallFile(filepath.Join(gitdir, "HEAD")))
	if b, ok := strings.CutPrefix(head, "ref: refs/heads/"); ok && b != "" {
		return b, top, false
	}
	return "", top, head != ""
}

// InRepository reports whether dir is in a git work tree. It reads the file
// system only, like BranchOf.
func InRepository(dir string) bool {
	if dir == "" || !filepath.IsAbs(dir) {
		return false
	}
	top, _ := workTreeTop(dir)
	return top != ""
}

// PointAtPipelineAgent puts the list's cursor on the agent with this row key,
// the way PointAtAgent does; for a crew worker (leadKey set) its lead's
// workers line is opened first so the worker has a row. It shows nothing and
// types nothing. It reports whether the cursor is on that row now.
func (m *State) PointAtPipelineAgent(key, leadKey string) bool {
	if leadKey != "" {
		if m.agents.CrewOpen == nil {
			m.agents.CrewOpen = map[string]bool{}
		}
		m.agents.CrewOpen[leadKey] = true
	}
	return m.PointAtAgent(key)
}

func gitDirsOf(dir string) (gitdir, common string) {
	if dir == "" || !filepath.IsAbs(dir) {
		return "", ""
	}
	top, dotgit := workTreeTop(dir)
	if top == "" {
		return "", ""
	}
	gitdir = dotgit
	if g := linkedWorktreeGitdir(dotgit); g != "" {
		if !filepath.IsAbs(g) {
			g = filepath.Join(top, g)
		}
		gitdir = g
	}
	common = gitdir
	if c := strings.TrimSpace(readSmallFile(filepath.Join(gitdir, "commondir"))); c != "" {
		if !filepath.IsAbs(c) {
			c = filepath.Join(gitdir, c)
		}
		common = c
	}
	return gitdir, common
}

func HeadOf(dir string) string {
	gitdir, common := gitDirsOf(dir)
	if gitdir == "" {
		return ""
	}
	head := strings.TrimSpace(readSmallFile(filepath.Join(gitdir, "HEAD")))
	ref, isRef := strings.CutPrefix(head, "ref: ")
	if !isRef {
		return fullCommit(head)
	}
	if !strings.HasPrefix(ref, "refs/heads/") || strings.Contains(ref, "..") {
		return ""
	}
	if oid := fullCommit(strings.TrimSpace(readSmallFile(filepath.Join(common, filepath.FromSlash(ref))))); oid != "" {
		return oid
	}
	for _, line := range strings.Split(readPackedRefs(filepath.Join(common, "packed-refs")), "\n") {
		if oid, name, ok := strings.Cut(strings.TrimSpace(line), " "); ok && name == ref {
			return fullCommit(oid)
		}
	}
	return ""
}

const maxPackedRefs = 4 << 20

func readPackedRefs(path string) string {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxPackedRefs {
		return ""
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(data)
}

func fullCommit(s string) string {
	if len(s) != 40 {
		return ""
	}
	for i := 0; i < len(s); i++ {
		if c := s[i]; !('0' <= c && c <= '9' || 'a' <= c && c <= 'f') {
			return ""
		}
	}
	return s
}
