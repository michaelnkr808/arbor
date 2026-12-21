package agentops

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

var processArgv = tmuxdesk.ProcessArgv

type CodexRun struct {
	PID       int
	Exact     bool
	Argv      []string
	Ancestors []int
}

var CodexConversationRuns = func(ctx context.Context, id string) []CodexRun {
	cmd := exec.CommandContext(ctx, "ps", "-ww", "-A", "-o", "pid=,ppid=,args=")
	cmd.Env = psEnv()
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	var runs []CodexRun
	parents := map[int]int{}
	codex := programs.ByProgram(tmuxdesk.ProgramCodex)
	self := os.Getpid()
	for _, line := range strings.Split(string(out), "\n") {
		pid, rest, ok := strings.Cut(strings.TrimSpace(line), " ")
		ppid, rest, ok2 := strings.Cut(strings.TrimSpace(rest), " ")
		n, err := strconv.Atoi(pid)
		p, err2 := strconv.Atoi(ppid)
		if !ok || !ok2 || err != nil || err2 != nil {
			continue
		}
		parents[n] = p
		if n <= 1 || n == self || !strings.Contains(rest, id) {
			continue
		}
		argv, err := processArgv(n)
		switch {
		case err == nil && codex.Resumes(argv, id):
			runs = append(runs, CodexRun{PID: n, Exact: true, Argv: argv})
		case err != nil && codex.MayResume(strings.Fields(rest), id):
			runs = append(runs, CodexRun{PID: n})
		}
	}
	return oneRunPerCopy(runs, parents)
}

func oneRunPerCopy(runs []CodexRun, parents map[int]int) []CodexRun {
	in := map[int]bool{}
	for _, r := range runs {
		in[r.PID] = true
	}
	var kept []CodexRun
	for _, r := range runs {
		under := false
		for p, steps := parents[r.PID], 0; p > 1 && steps < 64 && !under; p, steps = parents[p], steps+1 {
			under = in[p]
		}
		if !under {
			for p, steps := parents[r.PID], 0; p > 1 && steps < 64; p, steps = parents[p], steps+1 {
				r.Ancestors = append(r.Ancestors, p)
			}
			kept = append(kept, r)
		}
	}
	return kept
}

func psEnv() []string {
	env := []string{"LC_ALL=C"}
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "PATH=") {
			env = append(env, kv)
		}
	}
	return env
}

var processFolder = func(ctx context.Context, pid int) string {
	if dir, err := os.Readlink("/proc/" + strconv.Itoa(pid) + "/cwd"); err == nil {
		return dir
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "lsof", "-a", "-p", strconv.Itoa(pid), "-d", "cwd", "-Fn")
	cmd.Env = []string{"LC_ALL=C", "PATH=/bin:/usr/bin:/usr/sbin:/sbin"}
	out, _ := cmd.Output()
	for _, l := range strings.Split(string(out), "\n") {
		if dir, ok := strings.CutPrefix(l, "n"); ok && strings.HasPrefix(dir, "/") {
			return dir
		}
	}
	return ""
}

func codexFolder(argv []string, cwd func() string) string {
	dir := programs.ByProgram(tmuxdesk.ProgramCodex).WorkFolder(argv)
	if filepath.IsAbs(dir) {
		return dir
	}
	at := cwd()
	switch {
	case dir == "":
		return at
	case at == "":
		return ""
	}
	return filepath.Join(at, dir)
}

func codexAlreadyRuns(ctx context.Context, runtime, id string) (string, []CodexRun) {
	if id == "" || !programs.ByRuntime(runtime).IsCodex() {
		return "", nil
	}
	runs := CodexConversationRuns(ctx, id)
	if len(runs) == 0 {
		return "", nil
	}
	return codexRunsWhy(runs, ""), runs
}

