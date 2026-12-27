package app

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/hooks"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/logview"
	"github.com/michaelnkr808/arbor/internal/machines"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// This file is the person's own palette commands
// (docs/reference/your-commands.md): words of their own in the ":" palette,
// each running a script of theirs on the agent under the cursor.
//
// The idea in plain words: commands.json in Arbor's home (and only there)
// lists them. It is read again each time the ":" line opens, so an edit
// needs no restart, and a broken file only leaves the person's commands out,
// with one line in the palette saying why. A command runs off the UI
// goroutine in the agent's folder, with the agent's facts in ARBOR_*
// variables; Arbor types nothing into the agent. The bottom line says it
// runs, then how it ended, and the daily log keeps what it printed.

// ownMark is the word the palette shows on the person's own commands.
const ownMark = "yours"

// ownCmdState is what the person's commands remember (Model.own).
type ownCmdState struct {
	cmds    []workspace.OwnCommand // as commands.json said when the ":" line last opened
	problem string                 // what that read refused, "" for nothing
	stamp   fileStamp              // the file the last read saw; the same file is not read again
	read    bool                   // the file has been read once
	runner  *ownRunner
}

// fileStamp says which file a read saw: an edit, a new file in its place, a
// change of mode or owner each give another stamp.
type fileStamp struct {
	exists bool
	ino    uint64
	uid    uint32
	size   int64
	mod    time.Time
	mode   os.FileMode
}

// stampOf is the stamp of the file at path now. sure is false when the
// look failed for another reason than a missing file: read it then.
func stampOf(path string) (s fileStamp, sure bool) {
	fi, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return fileStamp{}, true
	}
	if err != nil {
		return fileStamp{}, false
	}
	s = fileStamp{exists: true, size: fi.Size(), mod: fi.ModTime(), mode: fi.Mode()}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return s, false
	}
	s.ino, s.uid = uint64(st.Ino), st.Uid
	return s, true
}

// ownAsk is a command waiting for its y/n, on the ":" line.
type ownAsk struct {
	cmd    workspace.OwnCommand
	arg    string
	target ownTarget
}

// question is the line's text while it asks.
func (a *ownAsk) question() string {
	return "Run " + a.cmd.Name + " " + a.target.shown + "? y/n"
}

// ownCmdMsg is a run that ended: the bottom line's words, and whether its
// daily-log entry could be written.
type ownCmdMsg struct {
	line   string
	logErr error
}

// ownTarget is what a command runs on.
type ownTarget struct {
	key   string // one run of a command at a time per key: the agent's row key, or its project
	shown string // "on NAME" or "for PROJECT"
	dir   string // where it runs

	agent, branch, session, pane, conversation, state string
	project, projectDir                               string
	logProject                                        string // the project name its daily-log entry goes under
}

// ownRunnerOf is the runner, made on first use.
func (m *Model) ownRunnerOf() *ownRunner {
	if m.own.runner == nil {
		m.own.runner = &ownRunner{}
	}
	return m.own.runner
}

// ownLoad reads commands.json again: the ":" line opens. It runs on the UI
// goroutine, and stays well under a frame: an unchanged file costs one stat,
// and a changed one is at most 16 KiB (workspace refuses a larger one) read
// and parsed once. owncmds_test.go measures both.
func (m *Model) ownLoad() {
	if m.ws == nil {
		return
	}
	stamp, sure := stampOf(m.ws.CommandsPath())
	if sure && m.own.read && stamp == m.own.stamp {
		return
	}
	cfg := m.ws.LoadCommands(builtinWord)
	m.own.cmds, m.own.problem, m.own.stamp, m.own.read = cfg.Commands, cfg.Problem, stamp, true
}

// builtinWord is the built-in palette command a person's name clashes with:
// one whose name or other spelling is that name or starts with it ("clos"
// for close, "q" for quit), "" for none. So no typed text is both a
// half-typed built-in and one of the person's commands.
func builtinWord(w string) string {
	if w == "" {
		return ""
	}
	for _, c := range paletteCmds {
		if strings.HasPrefix(c.name, w) || slices.ContainsFunc(c.also, func(a string) bool { return strings.HasPrefix(a, w) }) {
			return c.name
		}
	}
	return ""
}

