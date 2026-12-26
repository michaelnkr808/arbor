package agentsview

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/michaelnkr808/arbor/internal/agycli"
	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/codexcli"
	"github.com/michaelnkr808/arbor/internal/musecli"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// resumeSession says which session to continue for an agent paused in dir, or
// why it can't be resumed. It only accepts a session that provably belongs to
// that folder: a Codex thread is found from the folder itself (its recorded
// cwd is the folder), and a Claude session must have its transcript in the
// folder's own Claude project directory. A saved id that points at some other
// conversation (an owner's agent that shared a tmux name) is refused.
//
// A Claude conversation Arbor saved may have gone on since as another one: a
// /clear (or a compaction) starts a new conversation, and Arbor only sees that
// while the agent's project is open. Claude Code writes in the new transcript
// which conversation it came from, so the saved id is followed forward to the
// newest conversation of that line in the same folder (latestConversation).
func (m *State) resumeSession(runtime, id, dir string) (string, error) {
	return m.resumeConversation(runtime, id, dir, false, nil)
}

// resumeConversation is resumeSession; reported says id is the conversation
// the agent's own process reported (tmuxdesk.WithReported), which needs only
// its file in Codex's folder with dir as its folder.
type foundOnDisk struct {
	since time.Time
	ended []string
}

func (m *State) resumeConversation(runtime, id, dir string, reported bool, found *foundOnDisk) (string, error) {
	home := m.host.UserHome()
	switch k := programs.ByRuntime(runtime); {
	case reported && k.Learns(programs.ConversationReported):
		if id == "" || !codexcli.Kept(codexHome(home), id, dir) {
			return "", errors.New(codexcli.Missing.Refusal(k.Name, id))
		}
		return id, nil
	case k.Learns(programs.ConversationOwnFolder):
		if id == "" {
			return "", errors.New("Arbor doesn't know which " + k.Name + " conversation this agent is in, so it will not guess one")
		}
		if k.IsMuse() {
			if why := musecli.Refusal(musecli.DataDir(home), id, dir, 0, musecli.Host()); why != "" {
				return "", errors.New(why)
			}
			return id, nil
		}
		if k.IsAntigravity() {
			if why := agycli.StandingOf(agycli.Home(home), id, dir).Refusal(k.Name, id); why != "" {
				return "", errors.New(why)
			}
			return id, nil
		}
		since, ended := m.roles.learnedSince(id, dir), m.roles.learnedEnded(id, dir)
		if found != nil {
			since, ended = found.since, found.ended
		}
		if why := codexcli.StandingOf(codexHome(home), id, dir, since, ended...).Refusal(k.Name, id); why != "" {
			return "", errors.New(why)
		}
		return id, nil
	case k.Learns(programs.ConversationNamed):
		if !tmuxdesk.NamedSessionID(k, id) {
			return "", errors.New(tracking.NamedUnknown(&tree.Node{AgentRuntime: k.Runtime}))
		}
		return id, nil
	case !k.IsClaudeCode():
		return "", errors.New(k.Rule(programs.Pause).Reason) // never resumed as a Claude conversation
	}
	if id == "" {
		return "", errors.New("Arbor does not know this agent's session id")
	}
	if pid := m.conversationRunning(id); pid != 0 {
		// Two processes would write one transcript.
		if why := m.runsBehind(pid); why != "" {
			return "", errors.New(why)
		}
		return "", errors.New("that conversation is running right now (process " + strconv.Itoa(pid) + "); resuming it would start a second copy writing the same transcript")
	}
	sdirs := claudeSessionDirs(home, dir)
	if len(sdirs) == 0 {
		return "", errors.New("Arbor can't find Claude Code's session folder for this agent's worktree")
	}
	sdir := sessionDirHolding(sdirs, id)
	if next := latestConversation(sdir, id); next != id {
		if pid := m.conversationRunning(next); pid != 0 {
			if why := m.runsBehind(pid); why != "" {
				return "", errors.New(why)
			}
			return "", errors.New("its conversation went on as " + next + ", which is running right now (process " + strconv.Itoa(pid) + "); resuming it would start a second copy")
		}
		id = next
		sdir = sessionDirHolding(sdirs, id)
	}
	if _, err := os.Stat(filepath.Join(sdir, id+".jsonl")); err != nil {
		if why := claudecode.ConfigDirDoubt(home); why != "" && os.IsNotExist(err) && !transcriptAnywhere(home, id) {
			return "", errors.New("Arbor can't tell whether Claude Code has a transcript of that conversation, so it did not resume it: " + why)
		}
		if os.IsNotExist(err) && transcriptNowhere(home, id) {
			return "", errNoTranscript
		}
		if !transcriptAnywhere(home, id) {
			return "", errors.New("Arbor couldn't read whether Claude Code has a transcript of that conversation, so it did not resume it")
		}
		return "", errors.New("the saved session does not belong to this agent's folder, so Arbor will not resume it")
	}
	return id, nil
}