func codexRunsWhy(runs []CodexRun, where string) string {
	pids := make([]string, 0, len(runs))
	for _, r := range runs {
		pids = append(pids, strconv.Itoa(r.PID))
	}
	what := "Codex process " + pids[0] + " resumes it"
	if len(pids) > 1 {
		what = "Codex processes " + strings.Join(pids, ", ") + " resume it"
	}
	return ConversationAlreadyRuns + " (" + what + where + "; quit that one first, or look at its row)"
}

type sessionNames struct {
	Names []string
	Clash string
}

type rejoinWant struct {
	Folder string
	Names  sessionNames
}

func ownSession(own sessionNames, session string) bool {
	for _, name := range own.Names {
		if name != "" && (session == name || tmuxdesk.ClashPlainName(session, name) != "") {
			return true
		}
	}
	return own.Clash != "" && session != own.Clash && tmuxdesk.ClashPlainName(session, own.Clash) != ""
}

func ownNames(n *tree.Node) sessionNames {
	own := sessionNames{Names: []string{n.Process.TmuxSession, n.AskedName, n.ClaudeName}}
	if s := n.Process.TmuxSession; n.AskedName == "" && tmuxdesk.PlainName(s) != s {
		own.Clash = tmuxdesk.PlainName(s)
	}
	return own
}

func rejoinPane(ctx context.Context, runs []CodexRun, panes func(context.Context) ([]TmuxPane, error), identify func(context.Context, int) (string, string), want rejoinWant) (tracking.Pane, string) {
	if len(runs) != 1 || !runs[0].Exact {
		return tracking.Pane{}, codexRunsWhy(runs, "")
	}
	run := runs[0]
	var list []TmuxPane
	if panes != nil {
		list, _ = panes(ctx)
	}
	for _, p := range list {
		if p.Pane == "" || p.Session == "" {
			continue
		}
		in := " in pane " + p.Pane + " of " + common.Quoted(p.Session)
		if p.PID != run.PID {
			if slices.Contains(run.Ancestors, p.PID) {
				return tracking.Pane{}, codexRunsWhy(runs, in+", under another program there (Arbor takes back only a codex that is its pane's own process)")
			}
			continue
		}
		if !ownSession(want.Names, p.Session) {
			return tracking.Pane{}, codexRunsWhy(runs, in+", a session that is not under the agent's own name")
		}
		if works := codexFolder(run.Argv, func() string { return processFolder(ctx, run.PID) }); !sameFolder(realOrClean(works), realOrClean(want.Folder)) {
			if works == "" {
				return tracking.Pane{}, codexRunsWhy(runs, in+", in a folder Arbor could not read")
			}
			return tracking.Pane{}, codexRunsWhy(runs, in+", working in "+homeShort(works)+", not in the agent's folder "+homeShort(want.Folder))
		}
		start, server := identify(ctx, run.PID)
		if start == "" {
			return tracking.Pane{}, codexRunsWhy(runs, in+", but Arbor could not read when that process started")
		}
		return tracking.Pane{Server: server, Session: p.Session, ID: p.Pane, First: tracking.Proc{PID: run.PID, Start: start}}, ""
	}
	return tracking.Pane{}, codexRunsWhy(runs, ", and it runs in no pane of Arbor's tmux server")
}

func (m *State) rowTakenWhy(n *tree.Node, pane tracking.Pane) string {
	if pane.ID == "" || pane.First.PID <= 1 {
		return "Arbor does not know its pane"
	}
	probe := *n
	startedAs(&probe, pane.Session)
	for _, o := range m.agentNodes() {
		if o.ID == n.ID || o.Status == tree.StatusKilled {
			continue
		}
		if o.Process.TmuxPane == pane.ID && o.Process.TmuxPID == pane.First.PID || o.Process.TmuxSession == pane.Session || probe.LiveKey != "" && o.LiveKey == probe.LiveKey {
			if bareCodexRow(o) {
				return "where Arbor's last look found a row it has not matched to this agent yet; try w again in a moment"
			}
			return "which is agent " + common.Quoted(agentName(o)) + "'s; quit it there first"
		}
	}
	if !m.host.NameFree(pane.Session, m.host.Project().ID, n.ID) {
		return "a name Arbor can't confirm is free (another agent's record may hold it, or a record could not be read)"
	}
	return ""
}

