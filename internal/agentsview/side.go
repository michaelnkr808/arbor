package agentsview

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/crew"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

// This file is what an agent fold needs from the Agents view: a way
// to type a summary into an agent by its row key, and a way to find what a
// fold may open with (the agent's session to fork, or the end of its
// transcript as text). Nothing here writes to a transcript or under
// ~/.claude or ~/.codex; the files are only read.

// SendToAgent types prefix+text into the agent with the row key (a Claude Code
// session "claude:<id>" or a Codex agent "codex:<tmux name>"). It is the same
// path as every reply: the target is worked out from the poll (answerTargetFor),
// refused for Arbor's own pane or one shown beside Arbor, and tmuxdesk's Reply
// looks at the screen before and after the paste. An agent shown beside Arbor
// is typed into too: tmuxdesk's checks accept its pane by its @arbor-origin
// mark (a fold's summary must reach a parent the owner is looking at). The
// bool is false when it was refused (the notice says why); true means the
// send has started, and its result arrives as a ReplyDoneMsg like any reply.
func (m *State) SendToAgent(key, prefix, text string) (tea.Cmd, bool) {
	resolve := func() (answerTarget, string) { return m.targetForKey(key) }
	t, why := resolve()
	if why != "" {
		m.host.SetNotice(why)
		return nil, false
	}
	if why := tmuxdesk.ReplyPrefixProblem(prefix + text); why != "" {
		m.host.SetNotice("The reply " + why)
		return nil, false
	}
	cmd := m.sendResolved(t, resolve, prefix+text, false)
	return cmd, cmd != nil
}

// targetForKey is the pane an agent row key can be typed into, or the reason it
// can't be. Unlike the reply box (r), it does not refuse an agent shown beside
// Arbor: nobody types this text by hand, so "type in it directly" is no answer.
func (m *State) targetForKey(key string) (answerTarget, string) {
	switch {
	case strings.HasPrefix(key, "claude:"):
		s := m.sessionByID(strings.TrimPrefix(key, "claude:"))
		if s == nil {
			return answerTarget{}, "That agent is gone already"
		}
		return m.answerTargetFor(Row{Session: s, TmuxName: m.tmuxNameOf(s.ID)})
	case strings.HasPrefix(key, "codex:"):
		name := strings.TrimPrefix(key, "codex:")
		return m.answerTargetFor(Row{Runtime: runtimeCodex, TmuxName: name})
	}
	return answerTarget{}, "Arbor can't type into that agent"
}

// SideSource is what a fold of an agent can open with.
type SideSource struct {
	// Folder and ListedPane are where the listing says the agent runs and in which
	// tmux pane, for every runtime (Dir and Pane above are Codex only). Pause
	// compares them with what Arbor recorded.
	Folder, ListedPane string
	// Fork is the session (Claude Code) or thread (Codex) id to fork headlessly,
	// "" when there is none to fork (a crew worker, or an id Arbor can't find).
	Fork string
	// Tail is the end of the agent's transcript as plain text, at most maxTail
	// characters ("" when there is no transcript to read). It is the opening
	// context where forking is not possible.
	Tail string
	// Dir is the folder the agent runs in (a Codex fork runs there with -C, so its
	// thread is not recorded under Arbor's own folder); Pane is the tmux pane id
	// of a Codex agent, which together with Fork identifies this very agent.
	Dir  string
	Pane string
}

// AgentIdentity says which agent is under a Codex row key right now: its pane
// id, and (only when withThread, since that reads files) its thread id. ok is
// false when no such agent is listed. A fold compares it with what it
// recorded, so a new agent that reuses a tmux name is not taken for the old one.
func (m *State) AgentIdentity(key string, withThread bool) (pane, thread string, ok bool) {
	name, isCodex := strings.CutPrefix(key, "codex:")
	if !isCodex {
		return "", "", false
	}
	for _, p := range m.agents.CodexPanes {
		if p.Name == name && p.PaneID != "" {
			if withThread {
				thread, _ = CodexThread(codexHome(m.host.UserHome()), p.Path)
			}
			return p.PaneID, thread, true
		}
	}
	return "", "", false
}