// transcriptAnywhere reports whether Claude Code has a transcript of the
// conversation id in any working folder's session folder.
func transcriptAnywhere(home, id string) bool {
	if home == "" || !safeSessionID(id) {
		return false
	}
	for _, root := range claudecode.ProjectsDirs(home) {
		if found, _ := filepath.Glob(filepath.Join(root, "*", id+".jsonl")); len(found) > 0 {
			return true
		}
	}
	return false
}

// transcriptNowhere reports whether Claude Code provably has no transcript of
// the conversation id in any working folder's session folder: every folder
// was read and none has the file. Any read error is a doubt, and a doubt is
// never taken as "nothing to continue" (a restore would then start fresh and
// leave a real conversation behind).
func transcriptNowhere(home, id string) bool {
	if home == "" || !safeSessionID(id) || claudecode.ConfigDirDoubt(home) != "" {
		return false
	}
	config := claudecode.ConfigDir(home)
	def := filepath.Join(home, ".claude")
	if filepath.Clean(config) != def && !noTranscriptIn(filepath.Join(def, "projects"), id) {
		return false
	}
	root := filepath.Join(config, "projects")
	if _, err := os.ReadDir(root); os.IsNotExist(err) {
		if filepath.Clean(config) != def {
			return false
		}
		info, err := os.Stat(config)
		return err == nil && info.IsDir()
	}
	return noTranscriptIn(root, id)
}

func noTranscriptIn(root, id string) bool {
	entries, err := os.ReadDir(root)
	if os.IsNotExist(err) {
		return true
	}
	if err != nil {
		return false
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if _, err := os.Lstat(filepath.Join(root, e.Name(), id+".jsonl")); !os.IsNotExist(err) {
			return false
		}
	}
	return true
}

// safeSessionID reports whether id can be used in a file name: letters,
// digits and dashes only (a Claude Code session id is a UUID).
func safeSessionID(id string) bool {
	if id == "" || len(id) > 100 {
		return false
	}
	for _, c := range id {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-') {
			return false
		}
	}
	return true
}

// Limits on following a conversation forward, so a folder with very many or
// very strange transcripts can't make it slow.
const (
	maxFollowFiles = 2000     // transcripts looked at in one folder
	maxFollowHead  = 64 << 10 // bytes read from the start of each
	maxFollowLines = 40       // lines read from the start of each
	maxFollowSteps = 100      // conversations followed in a row
)

// derivedFrom is the line Claude Code writes near the top of a transcript that
// continues another conversation: which one, and how ("clear", "compact",
// "resume", ...).
type derivedFrom struct {
	Type      string `json:"type"`
	SessionID string `json:"sessionId"`
	Sessions  []struct {
		ID  string `json:"id"`
		Via string `json:"via"`
	} `json:"sessions"`
}

// latestConversation follows conversation id forward in Claude Code's session
// folder sdir: a transcript whose derived-from line says it came from id by a
// /clear or a compaction is where the conversation went on. When more than one
// did, the one written to last wins. A transcript that ends by naming the
// conversation it went on in (a move to the background) is followed there. It returns id itself when nothing went on
// from it. Only the first lines of each transcript are read.
func latestConversation(sdir, id string) string {
	if !safeSessionID(id) {
		return id
	}
	entries, err := os.ReadDir(sdir)
	if err != nil {
		return id
	}
	type next struct {
		id   string
		when time.Time
	}
	after := map[string][]next{} // conversation -> the ones that went on from it
	looked := 0
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".jsonl") || !e.Type().IsRegular() {
			continue
		}
		if looked++; looked > maxFollowFiles {
			break
		}
		self := strings.TrimSuffix(name, ".jsonl")
		info, err := e.Info()
		if err != nil {
			continue
		}
		for _, from := range transcriptOrigins(filepath.Join(sdir, name), self) {
			after[from] = append(after[from], next{self, info.ModTime()})
		}
	}
	seen := map[string]bool{id: true}
	for step := 0; step < maxFollowSteps; step++ {
		if went, _ := wentOn.file(filepath.Join(sdir, id+".jsonl")); went != "" && !seen[went] && safeSessionID(went) {
			if _, err := os.Stat(filepath.Join(sdir, went+".jsonl")); err == nil {
				id = went
				seen[id] = true
				continue
			}
		}
		var best *next
		for i, n := range after[id] {
			if !seen[n.id] && (best == nil || n.when.After(best.when)) {
				best = &after[id][i]
			}
		}
		if best == nil {
			return id
		}
		id = best.id
		seen[id] = true
	}
	return id
}

