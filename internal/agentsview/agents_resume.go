package agentsview

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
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
	home := m.host.UserHome()
	if runtime == tree.RuntimeCodex {
		thread, _ := CodexResumeThread(codexHome(home), dir)
		if thread == "" {
			return "", errors.New("Arbor could not find a Codex thread that ran in this agent's folder, so it will not resume one")
		}
		return thread, nil
	}
	if id == "" {
		return "", errors.New("Arbor does not know this agent's session id")
	}
	if pid := m.conversationRunning(id); pid != 0 {
		// Two processes would write one transcript.
		return "", errors.New("that conversation is running right now (process " + strconv.Itoa(pid) + "); resuming it would start a second copy writing the same transcript")
	}
	sdir := claudeSessionDir(home, dir)
	if sdir == "" {
		return "", errors.New("Arbor can't find Claude Code's session folder for this agent's worktree")
	}
	if next := latestConversation(sdir, id); next != id {
		if pid := m.conversationRunning(next); pid != 0 {
			return "", errors.New("its conversation went on as " + next + ", which is running right now (process " + strconv.Itoa(pid) + "); resuming it would start a second copy")
		}
		id = next
	}
	if _, err := os.Stat(filepath.Join(sdir, id+".jsonl")); err != nil {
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
	found, _ := filepath.Glob(filepath.Join(home, ".claude", "projects", "*", id+".jsonl"))
	return len(found) > 0
}

// transcriptNowhere reports whether Claude Code provably has no transcript of
// the conversation id in any working folder's session folder: every folder
// was read and none has the file. Any read error is a doubt, and a doubt is
// never taken as "nothing to continue" (a restore would then start fresh and
// leave a real conversation behind).
func transcriptNowhere(home, id string) bool {
	if home == "" || !safeSessionID(id) {
		return false
	}
	root := filepath.Join(home, ".claude", "projects")
	if dir := os.Getenv("CLAUDE_CONFIG_DIR"); dir != "" && filepath.Clean(dir) != filepath.Join(home, ".claude") {
		return false // Claude Code keeps its transcripts somewhere Arbor does not look
	}
	entries, err := os.ReadDir(root)
	if os.IsNotExist(err) {
		// Claude Code makes this folder with the first transcript it keeps.
		// With its own folder there and this one not, it has kept none at all
		// (every agent so far was started and never spoken to).
		info, err := os.Stat(filepath.Join(home, ".claude"))
		return err == nil && info.IsDir()
	}
	if err != nil {
		return false // an unreadable folder is a doubt: maybe Arbor looks in the wrong place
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
// did, the one written to last wins. It returns id itself when nothing went on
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
// (never itself). It reads at most maxFollowHead bytes.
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
		for _, s := range d.Sessions {
			if (s.Via == "clear" || s.Via == "compact") && s.ID != self && safeSessionID(s.ID) {
				out = append(out, s.ID)
			}
		}
		return out
	}
	return nil
}

// ResumeAgent starts a paused agent again, in the folder it worked in,
// continuing its own session (not a copy). id is the Claude
// session id saved at the pause; for Codex it is ignored and the thread is
// found from the folder. The new tmux pane and its process are recorded in the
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
	id, err := m.resumeSession(runtime, id, dir)
	fresh := allowFresh && runtime != tree.RuntimeCodex && errors.Is(err, errNoTranscript)
	if err != nil && !fresh {
		return tmuxdesk.Started{}, false, err
	}
	if fresh {
		id = "" // nothing to continue: a new conversation
	}
	program := programOf(runtime)
	if why := m.tmuxRefusalFor(program); why != "" {
		return tmuxdesk.Started{}, false, errors.New(why)
	}
	// Skip is never turned on by a resume itself, nor taken from anything
	// found by name: only the caller's own record of this very agent says it.
	// NoLeftover: w and :restart stopped the agent's own pane in this tmux
	// server, so a shell left under its name is the owner's: never taken over.
	opts := tmuxdesk.StartOptions{Program: program, Name: tmuxdesk.SanitizeName(name), Dir: dir, Resume: id, SkipPermissions: skip, NoLeftover: true}
	// The project tag is looked up by the name it had (before it may go back
	// to its plain name below).
	if st, ok := m.agents.Started[name]; ok {
		opts.ProjectID = st.ProjectID // its session gets its project's tag again (StartFresh)
	}
	if opts.ProjectID == "" {
		opts.ProjectID = m.projectOfDir(dir) // no record (Arbor was started again): the folder says
	}
	own := ""
	if program == tmuxdesk.ProgramClaude {
		if r, ok := m.roles.get(opts.Name); ok {
			m.giveRoleBack(&opts, r)
			own = r.Name
		}
	}
	opts.Name = m.nameFreer()(opts.Name, true) // its own name, unless another record holds it too (agent-tracking.md, "Names a record keeps")
	had := opts.Name
	m.backToPlainName(&opts) // agents_restore.go
	if program == tmuxdesk.ProgramClaude {
		nameAsAgent(&opts, own) // agents_restore.go: the agent's own name, never an old title
	}
	ctx, cancel := context.WithTimeout(ctx, m.host.StartTimeout()+30*time.Second)
	defer cancel()
	// A leftover shell under its name is reused (tmuxdesk.Desk.RestoreRecorded).
	st, _, err := m.startAgain()(ctx, m.briefedKeeping(opts, before), 0)
	if err != nil {
		return tmuxdesk.Started{}, false, fmt.Errorf("the agent did not start: %w", err)
	}
	m.carryPositions(opts.Dir, had, st.Name)
	m.notes.add(had, startNoted{Name: st.Name, Note: st.Note, Left: st.Left, Why: st.LeftWhy}, true) // taken in by the next poll
	return st, fresh, nil
}