// ownPaletteCmds are the person's commands as palette words.
func (m *Model) ownPaletteCmds() []paletteCmd {
	out := make([]paletteCmd, 0, len(m.own.cmds))
	for i := range m.own.cmds {
		c := m.own.cmds[i]
		help := ownMark
		if about := ui.OneLine(c.About); about != "" { // no escape or direction characters on the screen
			help += " · " + about
		}
		out = append(out, paletteCmd{name: c.Name, help: help, own: &c})
	}
	return out
}

// runOwn is a person's command typed on the ":" line: the checks, then the
// question when it asks one, else the run.
func (m *Model) runOwn(c workspace.OwnCommand, arg string) tea.Cmd {
	t, why := m.ownTargetFor(c)
	if why != "" {
		m.notice = why
		return nil
	}
	if m.ownRunnerOf().quitting() {
		m.notice = ownQuittingNotice
		return nil
	}
	if m.ownRunnerOf().busy(ownKey(c, t)) {
		m.notice = ownBusy(c, t)
		return nil
	}
	if c.Confirm {
		m.line = lineEdit{kind: common.LineCommand, ask: &ownAsk{cmd: c, arg: arg, target: t}}
		return nil
	}
	return m.ownStart(c, arg, t)
}

// ownAnswer takes the key while a command asks: y runs it, any other key
// leaves it.
func (m *Model) ownAnswer(msg tea.KeyMsg) tea.Cmd {
	a := m.line.ask
	m.line = lineEdit{}
	if msg.String() != "y" {
		m.notice = a.cmd.Name + ": not run"
		return nil
	}
	if !isDir(a.target.dir) {
		m.notice = "Not run: " + ownGone(a.target)
		return nil
	}
	return m.ownStart(a.cmd, a.arg, a.target)
}

func ownKey(c workspace.OwnCommand, t ownTarget) string { return c.Name + "\x00" + t.key }

const ownQuittingNotice = "Not run: Arbor is quitting"

func ownBusy(c workspace.OwnCommand, t ownTarget) string {
	return c.Name + " is already running " + t.shown + "; it never runs twice at once there, so nothing started"
}

// ownStart runs the command: the bottom line says so at once, and the run's
// end comes back as an ownCmdMsg.
func (m *Model) ownStart(c workspace.OwnCommand, arg string, t ownTarget) tea.Cmd {
	r := m.ownRunnerOf()
	key := ownKey(c, t)
	if r.quitting() {
		m.notice = ownQuittingNotice
		return nil
	}
	if !r.claim(key) {
		m.notice = ownBusy(c, t)
		return nil
	}
	m.notice = c.Name + ": running " + t.shown
	ws, home := m.ws, ""
	if ws != nil {
		home = ws.Home()
	}
	return func() tea.Msg {
		if t.branch == "" && t.agent != "" { // a project's command gets no ARBOR_AGENT_ values
			t.branch = gitBranch(t.dir)
		}
		env := ownEnv(hooks.CleanEnv(), ownVars(t, home, arg))
		res := r.run(ownJob{Key: key, Script: c.Run, Dir: t.dir, Env: env, Timeout: c.Timeout})
		line, logText := ownSummary(c, t, res)
		var logErr error
		if ws != nil {
			logErr = ws.AppendOutput(t.logProject, logText, ownLogOutput(res.Out, t.conversation))
		}
		return ownCmdMsg{line: line, logErr: logErr}
	}
}

// handleOwnCmd is a run that ended.
func (m *Model) handleOwnCmd(msg ownCmdMsg) tea.Cmd {
	if msg.line != "" {
		m.notice = msg.line
	}
	if msg.logErr != nil {
		m.logNotice = "Could not write the daily log: " + msg.logErr.Error()
	} else {
		m.logNotice = ""
	}
	return nil
}