// transcriptOrigins reads the derived-from line near the top of a transcript
// and returns the conversations it went on from by a /clear or a compaction
// (never itself, nor one it is a copy of). It reads at most maxFollowHead bytes.
func transcriptOrigins(path, self string) []string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	sc := bufio.NewScanner(io.LimitReader(f, maxFollowHead))
	sc.Buffer(make([]byte, 0, 16<<10), maxFollowHead)
	for i := 0; i < maxFollowLines && sc.Scan(); i++ {
		line := sc.Bytes()
		if !strings.Contains(string(line), `"derived-from"`) {
			continue
		}
		var d derivedFrom
		if json.Unmarshal(line, &d) != nil || d.Type != "derived-from" || (d.SessionID != "" && d.SessionID != self) {
			return nil
		}
		var out []string
		copied := map[string]bool{}
		for _, s := range d.Sessions {
			copied[s.ID] = copied[s.ID] || s.Via == "fork"
		}
		for _, s := range d.Sessions {
			if (s.Via == "clear" || s.Via == "compact") && s.ID != self && !copied[s.ID] && safeSessionID(s.ID) {
				out = append(out, s.ID)
			}
		}
		return out
	}
	return nil
}

// ResumeAgent starts a paused agent again, in the folder it worked in,
// continuing its own session (not a copy). id is the conversation saved on
// its record (a Claude session id, a Codex thread id), checked against its
// program's own files before it is used. The new tmux pane and its process are recorded in the
// result, so the agent can later be told apart from another one that reuses
// its name. skip is whether Arbor started this very agent with the
// permission prompts skipped, as the caller's own record of it says (its
// node); it is never looked up by name, since another agent may have had the
// name.
func (m *State) ResumeAgent(ctx context.Context, runtime, id, dir, name string, skip bool) (tmuxdesk.Started, error) {
	st, _, err := m.resumeAgent(ctx, runtime, id, dir, name, false, skip)
	return st, err
}

// ResumePaused is w on a paused agent: ResumeAgent, except that a Claude agent
// whose conversation provably has no transcript (paused before anyone spoke to
// it) starts fresh, with everything else as recorded, rather than staying
// paused for good: there is nothing to continue and nothing to lose. fresh
// says it did. Any doubt about the transcript refuses as before.
func (m *State) ResumePaused(ctx context.Context, runtime, id, dir, name string, skip bool) (st tmuxdesk.Started, fresh bool, err error) {
	return m.resumeAgent(ctx, runtime, id, dir, name, true, skip)
}