// SideSource finds the opening context for a fold of the agent with the
// row key: "claude:<id>", "codex:<tmux name>" or "worker:<lead id>:<worker id>".
func (m *State) SideSource(key string, maxTail int) SideSource {
	home := m.host.UserHome()
	switch {
	case strings.HasPrefix(key, "claude:"):
		s := m.sessionByID(strings.TrimPrefix(key, "claude:"))
		if s == nil {
			return SideSource{}
		}
		path := ""
		if dir := claudeSessionDir(home, s.Cwd); dir != "" && s.SessionID != "" {
			path = filepath.Join(dir, s.SessionID+".jsonl")
		}
		return SideSource{Fork: s.SessionID, Tail: TranscriptTail(path, maxTail), Folder: s.Cwd, ListedPane: m.agents.TmuxPanes[s.ID]}
	case strings.HasPrefix(key, "worker:"):
		rest := strings.TrimPrefix(key, "worker:")
		leadID, workerID, ok := strings.Cut(rest, ":")
		s := m.sessionByID(leadID)
		if !ok || s == nil || s.SessionID == "" || workerID == "" || strings.ContainsAny(workerID, `/\`) {
			return SideSource{}
		}
		dir := claudeSessionDir(home, s.Cwd)
		if dir == "" {
			return SideSource{}
		}
		return SideSource{Tail: TranscriptTail(filepath.Join(dir, s.SessionID, "subagents", "agent-"+workerID+".jsonl"), maxTail)}
	case strings.HasPrefix(key, "codex:"):
		name := strings.TrimPrefix(key, "codex:")
		for _, p := range m.agents.CodexPanes {
			if p.Name == name {
				id, path := CodexThread(codexHome(home), p.Path)
				return SideSource{Fork: id, Tail: TranscriptTail(path, maxTail), Dir: p.Path, Pane: p.PaneID, Folder: p.Path, ListedPane: p.PaneID}
			}
		}
	}
	return SideSource{}
}

// ---- finding the files (read only) ----

// claudeSessionDir is Claude Code's folder for the sessions of a working
// folder: <home>/.claude/projects/<slug>. It is "" when the home or the folder
// is unknown. A very long folder name (which Claude Code cuts and hashes) is
// not found this way, so such an agent just has no transcript to read.
func claudeSessionDir(home, cwd string) string {
	if home == "" || cwd == "" {
		return ""
	}
	real := cwd
	if resolved, err := filepath.EvalSymlinks(cwd); err == nil {
		real = resolved
	}
	return filepath.Join(home, ".claude", "projects", crew.Slug(real))
}

// codexHome is where Codex keeps its threads: $CODEX_HOME, else <home>/.codex.
func codexHome(home string) string {
	if h := os.Getenv("CODEX_HOME"); h != "" {
		return h
	}
	if home == "" {
		return ""
	}
	return filepath.Join(home, ".codex")
}

// maxCodexFiles is how many of the newest Codex thread files CodexThread looks
// at; the agent being asked about is a recent one.
const maxCodexFiles = 60

// CodexThread finds the newest interactive Codex thread started in dir: its id
// and file. Codex lists no thread for a tmux pane, so the folder it runs in is
// the link; when two Codex agents share a folder the newest is the one found.
// Threads that are not an agent's own are skipped: ones made by codex exec (a
// review, a fold's fork), sub-agent threads, and forks or children of
// another thread. With none left, nothing is guessed. It only reads the first
// line of the newest few files.
func CodexThread(codexHome, dir string) (id, path string) {
	return codexThreadWhere(codexHome, dir, threadMeta.interactive)
}

// CodexResumeThread is CodexThread for resuming a paused Codex agent: the
// agent may itself be a fork (an agent branch), so a fork of another thread
// counts, as long as it is an interactive terminal thread of that folder.
func CodexResumeThread(codexHome, dir string) (id, path string) {
	return codexThreadWhere(codexHome, dir, threadMeta.terminal)
}

func codexThreadWhere(codexHome, dir string, ok func(threadMeta) bool) (id, path string) {
	if codexHome == "" || dir == "" {
		return "", ""
	}
	var files []string
	_ = filepath.WalkDir(filepath.Join(codexHome, "sessions"), func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasPrefix(d.Name(), "rollout-") && strings.HasSuffix(d.Name(), ".jsonl") {
			files = append(files, p)
		}
		return nil
	})
	// The names start with the start time, so a reverse sort is newest first.
	sort.Slice(files, func(i, j int) bool { return filepath.Base(files[i]) > filepath.Base(files[j]) })
	if len(files) > maxCodexFiles {
		files = files[:maxCodexFiles]
	}
	for _, p := range files {
		if meta := codexMeta(p); ok(meta) && SameFolder(meta.Cwd, dir) {
			return meta.ID, p
		}
	}
	return "", ""
}

// threadMeta is the part of a thread file's first line that tells whose thread
// it is.
type threadMeta struct {
	ID           string          `json:"id"`
	Cwd          string          `json:"cwd"`
	Originator   string          `json:"originator"`
	Source       json.RawMessage `json:"source"`
	ForkedFromID string          `json:"forked_from_id"`
	ParentThread string          `json:"parent_thread_id"`
}

// interactive reports whether the thread is an interactive agent's own: started
// by the Codex terminal program (not codex exec, not the desktop app), with a
// plain source (a sub-agent's is an object), and neither a fork nor a child.
func (t threadMeta) interactive() bool {
	var plainSource string
	return t.ID != "" && t.Originator == "codex-tui" &&
		json.Unmarshal(t.Source, &plainSource) == nil &&
		t.ForkedFromID == "" && t.ParentThread == ""
}

// terminal reports whether the thread was started by the Codex terminal
// program with a plain source, forks and all.
func (t threadMeta) terminal() bool {
	var plainSource string
	return t.ID != "" && t.Originator == "codex-tui" && json.Unmarshal(t.Source, &plainSource) == nil
}

// codexMeta reads the first line of a thread file.
func codexMeta(path string) threadMeta {
	f, err := os.Open(path)
	if err != nil {
		return threadMeta{}
	}
	defer f.Close()
	line, err := bufio.NewReaderSize(io.LimitReader(f, 256<<10), 64<<10).ReadBytes('\n')
	if err != nil && len(line) == 0 {
		return threadMeta{}
	}
	var rec struct {
		Type    string     `json:"type"`
		Payload threadMeta `json:"payload"`
	}
	if json.Unmarshal(line, &rec) != nil || rec.Type != "session_meta" {
		return threadMeta{}
	}
	return rec.Payload
}

// ---- the transcript tail ----

// tailReadBytes is how much of the end of a transcript is read; a transcript
// can be many megabytes, and only the last part matters.
const tailReadBytes = 512 << 10

// TranscriptTail reads the end of a Claude Code or Codex transcript file and
// returns the last few exchanges as plain text, at most max characters (cut at
// a line start, so no half line). Tool calls and results are left out. It
// returns "" when the file can't be read. The file is only read.
func TranscriptTail(path string, max int) string {
	if path == "" || max <= 0 {
		return ""
	}
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return ""
	}
	start := int64(0)
	if info.Size() > tailReadBytes {
		start = info.Size() - tailReadBytes
	}
	if _, err := f.Seek(start, io.SeekStart); err != nil {
		return ""
	}
	data, err := io.ReadAll(io.LimitReader(f, tailReadBytes))
	if err != nil {
		return ""
	}
	if start > 0 { // the first line is cut
		if i := bytes.IndexByte(data, '\n'); i >= 0 {
			data = data[i+1:]
		} else {
			return ""
		}
	}
	var lines []string
	for _, raw := range bytes.Split(data, []byte{'\n'}) {
		if text, role := transcriptLine(raw); text != "" {
			lines = append(lines, role+": "+common.CleanLine(text, 1500))
		}
	}
	// Keep whole lines from the end while they fit.
	total, from := 0, len(lines)
	for from > 0 {
		n := utf8.RuneCountInString(lines[from-1]) + 1
		if total+n > max {
			break
		}
		total += n
		from--
	}
	return strings.Join(lines[from:], "\n")
}

// transcriptLine pulls the spoken text and who said it out of one transcript
// line (either program's format); both are "" for anything else.
func transcriptLine(raw []byte) (text, role string) {
	var rec struct {
		Type    string `json:"type"`
		Message struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"message"`
		Payload struct {
			Type    string          `json:"type"`
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"payload"`
	}
	if len(bytes.TrimSpace(raw)) == 0 || json.Unmarshal(raw, &rec) != nil {
		return "", ""
	}
	who, content := "", json.RawMessage(nil)
	switch {
	case rec.Type == "user" || rec.Type == "assistant": // Claude Code
		who, content = rec.Type, rec.Message.Content
	case rec.Type == "response_item" && rec.Payload.Type == "message": // Codex
		who, content = rec.Payload.Role, rec.Payload.Content
	default:
		return "", ""
	}
	if who != "user" && who != "assistant" {
		return "", ""
	}
	label := "Agent"
	if who == "user" {
		label = "User"
	}
	var plain string
	if json.Unmarshal(content, &plain) == nil {
		return strings.TrimSpace(plain), label
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(content, &blocks) != nil {
		return "", ""
	}
	var parts []string
	for _, b := range blocks {
		if (b.Type == "text" || b.Type == "input_text" || b.Type == "output_text") && strings.TrimSpace(b.Text) != "" {
			parts = append(parts, strings.TrimSpace(b.Text))
		}
	}
	return strings.Join(parts, " "), label
}