// ownCmdsQuit ends every command still running, its whole process group.
// Shutdown calls it (host_tree.go), so it runs on every way out of Arbor that
// reaches Shutdown: q, the window closing (SIGHUP), SIGTERM, an error.
func (m *Model) ownCmdsQuit() {
	if m.own.runner != nil {
		m.own.runner.stop()
	}
}

// ownVarNames are the variables a command gets, in this order.
var ownVarNames = []string{
	"ARBOR_AGENT_NAME", "ARBOR_AGENT_DIR", "ARBOR_AGENT_BRANCH", "ARBOR_AGENT_TMUX_SESSION",
	"ARBOR_AGENT_TMUX_PANE", "ARBOR_AGENT_CONVERSATION", "ARBOR_AGENT_STATE",
	"ARBOR_PROJECT", "ARBOR_PROJECT_DIR", "ARBOR_HOME", "ARBOR_ARG",
}

// ownVars are the values of ownVarNames for a run.
func ownVars(t ownTarget, home, arg string) []string {
	return []string{t.agent, agentDirOf(t), t.branch, t.session, t.pane, t.conversation, t.state,
		t.project, t.projectDir, home, arg}
}

// agentDirOf is ARBOR_AGENT_DIR: the agent's folder, empty when the command
// runs for a project.
func agentDirOf(t ownTarget) string {
	if t.agent == "" {
		return ""
	}
	return t.dir
}

// ownEnv is base (Arbor's environment without the AI key variables, as the
// hooks get it) with the command's variables set, any value base already had
// for them dropped.
func ownEnv(base []string, values []string) []string {
	env := make([]string, 0, len(base)+len(ownVarNames))
	for _, kv := range base {
		name, _, _ := strings.Cut(kv, "=")
		if !slices.Contains(ownVarNames, name) {
			env = append(env, kv)
		}
	}
	for i, name := range ownVarNames {
		env = append(env, name+"="+values[i])
	}
	return env
}

// gitBranch is the branch checked out in dir, "" for none (no repository, a
// detached head, no git).
func gitBranch(dir string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "-C", dir, "symbolic-ref", "--short", "-q", "HEAD")
	cmd.Env = keys.Environ(func(name string) bool { return strings.HasPrefix(name, "GIT_") })
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// ownTargetFor is what a command would run on now, or the true sentence why
// it does not run.
func (m *Model) ownTargetFor(c workspace.OwnCommand) (ownTarget, string) {
	what := ":" + c.Name
	if hider, back := m.listRowHider(); hider != "" {
		thing := "agent"
		if !c.NeedsAgent {
			thing = "project"
		}
		return ownTarget{}, hiddenRow(what, thing, hider, back)
	}
	row, ok := m.agents.CursorRow()
	return m.ownTargetOn(c, row, ok)
}

func (m *Model) listRowHider() (hider, back string) {
	switch {
	case m.pageOpen() || m.view != common.ViewAgents:
		return "this page", "Esc"
	case m.inboxShowing():
		return "the Inbox", "Tab"
	}
	return "", ""
}

func (m *Model) rowShown() bool {
	hider, _ := m.listRowHider()
	return hider == ""
}

func hiddenRow(what, thing, hider, back string) string {
	return what + " works on the " + thing + " under the list's cursor, which " + hider + " hides: " + back + " goes back to the list; check the row there, then type it"
}

func readsCursorRow(word, arg string) bool {
	arg = strings.TrimSpace(arg)
	switch word {
	case "close":
		return arg == ""
	case "autopilot":
		return !strings.EqualFold(arg, "off")
	}
	return true
}

func (m *Model) rowWordHider(word, arg string) (hider, back string) {
	if word == "close" && closeOff(arg) && m.closeUnderWay() {
		return "", ""
	}
	hider, back = m.listRowHider()
	if hider != "" && !m.pageOpen() && m.inboxShowing() && (!readsCursorRow(word, arg) || m.inboxSelectionIsListRow()) {
		return "", ""
	}
	if hider != "" && m.pageOpen() && m.one.overlay == ovPipeline && !m.helpOpen && !m.switcherOpen() && m.pipelineSelectionIsListRow() {
		return "", ""
	}
	return hider, back
}