// resumeAgent is ResumeAgent, and ResumePaused when allowFresh is set.
func (m *State) resumeAgent(ctx context.Context, runtime, id, dir, name string, allowFresh, skip bool) (tmuxdesk.Started, bool, error) {
	before := id // the conversation a /clear may have gone on from
	id, err := m.resumeConversation(runtime, id, dir, id != "" && tmuxdesk.Reported(ctx) == id, nil)
	fresh := allowFresh && programs.ByRuntime(runtime).IsClaudeCode() && errors.Is(err, errNoTranscript)
	if err != nil && !fresh {
		return tmuxdesk.Started{}, false, tmuxdesk.NothingStarted(err)
	}
	if fresh {
		id = "" // nothing to continue: a new conversation
	}
	program := programOf(runtime)
	if why := m.tmuxRefusalFor(program); why != "" {
		return tmuxdesk.Started{}, false, tmuxdesk.NothingStarted(errors.New(why))
	}
	// Skip is never turned on by a resume itself, nor taken from anything
	// found by name: only the caller's own record of this very agent says it.
	// NoLeftover: :restart, and w on the server it paused on, stopped its own
	// pane there, so a shell under its name is the owner's: never taken over.
	opts := tmuxdesk.StartOptions{Program: program, Name: tmuxdesk.SanitizeName(name), Dir: dir, Resume: id, SkipPermissions: skip, NoLeftover: true}
	// The project tag is looked up by the name it had (before it may go back
	// to its plain name below).
	if st, ok := m.agents.Started[name]; ok {
		opts.ProjectID = st.ProjectID // its session gets its project's tag again (StartFresh)
	}
	if opts.ProjectID == "" {
		opts.ProjectID = m.projectOfDir(dir) // no record (Arbor was started again): the folder says
	}
	if opts.ProjectID == "" {
		opts.ProjectID = m.roles.projectOfSession(opts.Name, id)
	}
	named, oldPID, same := opts.Name, 0, false
	if allowFresh {
		pid, moved, onIt := m.roles.pausedServer(opts.ProjectID, opts.Name)
		if moved {
			opts.NoLeftover, oldPID = false, pid
		}
		same = onIt
	}
	own, lost := "", ""
	if program == tmuxdesk.ProgramClaude {
		r, ok := m.roles.get(opts.Name)
		if l, given := tracking.LaunchedIn(ctx); given {
			r, ok = roleRecordOf(l, opts.ProjectID), true
		}
		if ok {
			lost = m.giveRoleBack(&opts, r)
			ctx = m.modelNow(ctx, &opts, r.Role, r.ModelFrom, r.Shown)
			own = r.Name
		}
	} else {
		r, _ := m.roles.get(opts.Name)
		launchBack(&opts, r.Model, r.Effort)
		m.openCodeIdentityBack(&opts, r.Role, r.ModelFrom)
		ctx = m.modelNow(ctx, &opts, r.Role, r.ModelFrom, r.Shown)
	}
	m.keepRecordedMode(&opts, id, dir)
	m.barSkip(ctx, &opts, lost)
	asked, self := m.ownRecord(opts.ProjectID, opts.Name)                                // its project's record, under the name it had, before it may change
	opts.Name = m.nameFreerAsked()(opts.Name, asked, startOwnerOf(opts.ProjectID, self)) // its own name, unless another record holds it too (agent-tracking.md, "Names a record keeps")
	had := opts.Name
	m.backToPlainName(&opts, asked, self) // agents_restore.go
	m.givenNamesAgain(&opts, asked, self)
	if program == tmuxdesk.ProgramClaude {
		nameAsAgent(&opts, own) // agents_restore.go: the agent's own name, never an old title
	}
	ctx, cancel := context.WithTimeout(ctx, m.host.StartTimeout()+30*time.Second)
	defer cancel()
	// A leftover shell under its name is reused (tmuxdesk.Desk.RestoreRecorded).
	pos := m.handedAgain(ctx, programs.ByRuntime(runtime), id, fresh)
	briefedOpts, left := m.briefedAgain(opts, pos, before)
	if fresh || program != tmuxdesk.ProgramClaude || !opts.NoLeftover {
		ctx = tmuxdesk.WithoutAttempt(ctx)
	}
	st, _, err := m.startAgain()(linesOnly(ctx, opts, briefedOpts), briefedOpts, oldPID)
	if err != nil {
		return tmuxdesk.Started{}, false, startFailed(err)
	}
	toldAgain(ctx, pos)
	m.holdRulesLeft(st.Pane, st.PID, left)
	m.carryPositions(opts.Dir, had, st.Name)
	m.tellAgain(opts, st, had, named)
	m.notes.add(had, notedOf(st), true) // taken in by the next poll
	m.notes.because(st.Name, renamedWhy(named, had, opts, st.Name, same))
	return st, fresh, nil
}

// launchBack gives a start again of an agent of a program other than Claude
// Code what its record says it was started with: its model, its effort when
// the program has that level, and the program's own sandbox unless its
// permission prompts were skipped (as the c picker starts it).
func launchBack(opts *tmuxdesk.StartOptions, model, effort string) {
	l := programs.ByProgram(opts.Program).Launch()
	opts.Model = model
	if slices.Contains(l.Efforts, effort) {
		opts.Effort = effort
	}
	if !opts.SkipPermissions {
		opts.Sandbox = l.AskSandbox
	}
}

func renamedWhy(named, had string, o tmuxdesk.StartOptions, landed string, same bool) string {
	switch {
	case landed == "" || landed == named:
		return ""
	case o.Again != "" && landed == o.Name:
		return ""
	case had != named:
		return "another agent's record keeps the name " + named
	case o.NoLeftover && !same:
		return "a tmux session named " + named + " is already there, so Arbor left it alone"
	case o.NoLeftover:
		return "a tmux session named " + named + " is already there; Arbor stopped " + named + " itself, so that session is not a restart's leftover and Arbor left it alone"
	}
	return "a tmux session named " + named + " is already there and isn't provably the empty shell a restart leaves, so Arbor left it alone"
}

func unknownNamed(n *tree.Node) bool {
	k := programs.ByRuntime(n.AgentRuntime)
	return k.Learns(programs.ConversationNamed) && !tmuxdesk.NamedSessionID(k, n.ResumeID)
}