func bareCodexRow(n *tree.Node) bool {
	return n != nil && n.Type == tree.NodeAgent && programs.ByRuntime(n.AgentRuntime).IsCodex() && !n.Kept && !n.Paused && !n.Outside &&
		n.ResumeID == "" && len(n.ChildrenIDs) == 0 && n.Process.TmuxPane == "" && n.Process.TmuxPID <= 1 && n.WorktreePath == ""
}

func (m *State) pausedOwnerRuns(e AgentEntry, match tracking.Match, followed map[string]bool, polledAt time.Time) *tree.Node {
	k := programs.ByRuntime(e.Runtime)
	if !k.IsCodex() || e.Worker || e.Outside || e.TmuxName == "" || e.ListedPane == "" || e.ListedPanePID <= 1 || e.ListedPaneStart == "" || len(e.ListedPaneArgv) == 0 {
		return nil
	}
	t := m.host.Tree()
	var bare *tree.Node
	switch match.Step {
	case tracking.Make:
	case tracking.Follow:
		if bare = t.Get(match.Node); !bareCodexRow(bare) {
			return nil
		}
	default:
		return nil
	}
	server, known := m.host.TmuxServer()
	if !known || server == "" {
		return nil
	}
	project := m.host.Project().ID
	var hit *tree.Node
	for _, n := range m.agentNodes() {
		if n.Type != tree.NodeAgent || !n.Paused || !n.Kept || n.Outside || n.Status == tree.StatusKilled || followed[n.ID] || n.ResumeID == "" ||
			!programs.ByRuntime(n.AgentRuntime).IsCodex() || !k.Resumes(e.ListedPaneArgv, n.ResumeID) {
			continue
		}
		if hit != nil {
			return nil
		}
		hit = n
	}
	b := m.book()
	if hit == nil || b.stopping[hit.ID] || !polledAt.IsZero() && b.pausedAt[hit.ID].After(polledAt) || m.startClaimed(hit, project) {
		return nil
	}
	if !ownSession(ownNames(hit), e.TmuxName) || !m.host.NameFree(e.TmuxName, project, hit.ID) {
		return nil
	}
	if works := codexFolder(e.ListedPaneArgv, func() string { return e.Worktree }); !sameFolder(realOrClean(works), realOrClean(firstNonEmpty(hit.WorktreePath, hit.ClaudeCwd))) {
		return nil
	}
	pane := tracking.Pane{Server: server, Session: e.TmuxName, ID: e.ListedPane, First: tracking.Proc{PID: e.ListedPanePID, Start: e.ListedPaneStart}}
	for _, o := range m.agentNodes() {
		if o != bare && o.ID != hit.ID && o.Status != tree.StatusKilled &&
			(o.Process.TmuxPane == pane.ID && o.Process.TmuxPID == pane.First.PID || o.Process.TmuxSession == pane.Session) {
			return nil
		}
	}
	if bare != nil {
		m.removeMirror(bare)
	}
	hit.Paused = false
	delete(b.pausedAt, hit.ID)
	delete(b.startedUnder, hit.ID)
	tracking.WriteProcess(hit, tracking.Written{Pane: pane, At: time.Now()})
	hit.ClaudeID, hit.LiveKey = e.ID, e.Key
	_ = t.SetClaudeState(hit.ID, "", tree.StatusIdle)
	m.host.LogEvent("Agent " + common.Quoted(agentName(hit)) + ": the codex in pane " + pane.ID + " of " + common.Quoted(pane.Session) + " resumes its conversation " + hit.ResumeID +
		", so its paused record follows it again")
	return hit
}