// ownTargetOn is ownTargetFor with the row under the list's cursor (ok false
// for none).
func (m *Model) ownTargetOn(c workspace.OwnCommand, row agentsview.Row, ok bool) (ownTarget, string) {
	what := ":" + c.Name
	if !ok {
		if c.NeedsAgent {
			return ownTarget{}, "Not run: put the cursor on an agent first (" + what + " runs on the agent under the cursor)"
		}
		return ownTarget{}, "Not run: put the cursor on a project's heading or one of its agents first (" + what + " runs for that project)"
	}
	if row.Remote != nil {
		machine := "another computer"
		if row.Remote.Machine != "" {
			machine = common.CleanLine(row.Remote.Machine, 30)
		}
		return ownTarget{}, "Not run: the cursor is on " + machine + "'s list, and " + what + " runs only on this computer's agents and projects"
	}
	if c.NeedsAgent {
		return m.ownAgentTarget(c, row)
	}
	return m.ownProjectTarget(c)
}

// ownAgentTarget is the agent of a row, or why the command does not run on
// it. A row Arbor keeps for an agent that is not running (paused, or stopped
// by a restart) is fine while Arbor knows its folder.
func (m *Model) ownAgentTarget(c workspace.OwnCommand, row agentsview.Row) (ownTarget, string) {
	what := ":" + c.Name
	if !oneIsAgent(row) {
		if row.Head {
			return ownTarget{}, "Not run: the cursor is on a heading, and " + what + " runs on an agent: put the cursor on one"
		}
		return ownTarget{}, "Not run: put the cursor on an agent first (" + what + " runs on the agent under the cursor)"
	}
	name := common.CleanLine(row.Name, common.MaxTitleRunes)
	if row.ProjectID == agentsview.RecentKey {
		return ownTarget{}, "Not run: " + name + " has ended (Recent keeps a line about it)"
	}
	node := m.ownNode(row)
	t := ownTarget{key: row.Key, shown: "on " + name, agent: name, state: row.State, dir: m.ownAgentDir(row, node)}
	if t.dir == "" {
		return ownTarget{}, "Not run: Arbor does not know which folder " + name + " works in"
	}
	if !isDir(t.dir) {
		return ownTarget{}, "Not run: " + ownGone(t)
	}
	if !row.Worker { // a worker has no pane of its own: its lead's pane shows it
		t.session = row.TmuxName
		switch {
		case row.Session != nil:
			_, t.pane, _, _ = m.agents.ListedProcess(row.Session.ID)
		case programs.IsCodexKey(row.Key):
			t.pane, _, _ = m.agents.AgentIdentity(row.Key, false)
		}
		if !machines.ValidPane(t.pane) {
			t.pane = ""
		}
	}
	if row.Session != nil {
		t.conversation = row.Session.SessionID
	}
	if node != nil {
		if t.conversation == "" {
			t.conversation = node.ResumeID
		}
		t.branch = node.WorktreeBranch
	}
	t.logProject = m.project.Name
	if row.ProjectID != "" {
		if p, ok := m.ownProject(row.ProjectID); ok {
			t.project, t.projectDir, t.logProject = p.Name, p.Path, p.Name
		}
	}
	return t, ""
}

// ownProjectTarget is the project the cursor is in, for a command that needs
// no agent.
func (m *Model) ownProjectTarget(c workspace.OwnCommand) (ownTarget, string) {
	p, ok := m.cursorProject()
	if !ok {
		return ownTarget{}, "Not run: put the cursor on a project's heading or one of its agents first (:" + c.Name + " runs for that project)"
	}
	name := common.CleanLine(p.Name, common.MaxTitleRunes)
	t := ownTarget{key: "project:" + p.ID, shown: "for " + name, dir: p.Path, project: p.Name, projectDir: p.Path, logProject: p.Name}
	if p.Path == "" {
		return ownTarget{}, "Not run: " + name + " has no folder, and :" + c.Name + " runs in its project's folder"
	}
	if !isDir(t.dir) {
		return ownTarget{}, "Not run: " + ownGone(t)
	}
	return t, ""
}

// ownGone is the sentence for a folder that is not there any more.
func ownGone(t ownTarget) string {
	whose := t.project
	if t.agent != "" {
		whose = t.agent
	}
	return whose + "'s folder is gone (" + t.dir + ")"
}

// ownAgentDir is the folder an agent works in: its worktree when it has one,
// "" when Arbor does not know.
func (m *Model) ownAgentDir(row agentsview.Row, node *tree.Node) string {
	switch {
	case row.Outside != nil && row.Outside.Cwd != "":
		return row.Outside.Cwd
	case row.Session != nil:
		if wt := m.agents.WorktreeFor(*row.Session, node); wt != "" && isDir(wt) {
			return wt
		}
		return row.Session.Cwd
	case row.PaneDir != "":
		return row.PaneDir
	case row.Worktree != "":
		return row.Worktree
	case node != nil && node.WorktreePath != "":
		return node.WorktreePath
	case node != nil:
		return node.ClaudeCwd
	}
	return ""
}

// ownNode is the record Arbor keeps for a row's agent, nil for none.
func (m *Model) ownNode(row agentsview.Row) *tree.Node {
	if row.NodeID == "" {
		return nil
	}
	s := m.projectStore
	if id := m.rowProject(row); id != m.project.ID {
		s = m.storeOf(id)
	}
	if s == nil || s.tree == nil {
		return nil
	}
	return s.tree.Get(row.NodeID)
}

// ownProject is a listed project by id.
func (m *Model) ownProject(id string) (workspace.Project, bool) {
	if id == m.project.ID {
		return m.project, true
	}
	if s := m.stores[id]; s != nil {
		return s.proj, true
	}
	if p, ok, err := m.ws.ProjectByID(id); err == nil && ok {
		return p, true
	}
	return workspace.Project{}, false
}

// isDir reports whether path is a folder that is there.
func isDir(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.IsDir()
}

// ownSummary is how a run ended: the bottom line, and the daily log's line.
func ownSummary(c workspace.OwnCommand, t ownTarget, res ownResult) (line, logText string) {
	head := c.Name + " " + t.shown
	if res.ErrStart != nil {
		why := "could not start: " + res.ErrStart.Error()
		return c.Name + ": " + why, head + ": " + why
	}
	var how, say string
	switch {
	case res.TimedOut:
		how = "stopped after " + strconv.Itoa(int(c.Timeout/time.Second)) + " s"
		say = res.Out.lastLine()
	case res.Quit:
		how = "stopped: Arbor quit"
	case res.Err == nil:
		how = "done"
		say = res.Out.firstLine()
	case res.Exit >= 0:
		how = "failed (exit " + strconv.Itoa(res.Exit) + ")"
		say = res.Out.lastLine()
	default:
		how = "failed (" + res.Err.Error() + ")"
		say = res.Out.lastLine()
	}
	line = c.Name + ": " + how
	logText = head + ": " + how
	if res.Out.Total == 0 {
		return line + " (no output)", logText + " (no output)"
	}
	if say != "" {
		line += " · " + common.CleanLine(logview.MaskSecretsExcept(ui.OneLine(ansi.Strip(say)), t.conversation), 120)
	}
	return line + " · whole output in the daily log", logText + ", its output:"
}

// ownLogOutput is a run's output as the daily log keeps it: cut to size
// (its start and its end), escape codes and other control characters taken
// out, anything that looks like a key hidden (logview.MaskSecrets, as the
// hooks' output; it errs on the side of hiding, so a commit id can come out
// hidden too), except the agent's own conversation id, which is shown.
func ownLogOutput(o ownOutput, conversation string) string {
	return logview.MaskSecretsExcept(ui.SafeText(ansi.Strip(o.text())), conversation)
}
